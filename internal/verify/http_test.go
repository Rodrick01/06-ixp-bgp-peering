package verify

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestPromQueryReturnsLabelsAndValues(t *testing.T) {
	opts := monitoring(t, nil)
	samples, err := promQuery(context.Background(), opts.HTTP, opts.PrometheusURL, `bgp_peer_session_state{node="g2"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 2 {
		t.Fatalf("promQuery() returned %d samples, want the 2 sessions of g2", len(samples))
	}
	first := samples[0]
	if first.Value != "6" || first.Labels["node"] != "g2" || first.Labels["peer"] != "10.1.12.1" || first.Labels["description"] != "r1" {
		t.Errorf("the first sample is %+v, want the session of g2 with r1 at value 6", first)
	}
}

func TestPromQueryReportsAFailedQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"status":"error","errorType":"bad_data","error":"parse error"}`)
	}))
	defer server.Close()

	_, err := promQuery(context.Background(), server.Client(), server.URL, "bgp_peer_session_state{")
	if err == nil || !strings.Contains(err.Error(), "status 400") || !strings.Contains(err.Error(), "parse error") {
		t.Errorf("promQuery() error = %v, want the status and the message of Prometheus", err)
	}
}

func TestGrafanaPanelQueriesReadsTheLoadedDashboards(t *testing.T) {
	opts := monitoring(t, nil)
	got, err := grafanaPanelQueries(context.Background(), opts.HTTP, opts.GrafanaURL)
	if err != nil {
		t.Fatal(err)
	}
	datasource := map[string]any{"type": "prometheus", "uid": "prometheus"}
	want := []panelQuery{
		{
			Dashboard: "IXP lab", Panel: "Established BGP sessions",
			Expr: "sum by (node) (bgp_peer_session_state == bool 6)", Datasource: datasource,
		},
		{
			Dashboard: "IXP lab", Panel: "Accepted routes by neighbor",
			Expr: "sum by (node, description) (bgp_routes_accepted)", Datasource: datasource,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("grafanaPanelQueries() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestGrafanaSeriesCountsTheSeriesOfAPanelQuery(t *testing.T) {
	opts := monitoring(t, nil)
	queries, err := grafanaPanelQueries(context.Background(), opts.HTTP, opts.GrafanaURL)
	if err != nil {
		t.Fatal(err)
	}
	// One series per GoBGP node in the first panel, one per session in the
	// second: three at rs and two at g2.
	for i, want := range []int{2, 5} {
		got, err := grafanaSeries(context.Background(), opts.HTTP, opts.GrafanaURL, queries[i])
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("grafanaSeries() for panel %q = %d, want %d", queries[i].Panel, got, want)
		}
	}
}

func TestSnippetShortensAndFlattens(t *testing.T) {
	if got := snippet([]byte("  a\n\tb  c\n")); got != "a b c" {
		t.Errorf("snippet() = %q, want %q", got, "a b c")
	}
	long := snippet([]byte(strings.Repeat("x", 1000)))
	if len(long) != 303 || !strings.HasSuffix(long, "...") {
		t.Errorf("snippet() of a long body has length %d, want 300 characters and an ellipsis", len(long))
	}
}
