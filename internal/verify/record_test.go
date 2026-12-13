package verify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecordName(t *testing.T) {
	tests := []struct {
		node string
		args []string
		want string
	}{
		{"r1", vtysh("show bgp ipv4 unicast summary json"), "r1__vtysh_-c_show_bgp_ipv4_unicast_summary_json"},
		{"r3", vtysh("show ip route 10.1.4.0/24 json"), "r3__vtysh_-c_show_ip_route_10.1.4.0_24_json"},
		{"rs", gobgp("neighbor", "10.173.176.1", "adj-in"), "rs__gobgp_--json_neighbor_10.173.176.1_adj-in"},
	}
	for _, tt := range tests {
		if got := recordName(tt.node, tt.args); got != tt.want {
			t.Errorf("recordName(%s, %v) = %q, want %q", tt.node, tt.args, got, tt.want)
		}
	}
}

func TestHTTPRecordName(t *testing.T) {
	tests := []struct {
		method, path, rawQuery, body string
		want                         string
	}{
		{"GET", "/api/search", "type=dash-db", "", "http__GET__api_search_type_dash-db"},
		{
			"GET", "/api/v1/query", "query=bgp_peer_session_state%7Bnode%3D%22rs%22%7D", "",
			"http__GET__api_v1_query_query_bgp_peer_session_state_node__rs__",
		},
		{"GET", "/api/dashboards/uid/ixp-lab", "", "", "http__GET__api_dashboards_uid_ixp-lab"},
		// The name of a request with a body ends in the start of the
		// SHA-256 of the body, here of "abc".
		{"POST", "/api/ds/query", "", "abc", "http__POST__api_ds_query__ba7816bf"},
	}
	for _, tt := range tests {
		if got := httpRecordName(tt.method, tt.path, tt.rawQuery, []byte(tt.body)); got != tt.want {
			t.Errorf("httpRecordName(%s %s?%s) = %q, want %q", tt.method, tt.path, tt.rawQuery, got, tt.want)
		}
	}
}

// fixedRunner answers every command with the same output and error.
type fixedRunner struct {
	out []byte
	err error
}

func (f fixedRunner) Exec(context.Context, string, ...string) ([]byte, error) {
	return f.out, f.err
}

func TestRecorderSavesTheOutputOfCommandsThatSucceed(t *testing.T) {
	dir := t.TempDir()
	recorder := Recorder{Runner: fixedRunner{out: []byte("{}\n")}, Dir: dir}

	out, err := recorder.Exec(context.Background(), "g2", "gobgp", "--json", "neighbor")
	if err != nil || string(out) != "{}\n" {
		t.Fatalf("Exec() = %q, %v; want the output of the wrapped runner", out, err)
	}
	saved, err := os.ReadFile(filepath.Join(dir, "g2__gobgp_--json_neighbor"))
	if err != nil || string(saved) != "{}\n" {
		t.Errorf("the recording holds %q, %v; want the output", saved, err)
	}
}

func TestRecorderDoesNotSaveFailedCommands(t *testing.T) {
	dir := t.TempDir()
	failed := errors.New("exit status 1")
	recorder := Recorder{Runner: fixedRunner{out: []byte("partial"), err: failed}, Dir: dir}

	if _, err := recorder.Exec(context.Background(), "g2", "gobgp", "--json", "neighbor"); !errors.Is(err, failed) {
		t.Fatalf("Exec() error = %v, want the error of the wrapped runner", err)
	}
	if names := recordedFiles(t, dir); len(names) != 0 {
		t.Errorf("the recording has the files %v, want none", names)
	}
}

func TestRecordingTransportSavesAnswersWithStatusOK(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		sent, _ := io.ReadAll(r.Body)
		io.WriteString(w, "answer to "+r.Method+" "+string(sent))
	}))
	defer server.Close()

	dir := t.TempDir()
	client := &http.Client{Transport: RecordingTransport{Base: http.DefaultTransport, Dir: dir}}

	// The caller still gets the body, and the server still gets the request
	// body, after the transport has read both.
	resp, err := client.Post(server.URL+"/api/ds/query", "application/json", strings.NewReader("abc"))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(body) != "answer to POST abc" {
		t.Fatalf("the caller read %q, %v; want the answer of the server", body, err)
	}

	resp, err = client.Get(server.URL + "/missing")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	names := recordedFiles(t, dir)
	if len(names) != 1 || names[0] != "http__POST__api_ds_query__ba7816bf" {
		t.Fatalf("the recording has the files %v, want only the answer with status 200", names)
	}
	saved, err := os.ReadFile(filepath.Join(dir, names[0]))
	if err != nil || string(saved) != "answer to POST abc" {
		t.Errorf("the recording holds %q, %v; want the answer", saved, err)
	}
}

func recordedFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}
