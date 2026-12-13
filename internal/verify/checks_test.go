package verify

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Rodrick01/06-ixp-bgp-peering/internal/lab"
)

// The files under testdata/lab are what the checks got from the lab deployed
// in CI: the output of every command and the answers of Prometheus and
// Grafana, saved by one run of "verify -record".

// replay answers commands from the recording. changed replaces single answers,
// keyed by the name of the recorded file.
type replay struct {
	changed map[string]string
}

func (r replay) Exec(_ context.Context, node string, args ...string) ([]byte, error) {
	name := recordName(node, args)
	if out, ok := r.changed[name]; ok {
		return []byte(out), nil
	}
	out, err := os.ReadFile(filepath.Join("testdata", "lab", name))
	if err != nil {
		return nil, fmt.Errorf("the recording has no answer for %q in %s", strings.Join(args, " "), node)
	}
	return out, nil
}

// recorded returns the recorded output of a command with one piece of text
// replaced. It fails the test when the text is not there, so that a test case
// cannot pass because its change did nothing.
func recorded(t *testing.T, name, old, new string) string {
	t.Helper()
	out, err := os.ReadFile(filepath.Join("testdata", "lab", name))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), old) {
		t.Fatalf("%s does not contain %q", name, old)
	}
	return strings.Replace(string(out), old, new, 1)
}

// monitoring starts a server that answers like the Prometheus and the Grafana
// of the lab, from the recording. changed replaces the answers of single
// paths. A request that is not in the recording gets status 404.
func monitoring(t *testing.T, changed map[string]string) Options {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, ok := changed[r.URL.Path]; ok {
			io.WriteString(w, body)
			return
		}
		sent, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("reading the request: %v", err)
		}
		name := httpRecordName(r.Method, r.URL.Path, r.URL.RawQuery, sent)
		answer, err := os.ReadFile(filepath.Join("testdata", "lab", name))
		if err != nil {
			http.Error(w, "the recording has no "+name, http.StatusNotFound)
			return
		}
		w.Write(answer)
	}))
	t.Cleanup(server.Close)
	return Options{PrometheusURL: server.URL, GrafanaURL: server.URL, HTTP: server.Client()}
}

// failures runs every check once and returns the failed ones by name.
func failures(checks []Check, nodes Runner) map[string]string {
	outcomes, _ := runRound(context.Background(), nodes, checks)
	failed := map[string]string{}
	for _, o := range outcomes {
		if o.Err != nil {
			failed[o.Name] = o.Err.Error()
		}
	}
	return failed
}

