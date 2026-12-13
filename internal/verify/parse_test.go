package verify

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// labOutput returns the recorded output of a command in a lab node.
func labOutput(t *testing.T, node string, args []string) []byte {
	t.Helper()
	out, err := os.ReadFile(filepath.Join("testdata", "lab", recordName(node, args)))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestParseFRRSummary(t *testing.T) {
	got, err := parseFRRSummary(labOutput(t, "r1", vtysh("show bgp ipv4 unicast summary json")))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"10.173.176.254": "Established",
		"10.1.14.4":      "Established",
		"10.1.12.2":      "Established",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseFRRSummary() = %v, want %v", got, want)
	}
}

func TestParseFRRPaths(t *testing.T) {
	// r1 learns the prefix of AS 65003 twice: from the route server and,
	// over iBGP, from g2. The path from the route server is the best one.
	// g2 passes the next hop on unchanged, so both paths have the same.
	got, err := parseFRRPaths(labOutput(t, "r1", vtysh("show bgp ipv4 unicast 10.3.3.0/24 json")))
	if err != nil {
		t.Fatal(err)
	}
	want := []bgpPath{
		{Best: true, ASPath: []uint32{65003}, NextHop: "10.173.176.3"},
		{Best: false, ASPath: []uint32{65003}, NextHop: "10.173.176.3"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseFRRPaths() = %+v, want %+v", got, want)
	}

	// FRR answers with an empty object for a prefix it does not have.
	none, err := parseFRRPaths([]byte("{}\n"))
	if err != nil || len(none) != 0 {
		t.Errorf("parseFRRPaths({}) = %+v, %v; want no paths", none, err)
	}
}

func TestParseASPath(t *testing.T) {
	tests := []struct {
		in      string
		want    []uint32
		wantErr bool
	}{
		{in: "65001", want: []uint32{65001}},
		{in: "65686 65001", want: []uint32{65686, 65001}},
		{in: "Local", want: nil},
		{in: "", want: nil},
		{in: "{65001,65002}", wantErr: true},
	}
	for _, tt := range tests {
		got, err := parseASPath(tt.in)
		if (err != nil) != tt.wantErr || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("parseASPath(%q) = %v, %v; want %v, error %v", tt.in, got, err, tt.want, tt.wantErr)
		}
	}
}

func TestParseFRRRoute(t *testing.T) {
	out := labOutput(t, "r4", vtysh("show ip route 10.3.3.0/24 json"))
	got, err := parseFRRRoute(out, "10.3.3.0/24")
	if err != nil {
		t.Fatal(err)
	}
	want := []kernelRoute{{Protocol: "bgp", Installed: true, NextHops: []string{"10.1.14.1"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseFRRRoute() = %+v, want %+v", got, want)
	}

	// The answer is keyed by prefix. Another prefix is not in it.
	other, err := parseFRRRoute(out, "10.1.4.0/24")
	if err != nil || len(other) != 0 {
		t.Errorf("parseFRRRoute() for a prefix that is not in the answer = %+v, %v; want none", other, err)
	}
}

func TestParseGoBGPNeighbors(t *testing.T) {
	got, err := parseGoBGPNeighbors(labOutput(t, "rs", gobgp("neighbor")))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"10.173.176.1": 6, "10.173.176.2": 6, "10.173.176.3": 6}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseGoBGPNeighbors() = %v, want %v", got, want)
	}
}

func TestParseGoBGPRib(t *testing.T) {
	got, err := parseGoBGPRib(labOutput(t, "g2", gobgp("global", "rib")))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]bgpPath{
		// The prefix of its own AS, reflected by r1, has an empty AS path.
		"10.1.4.0/24": {
			{Best: true, NextHop: "10.1.12.1"},
		},
		// The prefix of AS 65003 comes from the route server and from r1.
		"10.3.3.0/24": {
			{Best: true, ASPath: []uint32{65003}, NextHop: "10.173.176.3"},
			{Best: false, ASPath: []uint32{65003}, NextHop: "10.1.12.1"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseGoBGPRib() = %+v, want %+v", got, want)
	}
}

func TestParsersRejectOutputThatIsNotJSON(t *testing.T) {
	notJSON := []byte("% BGP instance not found\n")
	if _, err := parseFRRSummary(notJSON); err == nil {
		t.Error("parseFRRSummary accepted text that is not JSON")
	}
	if _, err := parseFRRPaths(notJSON); err == nil {
		t.Error("parseFRRPaths accepted text that is not JSON")
	}
	if _, err := parseFRRRoute(notJSON, "10.3.3.0/24"); err == nil {
		t.Error("parseFRRRoute accepted text that is not JSON")
	}
	if _, err := parseGoBGPNeighbors(notJSON); err == nil {
		t.Error("parseGoBGPNeighbors accepted text that is not JSON")
	}
	if _, err := parseGoBGPRib(notJSON); err == nil {
		t.Error("parseGoBGPRib accepted text that is not JSON")
	}
}

func TestSessionStateName(t *testing.T) {
	for state, want := range map[int]string{1: "idle", 3: "active", 6: "established", 9: "unknown state 9"} {
		if got := sessionStateName(state); got != want {
			t.Errorf("sessionStateName(%d) = %q, want %q", state, got, want)
		}
	}
}
