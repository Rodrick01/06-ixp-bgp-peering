package verify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Rodrick01/06-ixp-bgp-peering/internal/models"
)

// Check is one thing that must hold in a deployed lab. Run returns a short
// description of what it saw, or the reason it does not hold yet.
type Check struct {
	Name string
	Run  func(ctx context.Context, nodes Runner) (string, error)
}

// Options locate the services that the checks reach from the host.
type Options struct {
	PrometheusURL string
	GrafanaURL    string
	HTTP          *http.Client
}

// Plan derives the checks from the model of the lab.
func Plan(lab *models.Lab, opts Options) []Check {
	var checks []Check
	for _, r := range lab.Routers {
		for _, n := range lab.Neighbors(r.Name) {
			checks = append(checks, sessionCheck(r, n))
		}
	}
	for _, r := range lab.Routers {
		if !r.RouteServer {
			continue
		}
		for _, n := range lab.Neighbors(r.Name) {
			checks = append(checks, announcementCheck(lab, r, n))
		}
	}
	for _, want := range expectedRoutes(lab, "") {
		checks = append(checks, routeCheck(want))
		if want.Router.Daemon == models.FRR {
			checks = append(checks, installedCheck(want))
		}
	}
	for _, r := range lab.Routers {
		for _, kr := range r.KernelRoutes {
			checks = append(checks, kernelRouteCheck(lab, r, kr))
		}
	}
	checks = append(checks, pingChecks(lab)...)
	for _, r := range lab.Routers {
		if r.Daemon == models.GoBGP {
			checks = append(checks, metricsCheck(lab, r, opts))
		}
	}
	checks = append(checks, dashboardCheck(opts))
	return checks
}

// sessionCheck holds when router sees its session with a neighbor as
// established.
func sessionCheck(router models.Router, n models.Neighbor) Check {
	return Check{
		Name: fmt.Sprintf("%s has an established session with %s (%s)", router.Name, n.Name, n.Address),
		Run: func(ctx context.Context, nodes Runner) (string, error) {
			switch router.Daemon {
			case models.FRR:
				out, err := nodes.Exec(ctx, router.Name, vtysh("show bgp ipv4 unicast summary json")...)
				if err != nil {
					return "", err
				}
				states, err := parseFRRSummary(out)
				if err != nil {
					return "", err
				}
				state, ok := states[n.Address]
				if !ok {
					return "", fmt.Errorf("neighbor %s is not in the BGP summary", n.Address)
				}
				if state != "Established" {
					return "", fmt.Errorf("the session is %s", state)
				}
			case models.GoBGP:
				out, err := nodes.Exec(ctx, router.Name, gobgp("neighbor")...)
				if err != nil {
					return "", err
				}
				states, err := parseGoBGPNeighbors(out)
				if err != nil {
					return "", err
				}
				state, ok := states[n.Address]
				if !ok {
					return "", fmt.Errorf("neighbor %s is not in the neighbor list", n.Address)
				}
				if state != sessionEstablished {
					return "", fmt.Errorf("the session is %s", sessionStateName(state))
				}
			}
			return "", nil
		},
	}
}

// announcementCheck holds when a route server has received from a client the
// prefixes of the client's AS and nothing else.
func announcementCheck(lab *models.Lab, rs models.Router, client models.Neighbor) Check {
	want := slices.Clone(lab.PrefixesOf(client.ASN))
	sort.Strings(want)
	return Check{
		Name: fmt.Sprintf("%s receives from %s only the prefixes of AS %d: %s",
			rs.Name, client.Name, client.ASN, strings.Join(want, ", ")),
		Run: func(ctx context.Context, nodes Runner) (string, error) {
			out, err := nodes.Exec(ctx, rs.Name, gobgp("neighbor", client.Address, "adj-in")...)
			if err != nil {
				return "", err
			}
			rib, err := parseGoBGPRib(out)
			if err != nil {
				return "", err
			}
			got := make([]string, 0, len(rib))
			for prefix := range rib {
				got = append(got, prefix)
			}
			sort.Strings(got)
			if !slices.Equal(got, want) {
				return "", fmt.Errorf("received [%s]", strings.Join(got, ", "))
			}
			return "", nil
		},
	}
}