func TestPlanListsTheChecksOfTheLab(t *testing.T) {
	var got []string
	for _, c := range Plan(lab.IXP(), Options{}) {
		got = append(got, c.Name)
	}
	want := []string{
		"rs has an established session with r1 (10.173.176.1)",
		"rs has an established session with g2 (10.173.176.2)",
		"rs has an established session with r3 (10.173.176.3)",
		"r1 has an established session with rs (10.173.176.254)",
		"r1 has an established session with r4 (10.1.14.4)",
		"r1 has an established session with g2 (10.1.12.2)",
		"g2 has an established session with rs (10.173.176.254)",
		"g2 has an established session with r1 (10.1.12.1)",
		"r4 has an established session with r1 (10.1.14.1)",
		"r3 has an established session with rs (10.173.176.254)",
		"rs receives from r1 only the prefixes of AS 65001: 10.1.4.0/24",
		"rs receives from g2 only the prefixes of AS 65001: 10.1.4.0/24",
		"rs receives from r3 only the prefixes of AS 65003: 10.3.3.0/24",
		"r1 has 10.3.3.0/24 with AS path [65003] and next hop 10.173.176.3",
		"r1 has the BGP route to 10.3.3.0/24 in its kernel table",
		"g2 has 10.3.3.0/24 with AS path [65003] and next hop 10.173.176.3",
		"r4 has 10.3.3.0/24 with AS path [65003]",
		"r4 has the BGP route to 10.3.3.0/24 in its kernel table",
		"r3 has 10.1.4.0/24 with AS path [65001] and next hop 10.173.176.1",
		"r3 has the BGP route to 10.1.4.0/24 in its kernel table",
		"g2 forwards traffic from the exchange for 10.1.4.0/24 to 10.1.12.1",
		"ping from 10.1.4.1 (r4) to 10.3.3.1 (r3)",
		"ping from 10.3.3.1 (r3) to 10.1.4.1 (r4)",
		"prometheus has bgp_peer_session_state = 6 for every neighbor of rs",
		"prometheus has bgp_peer_session_state = 6 for every neighbor of g2",
		"every panel of the Grafana dashboards returns data",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Plan() lists\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Two routers of AS 65001 announce its prefix to the route server, which
// prefers the one with the lowest router ID. The expected next hop must
// follow the router IDs of the model.
func TestExpectedNextHopFollowsTheRouterIDs(t *testing.T) {
	nextHopAtR3 := func(mutate func(routerID map[string]*string)) string {
		ixp := lab.IXP()
		ids := map[string]*string{}
		for i := range ixp.Routers {
			ids[ixp.Routers[i].Name] = &ixp.Routers[i].RouterID
		}
		mutate(ids)
		for _, want := range expectedRoutes(ixp, "") {
			if want.Router.Name == "r3" {
				return want.NextHop
			}
		}
		return ""
	}

	if got := nextHopAtR3(func(map[string]*string) {}); got != "10.173.176.1" {
		t.Errorf("with the router IDs of the lab r3 expects next hop %s, want r1 at 10.173.176.1", got)
	}
	swapped := nextHopAtR3(func(id map[string]*string) { *id["r1"], *id["g2"] = *id["g2"], *id["r1"] })
	if swapped != "10.173.176.2" {
		t.Errorf("with the router IDs of r1 and g2 swapped r3 expects next hop %s, want g2 at 10.173.176.2", swapped)
	}
}

func TestEveryCheckPassesOnTheRecordedLab(t *testing.T) {
	checks := Plan(lab.IXP(), monitoring(t, nil))
	outcomes, passed := runRound(context.Background(), replay{}, checks)
	for _, o := range outcomes {
		if o.Err != nil {
			t.Errorf("%s: %v", o.Name, o.Err)
		}
	}
	if passed != len(checks) {
		t.Fatalf("%d of %d checks pass", passed, len(checks))
	}

	details := map[string]string{}
	for _, o := range outcomes {
		details[o.Name] = o.Detail
	}
	for name, want := range map[string]string{
		"r4 has 10.3.3.0/24 with AS path [65003]":                            "next hop 10.1.14.1",
		"r3 has the BGP route to 10.1.4.0/24 in its kernel table":            "through 10.173.176.1",
		"g2 forwards traffic from the exchange for 10.1.4.0/24 to 10.1.12.1": "out of eth2",
		"ping from 10.1.4.1 (r4) to 10.3.3.1 (r3)":                           "3 packets transmitted, 3 packets received, 0% packet loss",
		"prometheus has bgp_peer_session_state = 6 for every neighbor of rs": "3 series",
		"every panel of the Grafana dashboards returns data":                 `"Established BGP sessions": 2 series; "Accepted routes by neighbor": 5 series`,
	} {
		if details[name] != want {
			t.Errorf("%s reports %q, want %q", name, details[name], want)
		}
	}
}

func TestChecksFailOnABrokenLab(t *testing.T) {
	const (
		r3Summary  = "r3__vtysh_-c_show_bgp_ipv4_unicast_summary_json"
		r3BGPRoute = "r3__vtysh_-c_show_bgp_ipv4_unicast_10.1.4.0_24_json"
		r3IPRoute  = "r3__vtysh_-c_show_ip_route_10.1.4.0_24_json"
		g2Neighbor = "g2__gobgp_--json_neighbor"
		g2Rib      = "g2__gobgp_--json_global_rib"
		g2RouteGet = "g2__ip_-json_route_get_10.1.4.1_from_10.3.3.1_iif_eth1"
		rsFromG2   = "rs__gobgp_--json_neighbor_10.173.176.2_adj-in"
		r4Ping     = "r4__ping_-c_3_-W_2_-I_10.1.4.1_10.3.3.1"
	)
	tests := []struct {
		name string
		// nodes and web change one recorded answer each.
		nodes func(t *testing.T) map[string]string
		web   map[string]string
		// The one check that must fail, and a part of its message.
		check   string
		message string
	}{
		{
			name: "FRR session not established",
			nodes: func(t *testing.T) map[string]string {
				return map[string]string{r3Summary: recorded(t, r3Summary, `"state":"Established"`, `"state":"Active"`)}
			},
			check:   "r3 has an established session with rs (10.173.176.254)",
			message: "the session is Active",
		},
		{
			name: "GoBGP session not established",
			nodes: func(t *testing.T) map[string]string {
				return map[string]string{g2Neighbor: recorded(t, g2Neighbor, `"session_state":6`, `"session_state":3`)}
			},
			check:   "g2 has an established session with rs (10.173.176.254)",
			message: "the session is active",
		},
		{
			name: "route server AS in the path seen by FRR",
			nodes: func(t *testing.T) map[string]string {
				return map[string]string{r3BGPRoute: recorded(t, r3BGPRoute, `"string":"65001"`, `"string":"65686 65001"`)}
			},
			check:   "r3 has 10.1.4.0/24 with AS path [65001] and next hop 10.173.176.1",
			message: "the AS path contains the route server AS 65686",
		},
		{
			name: "route server as next hop seen by FRR",
			nodes: func(t *testing.T) map[string]string {
				return map[string]string{r3BGPRoute: recorded(t, r3BGPRoute, `"ip":"10.173.176.1"`, `"ip":"10.173.176.254"`)}
			},
			check:   "r3 has 10.1.4.0/24 with AS path [65001] and next hop 10.173.176.1",
			message: "the best path has AS path [65001], next hop 10.173.176.254",
		},
		{
			name: "route server AS in the path seen by GoBGP",
			nodes: func(t *testing.T) map[string]string {
				return map[string]string{g2Rib: recorded(t, g2Rib, `"asns":[65003]`, `"asns":[65686,65003]`)}
			},
			check:   "g2 has 10.3.3.0/24 with AS path [65003] and next hop 10.173.176.3",
			message: "the AS path contains the route server AS 65686",
		},
		{
			name: "prefix missing in the GoBGP RIB",
			nodes: func(t *testing.T) map[string]string {
				return map[string]string{g2Rib: recorded(t, g2Rib, `"10.3.3.0/24":`, `"10.3.9.0/24":`)}
			},
			check:   "g2 has 10.3.3.0/24 with AS path [65003] and next hop 10.173.176.3",
			message: "no best path among 0 paths",
		},
		{
			name: "BGP route not in the kernel",
			nodes: func(t *testing.T) map[string]string {
				return map[string]string{r3IPRoute: recorded(t, r3IPRoute, `"installed":true`, `"installed":false`)}
			},
			check:   "r3 has the BGP route to 10.1.4.0/24 in its kernel table",
			message: "zebra has no installed BGP route among 1 routes",
		},
		{
			name: "route to the prefix is not from BGP",
			nodes: func(t *testing.T) map[string]string {
				return map[string]string{r3IPRoute: recorded(t, r3IPRoute, `"protocol":"bgp"`, `"protocol":"static"`)}
			},
			check:   "r3 has the BGP route to 10.1.4.0/24 in its kernel table",
			message: "zebra has no installed BGP route among 1 routes",
		},
		{
			name: "member announces a prefix of another AS",
			nodes: func(t *testing.T) map[string]string {
				return map[string]string{rsFromG2: recorded(t, rsFromG2,
					`{"10.1.4.0/24":`, `{"10.3.3.0/24":[{"best":false,"attrs":[]}],"10.1.4.0/24":`)}
			},
			check:   "rs receives from g2 only the prefixes of AS 65001: 10.1.4.0/24",
			message: "received [10.1.4.0/24, 10.3.3.0/24]",
		},
		{
			name: "kernel of the GoBGP router has no route for its AS",
			nodes: func(t *testing.T) map[string]string {
				return map[string]string{g2RouteGet: recorded(t, g2RouteGet, `"gateway":"10.1.12.1","dev":"eth2"`, `"gateway":"172.20.20.1","dev":"eth0"`)}
			},
			check:   "g2 forwards traffic from the exchange for 10.1.4.0/24 to 10.1.12.1",
			message: `the kernel would send it to "172.20.20.1" on eth0`,
		},
		{
			name: "one echo request is lost",
			nodes: func(t *testing.T) map[string]string {
				return map[string]string{r4Ping: recorded(t, r4Ping, "3 packets received, 0% packet loss", "2 packets received, 33% packet loss")}
			},
			check:   "ping from 10.1.4.1 (r4) to 10.3.3.1 (r3)",
			message: "3 packets transmitted, 2 packets received, 33% packet loss",
		},
		{
			name:    "prometheus has no series",
			web:     map[string]string{"/api/v1/query": `{"status":"success","data":{"resultType":"vector","result":[]}}`},
			check:   "prometheus has bgp_peer_session_state = 6 for every neighbor of rs",
			message: "prometheus has no bgp_peer_session_state series for node rs",
		},
		{
			name: "prometheus sees a session that is not established",
			web: map[string]string{"/api/v1/query": `{"status":"success","data":{"resultType":"vector","result":[` +
				`{"metric":{"node":"rs","peer":"10.173.176.1"},"value":[1,"6"]},` +
				`{"metric":{"node":"rs","peer":"10.173.176.2"},"value":[1,"3"]},` +
				`{"metric":{"node":"rs","peer":"10.173.176.3"},"value":[1,"6"]}]}}`},
			check:   "prometheus has bgp_peer_session_state = 6 for every neighbor of rs",
			message: "peer 10.173.176.2 has the value 3 (active)",
		},
		{
			name:    "grafana has no dashboard",
			web:     map[string]string{"/api/search": `[]`},
			check:   "every panel of the Grafana dashboards returns data",
			message: "grafana has no dashboard with panel queries",
		},
		{
			name:    "a panel query returns nothing",
			web:     map[string]string{"/api/ds/query": `{"results":{"A":{"status":200,"frames":[]}}}`},
			check:   "every panel of the Grafana dashboards returns data",
			message: `panel "Established BGP sessions": the query sum by (node) (bgp_peer_session_state == bool 6) returns no data`,
		},
		{
			name:    "a panel query fails in grafana",
			web:     map[string]string{"/api/ds/query": `{"results":{"A":{"status":500,"error":"data source not found"}}}`},
			check:   "every panel of the Grafana dashboards returns data",
			message: "data source not found",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var changed map[string]string
			if tt.nodes != nil {
				changed = tt.nodes(t)
			}
			failed := failures(Plan(lab.IXP(), monitoring(t, tt.web)), replay{changed: changed})

			message, ok := failed[tt.check]
			if !ok {
				t.Fatalf("the check %q passed; failed checks: %v", tt.check, failed)
			}
			if !strings.Contains(message, tt.message) {
				t.Errorf("the check failed with %q, want it to contain %q", message, tt.message)
			}
			// The prometheus answer is shared by the two GoBGP nodes, so
			// changing it fails the check of each of them.
			allowed := 1
			if _, ok := tt.web["/api/v1/query"]; ok {
				allowed = 2
			}
			if len(failed) > allowed {
				t.Errorf("%d checks failed, want at most %d: %v", len(failed), allowed, failed)
			}
		})
	}
}
