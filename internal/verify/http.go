package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// maxBody bounds how much of an HTTP response is read.
const maxBody = 4 << 20

// getJSON fetches a URL and decodes the JSON body into out.
func getJSON(ctx context.Context, client *http.Client, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	return doJSON(client, req, out)
}

// postJSON sends in as a JSON body and decodes the JSON response into out.
func postJSON(ctx context.Context, client *http.Client, rawURL string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return doJSON(client, req, out)
}

func doJSON(client *http.Client, req *http.Request, out any) error {
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return fmt.Errorf("%s %s: reading the response: %w", req.Method, req.URL, err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %s: status %d: %s", req.Method, req.URL, resp.StatusCode, snippet(body))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%s %s: the response is not the expected JSON: %w: %s", req.Method, req.URL, err, snippet(body))
	}
	return nil
}

// snippet shortens a response body for an error message.
func snippet(body []byte) string {
	s := strings.Join(strings.Fields(string(body)), " ")
	if len(s) > 300 {
		s = s[:300] + "..."
	}
	return s
}

// sample is one series of an instant Prometheus query.
type sample struct {
	Labels map[string]string
	Value  string
}

// promQuery runs an instant query against Prometheus.
func promQuery(ctx context.Context, client *http.Client, baseURL, query string) ([]sample, error) {
	var doc struct {
		Status string `json:"status"`
		Data   struct {
			Result []struct {
				Metric map[string]string `json:"metric"`
				Value  []any             `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	endpoint := baseURL + "/api/v1/query?query=" + url.QueryEscape(query)
	if err := getJSON(ctx, client, endpoint, &doc); err != nil {
		return nil, err
	}
	if doc.Status != "success" {
		return nil, fmt.Errorf("prometheus answered %q to the query %s", doc.Status, query)
	}
	var samples []sample
	for _, r := range doc.Data.Result {
		s := sample{Labels: r.Metric}
		// An instant vector sample is the pair [timestamp, "value"].
		if len(r.Value) == 2 {
			s.Value, _ = r.Value[1].(string)
		}
		samples = append(samples, s)
	}
	return samples, nil
}

// panelQuery is one query of a Grafana dashboard panel.
type panelQuery struct {
	Dashboard  string
	Panel      string
	Expr       string
	Datasource map[string]any
}

// grafanaPanelQueries lists the queries of every dashboard Grafana has loaded.
func grafanaPanelQueries(ctx context.Context, client *http.Client, baseURL string) ([]panelQuery, error) {
	var found []struct {
		UID string `json:"uid"`
	}
	if err := getJSON(ctx, client, baseURL+"/api/search?type=dash-db", &found); err != nil {
		return nil, err
	}
	var queries []panelQuery
	for _, f := range found {
		var doc struct {
			Dashboard struct {
				Title  string `json:"title"`
				Panels []struct {
					Title      string         `json:"title"`
					Datasource map[string]any `json:"datasource"`
					Targets    []struct {
						Expr       string         `json:"expr"`
						Datasource map[string]any `json:"datasource"`
					} `json:"targets"`
				} `json:"panels"`
			} `json:"dashboard"`
		}
		if err := getJSON(ctx, client, baseURL+"/api/dashboards/uid/"+url.PathEscape(f.UID), &doc); err != nil {
			return nil, err
		}
		for _, p := range doc.Dashboard.Panels {
			for _, t := range p.Targets {
				datasource := t.Datasource
				if datasource == nil {
					datasource = p.Datasource
				}
				queries = append(queries, panelQuery{
					Dashboard:  doc.Dashboard.Title,
					Panel:      p.Title,
					Expr:       t.Expr,
					Datasource: datasource,
				})
			}
		}
	}
	return queries, nil
}

// grafanaSeries runs a panel query through the Grafana data source proxy, the
// way the dashboard does, and returns how many series came back with values.
func grafanaSeries(ctx context.Context, client *http.Client, baseURL string, q panelQuery) (int, error) {
	request := map[string]any{
		"from": "now-5m",
		"to":   "now",
		"queries": []map[string]any{{
			"refId":         "A",
			"datasource":    q.Datasource,
			"expr":          q.Expr,
			"instant":       true,
			"range":         false,
			"intervalMs":    15000,
			"maxDataPoints": 100,
		}},
	}
	var doc struct {
		Results map[string]struct {
			Error  string `json:"error"`
			Frames []struct {
				Data struct {
					Values [][]any `json:"values"`
				} `json:"data"`
			} `json:"frames"`
		} `json:"results"`
	}
	if err := postJSON(ctx, client, baseURL+"/api/ds/query", request, &doc); err != nil {
		return 0, err
	}
	res, ok := doc.Results["A"]
	if !ok {
		return 0, fmt.Errorf("grafana returned no result for the query %s", q.Expr)
	}
	if res.Error != "" {
		return 0, fmt.Errorf("grafana could not run the query %s: %s", q.Expr, res.Error)
	}
	series := 0
	for _, frame := range res.Frames {
		// A frame holds one column per field: time, then value.
		if len(frame.Data.Values) >= 2 && len(frame.Data.Values[1]) > 0 {
			series++
		}
	}
	return series, nil
}