// expectedRoute is the best path a router must have to a prefix of another AS.
type expectedRoute struct {
	Router models.Router
	Prefix string
	ASPath []uint32
	// NextHop is empty when the next hop is not checked.
	NextHop string
	// RouteServerASN is the AS of the route server the route crosses.
	RouteServerASN uint32
}

// expectedRoutes lists, for every router that is not a route server, the
// prefixes of the other ASes. The ASes only meet at the exchange, so the AS
// path is the origin AS alone. A router on the exchange LAN must see the next
// hop that the route server passes on unchanged. A router behind it gets
// whatever next hop its own AS uses, which is not checked.
//
// down names a router whose session with the route server is shut down, or is
// empty. The route server then hands out the next router of its AS.
func expectedRoutes(lab *models.Lab, down string) []expectedRoute {
	var out []expectedRoute
	for _, r := range lab.Routers {
		if r.RouteServer {
			continue
		}
		for _, origin := range lab.Routers {
			if origin.Prefix == "" || origin.ASN == r.ASN {
				continue
			}
			want := expectedRoute{Router: r, Prefix: origin.Prefix, ASPath: []uint32{origin.ASN}}
			for _, n := range lab.Neighbors(r.Name) {
				if !n.RouteServer {
					continue
				}
				want.RouteServerASN = n.ASN
				for _, exit := range exchangeExits(lab, n.Name, origin.ASN) {
					if exit.Name != down {
						want.NextHop = exit.Address
						break
					}
				}
				break
			}
			out = append(out, want)
		}
	}
	return out
}

// exchangeExits returns the clients of a route server that belong to an AS,
// in the order the route server prefers their announcements. Every client of
// an AS announces the prefixes of the AS with the same attributes, and the
// route server is configured to break the tie on the lowest router ID.
func exchangeExits(lab *models.Lab, rs string, asn uint32) []models.Neighbor {
	var exits []models.Neighbor
	for _, client := range lab.Neighbors(rs) {
		if client.ASN == asn {
			exits = append(exits, client)
		}
	}
	routerID := func(n models.Neighbor) netip.Addr {
		router, _ := lab.Router(n.Name)
		id, _ := netip.ParseAddr(router.RouterID)
		return id
	}
	sort.SliceStable(exits, func(i, j int) bool { return routerID(exits[i]).Less(routerID(exits[j])) })
	return exits
}

// routeCheck holds when the best path of a router to a prefix has the
// expected AS path and next hop.
func routeCheck(want expectedRoute) Check {
	name := fmt.Sprintf("%s has %s with AS path [%s]", want.Router.Name, want.Prefix, formatASPath(want.ASPath))
	if want.NextHop != "" {
		name += " and next hop " + want.NextHop
	}
	return Check{
		Name: name,
		Run: func(ctx context.Context, nodes Runner) (string, error) {
			var paths []bgpPath
			switch want.Router.Daemon {
			case models.FRR:
				out, err := nodes.Exec(ctx, want.Router.Name, vtysh("show bgp ipv4 unicast "+want.Prefix+" json")...)
				if err != nil {
					return "", err
				}
				if paths, err = parseFRRPaths(out); err != nil {
					return "", err
				}
			case models.GoBGP:
				out, err := nodes.Exec(ctx, want.Router.Name, gobgp("global", "rib")...)
				if err != nil {
					return "", err
				}
				rib, err := parseGoBGPRib(out)
				if err != nil {
					return "", err
				}
				paths = rib[want.Prefix]
			}
			best, ok := bestPath(paths)
			if !ok {
				return "", fmt.Errorf("no best path among %d paths", len(paths))
			}
			seen := fmt.Sprintf("AS path [%s], next hop %s", formatASPath(best.ASPath), best.NextHop)
			if want.RouteServerASN != 0 && slices.Contains(best.ASPath, want.RouteServerASN) {
				return "", fmt.Errorf("the AS path contains the route server AS %d: %s", want.RouteServerASN, seen)
			}
			if !slices.Equal(best.ASPath, want.ASPath) {
				return "", fmt.Errorf("the best path has %s", seen)
			}
			if want.NextHop != "" && best.NextHop != want.NextHop {
				return "", fmt.Errorf("the best path has %s", seen)
			}
			return "next hop " + best.NextHop, nil
		},
	}
}

