package verify

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// bgpPath is one path to a prefix in the BGP table of a router.
type bgpPath struct {
	Best    bool
	ASPath  []uint32
	NextHop string
}

// kernelRoute is what zebra knows about one route to a prefix.
type kernelRoute struct {
	Protocol  string
	Installed bool
	// NextHops are the gateways that are in the kernel routing table.
	NextHops []string
}

// vtysh returns the arguments that run one FRR show command.
func vtysh(command string) []string {
	return []string{"vtysh", "-c", command}
}

// parseFRRSummary reads "show bgp ipv4 unicast summary json" and returns the
// session state of each neighbor, keyed by its address.
func parseFRRSummary(data []byte) (map[string]string, error) {
	var doc struct {
		Peers map[string]struct {
			State string `json:"state"`
		} `json:"peers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("the BGP summary is not the expected JSON: %w", err)
	}
	states := map[string]string{}
	for addr, p := range doc.Peers {
		states[addr] = p.State
	}
	return states, nil
}

// parseFRRPaths reads "show bgp ipv4 unicast PREFIX json" and returns the
// paths to the prefix. The list is empty when the prefix is not in the table.
func parseFRRPaths(data []byte) ([]bgpPath, error) {
	var doc struct {
		Paths []struct {
			ASPath struct {
				String string `json:"string"`
			} `json:"aspath"`
			BestPath struct {
				Overall bool `json:"overall"`
			} `json:"bestpath"`
			NextHops []struct {
				IP string `json:"ip"`
			} `json:"nexthops"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("the BGP route is not JSON: %w", err)
	}
	var paths []bgpPath
	for _, p := range doc.Paths {
		asPath, err := parseASPath(p.ASPath.String)
		if err != nil {
			return nil, err
		}
		path := bgpPath{Best: p.BestPath.Overall, ASPath: asPath}
		if len(p.NextHops) > 0 {
			path.NextHop = p.NextHops[0].IP
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// parseASPath reads an AS path the way FRR prints it: AS numbers separated by
// spaces, or "Local" for a route that originates in the AS of the router.
func parseASPath(s string) ([]uint32, error) {
	if s == "" || s == "Local" {
		return nil, nil
	}
	var path []uint32
	for _, field := range strings.Fields(s) {
		asn, err := strconv.ParseUint(field, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("AS path %q has an element that is not an AS number", s)
		}
		path = append(path, uint32(asn))
	}
	return path, nil
}

// parseFRRRoute reads "show ip route PREFIX json" and returns the routes zebra
// has to exactly that prefix.
func parseFRRRoute(data []byte, prefix string) ([]kernelRoute, error) {
	var doc map[string][]struct {
		Protocol  string `json:"protocol"`
		Installed bool   `json:"installed"`
		NextHops  []struct {
			IP  string `json:"ip"`
			FIB bool   `json:"fib"`
		} `json:"nexthops"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("the route is not JSON: %w", err)
	}
	var routes []kernelRoute
	for _, r := range doc[prefix] {
		route := kernelRoute{Protocol: r.Protocol, Installed: r.Installed}
		for _, nh := range r.NextHops {
			if nh.FIB && nh.IP != "" {
				route.NextHops = append(route.NextHops, nh.IP)
			}
		}
		routes = append(routes, route)
	}
	return routes, nil
}
