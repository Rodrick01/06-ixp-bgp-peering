package verify

import (
	"encoding/json"
	"fmt"
)

// BGP path attribute type codes, as gobgp prints them in JSON.
const (
	attrASPath  = 2
	attrNextHop = 3
)

// sessionStates are the session states of the GoBGP API in the order of their
// numbers. The gobgp CLI prints the number in JSON, and the Prometheus metric
// bgp_peer_session_state has it as its value.
var sessionStates = []string{"unspecified", "idle", "connect", "active", "opensent", "openconfirm", "established"}

// sessionEstablished is the number of the established state.
const sessionEstablished = 6

// sessionStateName returns the name of a session state number.
func sessionStateName(state int) string {
	if state < 0 || state >= len(sessionStates) {
		return fmt.Sprintf("unknown state %d", state)
	}
	return sessionStates[state]
}

// gobgp returns the arguments that run one gobgp CLI command with JSON output.
func gobgp(args ...string) []string {
	return append([]string{"gobgp", "--json"}, args...)
}

// parseGoBGPNeighbors reads "gobgp --json neighbor" and returns the numeric
// session state of each neighbor, keyed by its address.
func parseGoBGPNeighbors(data []byte) (map[string]int, error) {
	var peers []struct {
		Conf struct {
			NeighborAddress string `json:"neighbor_address"`
		} `json:"conf"`
		State struct {
			SessionState int `json:"session_state"`
		} `json:"state"`
	}
	if err := json.Unmarshal(data, &peers); err != nil {
		return nil, fmt.Errorf("the neighbor list is not the expected JSON: %w", err)
	}
	states := map[string]int{}
	for _, p := range peers {
		states[p.Conf.NeighborAddress] = p.State.SessionState
	}
	return states, nil
}

// parseGoBGPRib reads the JSON form of a gobgp RIB listing ("global rib",
// "neighbor ADDR adj-in" and the like) and returns the paths of each prefix.
func parseGoBGPRib(data []byte) (map[string][]bgpPath, error) {
	var doc map[string][]struct {
		Best  bool              `json:"best"`
		Attrs []json.RawMessage `json:"attrs"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("the RIB is not the expected JSON: %w", err)
	}
	rib := map[string][]bgpPath{}
	for prefix, paths := range doc {
		for _, p := range paths {
			path := bgpPath{Best: p.Best}
			for _, raw := range p.Attrs {
				var attr struct {
					Type    int    `json:"type"`
					NextHop string `json:"nexthop"`
					ASPaths []struct {
						ASNs []uint32 `json:"asns"`
					} `json:"as_paths"`
				}
				if err := json.Unmarshal(raw, &attr); err != nil {
					// An attribute with another layout. The checks only
					// need the AS path and the next hop.
					continue
				}
				switch attr.Type {
				case attrASPath:
					for _, segment := range attr.ASPaths {
						path.ASPath = append(path.ASPath, segment.ASNs...)
					}
				case attrNextHop:
					path.NextHop = attr.NextHop
				}
			}
			rib[prefix] = append(rib[prefix], path)
		}
	}
	return rib, nil
}