func bestPath(paths []bgpPath) (bgpPath, bool) {
	for _, p := range paths {
		if p.Best {
			return p, true
		}
	}
	return bgpPath{}, false
}

func formatASPath(path []uint32) string {
	parts := make([]string, len(path))
	for i, asn := range path {
		parts[i] = strconv.FormatUint(uint64(asn), 10)
	}
	return strings.Join(parts, " ")
}

// installedCheck holds when zebra has put the BGP route to a prefix in the
// kernel routing table of an FRR router.
func installedCheck(want expectedRoute) Check {
	return Check{
		Name: fmt.Sprintf("%s has the BGP route to %s in its kernel table", want.Router.Name, want.Prefix),
		Run: func(ctx context.Context, nodes Runner) (string, error) {
			out, err := nodes.Exec(ctx, want.Router.Name, vtysh("show ip route "+want.Prefix+" json")...)
			if err != nil {
				return "", err
			}
			routes, err := parseFRRRoute(out, want.Prefix)
			if err != nil {
				return "", err
			}
			for _, r := range routes {
				if r.Protocol != "bgp" || !r.Installed || len(r.NextHops) == 0 {
					continue
				}
				if want.NextHop != "" && !slices.Contains(r.NextHops, want.NextHop) {
					return "", fmt.Errorf("the installed route goes through %s, not %s",
						strings.Join(r.NextHops, ", "), want.NextHop)
				}
				return "through " + strings.Join(r.NextHops, ", "), nil
			}
			return "", fmt.Errorf("zebra has no installed BGP route among %d routes to the prefix", len(routes))
		},
	}
}

// kernelRouteCheck holds when the kernel of a router would forward a packet
// that arrives from the exchange for a statically routed prefix to the
// gateway of the route. It asks the kernel for its forwarding decision with
// "ip route get", giving the source and the incoming interface of the packet.
func kernelRouteCheck(lab *models.Lab, router models.Router, kr models.KernelRoute) Check {
	gateway, _ := lab.Gateway(router.Name, kr)

	// The destination is the loopback inside the prefix. The source is a
	// loopback of another AS, as if the packet came in from the exchange.
	prefix, _ := netip.ParsePrefix(kr.Prefix)
	destination := prefix.Addr().Next().String()
	var source string
	for _, r := range lab.Routers {
		if r.Prefix == kr.Prefix && r.Loopback != "" {
			destination = r.Loopback
		}
		if source == "" && r.Loopback != "" && r.ASN != router.ASN {
			source = r.Loopback
		}
	}
	var exchangeInterface string
	for _, n := range lab.Neighbors(router.Name) {
		if n.RouteServer {
			exchangeInterface = n.LocalInterface
			break
		}
	}

	args := []string{"ip", "-json", "route", "get", destination}
	if source != "" && exchangeInterface != "" {
		args = append(args, "from", source, "iif", exchangeInterface)
	}
	return Check{
		Name: fmt.Sprintf("%s forwards traffic from the exchange for %s to %s", router.Name, kr.Prefix, gateway),
		Run: func(ctx context.Context, nodes Runner) (string, error) {
			out, err := nodes.Exec(ctx, router.Name, args...)
			if err != nil {
				return "", err
			}
			var decision []struct {
				Gateway string `json:"gateway"`
				Device  string `json:"dev"`
			}
			if err := json.Unmarshal(out, &decision); err != nil || len(decision) != 1 {
				return "", fmt.Errorf("unexpected answer from %q: %s", strings.Join(args, " "), snippet(out))
			}
			if decision[0].Gateway != gateway {
				return "", fmt.Errorf("the kernel would send it to %q on %s", decision[0].Gateway, decision[0].Device)
			}
			return "out of " + decision[0].Device, nil
		},
	}
}

// pingChecks returns a ping check for each ordered pair of loopbacks in
// different ASes.
func pingChecks(lab *models.Lab) []Check {
	var checks []Check
	for _, from := range lab.Routers {
		for _, to := range lab.Routers {
			if from.Loopback != "" && to.Loopback != "" && from.ASN != to.ASN {
				checks = append(checks, pingCheck(from, to))
			}
		}
	}
	return checks
}

// pingCheck holds when three echo requests between two loopbacks are all
// answered.
func pingCheck(from, to models.Router) Check {
	return Check{
		Name: fmt.Sprintf("ping from %s (%s) to %s (%s)", from.Loopback, from.Name, to.Loopback, to.Name),
		Run: func(ctx context.Context, nodes Runner) (string, error) {
			out, err := nodes.Exec(ctx, from.Name, "ping", "-c", "3", "-W", "2", "-I", from.Loopback, to.Loopback)
			summary := pingSummary(out)
			if err != nil {
				if summary != "" {
					return "", fmt.Errorf("%s", summary)
				}
				return "", err
			}
			if !strings.Contains(summary, " 0% packet loss") {
				return "", fmt.Errorf("%s", summary)
			}
			return summary, nil
		},
	}
}

// pingSummary returns the line of the ping output that counts the packets.
func pingSummary(out []byte) string {
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "packet loss") {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// metricsCheck holds when Prometheus has scraped from a GoBGP router the
// session state metric of each of its neighbors, with the value for an
// established session.
func metricsCheck(lab *models.Lab, router models.Router, opts Options) Check {
	const metric = "bgp_peer_session_state"
	return Check{
		Name: fmt.Sprintf("prometheus has %s = %d for every neighbor of %s", metric, sessionEstablished, router.Name),
		Run: func(ctx context.Context, _ Runner) (string, error) {
			samples, err := promQuery(ctx, opts.HTTP, opts.PrometheusURL, fmt.Sprintf(`%s{node=%q}`, metric, router.Name))
			if err != nil {
				return "", err
			}
			if len(samples) == 0 {
				return "", fmt.Errorf("prometheus has no %s series for node %s", metric, router.Name)
			}
			values := map[string]string{}
			for _, s := range samples {
				values[s.Labels["peer"]] = s.Value
			}
			for _, n := range lab.Neighbors(router.Name) {
				value, ok := values[n.Address]
				if !ok {
					return "", fmt.Errorf("no series for peer %s", n.Address)
				}
				if value != strconv.Itoa(sessionEstablished) {
					state, _ := strconv.Atoi(value)
					return "", fmt.Errorf("peer %s has the value %s (%s)", n.Address, value, sessionStateName(state))
				}
			}
			return fmt.Sprintf("%d series", len(samples)), nil
		},
	}
}

// dashboardCheck holds when every query of every dashboard that Grafana has
// loaded returns at least one series through the Grafana data source.
func dashboardCheck(opts Options) Check {
	return Check{
		Name: "every panel of the Grafana dashboards returns data",
		Run: func(ctx context.Context, _ Runner) (string, error) {
			queries, err := grafanaPanelQueries(ctx, opts.HTTP, opts.GrafanaURL)
			if err != nil {
				return "", err
			}
			if len(queries) == 0 {
				return "", fmt.Errorf("grafana has no dashboard with panel queries")
			}
			var seen []string
			for _, q := range queries {
				series, err := grafanaSeries(ctx, opts.HTTP, opts.GrafanaURL, q)
				if err != nil {
					return "", fmt.Errorf("panel %q: %w", q.Panel, err)
				}
				if series == 0 {
					return "", fmt.Errorf("panel %q: the query %s returns no data", q.Panel, q.Expr)
				}
				seen = append(seen, fmt.Sprintf("%q: %d series", q.Panel, series))
			}
			return strings.Join(seen, "; "), nil
		},
	}
}
