// Package models describes the lab as data. The generated files and the checks
// in cmd/verify are all derived from one Lab value, so an address or an AS
// number is written in one place only.
package models

import (
	"fmt"
	"net/netip"
)

// Daemon is the routing software a router runs.
type Daemon string

const (
	// FRR routers run FRRouting. Its zebra daemon installs BGP routes in the
	// kernel.
	FRR Daemon = "frr"
	// GoBGP routers run gobgpd, which keeps routes in its own RIB and does not
	// touch the kernel routing table.
	GoBGP Daemon = "gobgp"
)

// Names of the monitoring nodes. Every lab has both.
const (
	PrometheusNode = "prometheus"
	GrafanaNode    = "grafana"
)

// Lab is the whole lab.
type Lab struct {
	Name       string
	Images     Images
	Timers     Timers
	Monitoring Monitoring
	Routers    []Router
	Segments   []Segment
	Sessions   []Session
}

// Images are the container images of the lab nodes.
type Images struct {
	FRR string
	// GoBGP is built locally from images/gobgp. GoBGPVersion is the upstream
	// release that the build downloads.
	GoBGP        string
	GoBGPVersion string
	Switch       string
	Prometheus   string
	Grafana      string
}

// Timers are the BGP timers of every session, in seconds.
type Timers struct {
	Keepalive    int
	Hold         int
	ConnectRetry int
}

// Monitoring holds the ports of the metrics path.
type Monitoring struct {
	// MetricsPort is the port where every gobgpd serves /metrics.
	MetricsPort int
	// PrometheusPort and GrafanaPort are published on 127.0.0.1 of the host.
	PrometheusPort int
	GrafanaPort    int
}

// Router is a BGP speaker.
type Router struct {
	Name     string
	Daemon   Daemon
	ASN      uint32
	RouterID string
	// RouteServer makes the router treat every neighbor as a route-server
	// client: it passes routes between them without adding its AS to the path
	// and without changing the next hop.
	RouteServer bool
	// RouteReflector makes the router reflect routes between its iBGP
	// neighbors. All of them are its clients.
	RouteReflector bool
	// Prefix is the network the router originates in BGP. Loopback is an
	// address inside it that the router answers on.
	Prefix   string
	Loopback string
	// KernelRoutes are static routes added to the kernel routing table of the
	// node.
	KernelRoutes []KernelRoute
}

// KernelRoute is a static route to Prefix through the address that the router
// named Via has on Segment.
type KernelRoute struct {
	Prefix  string
	Via     string
	Segment string
}

// Segment is a layer 2 network. With two members and no switch it is a direct
// link. With a switch it is a LAN: every member connects to a node that
// bridges them.
type Segment struct {
	Name    string
	Subnet  string
	Switch  string
	Members []Member
}

// Member is the attachment of a router to a segment. Address is a host
// address inside the subnet of the segment, without the prefix length.
type Member struct {
	Router  string
	Address string
}

// Session is a BGP session between two routers. They peer over the addresses
// they have on Segment.
type Session struct {
	A       string
	B       string
	Segment string
}

// Interface is a data interface of a router, derived from the segments.
type Interface struct {
	Name        string
	Address     string // host address
	CIDR        string // host address with the prefix length of the segment
	Segment     string
	Description string
}

// Neighbor is one end of a session seen from the other end.
type Neighbor struct {
	Name           string
	Address        string
	ASN            uint32
	LocalAddress   string
	LocalInterface string
	// Internal is true for iBGP.
	Internal bool
	// RouteServer is true when the neighbor is a route server.
	RouteServer bool
	// RouteServerClient is true when the local router is a route server.
	RouteServerClient bool
	// ReflectorClient is true when the local router reflects routes to this
	// neighbor.
	ReflectorClient bool
}

// Link is a wire between two interfaces, each written as "node:interface".
type Link struct {
	A string
	B string
}

// Router returns the router called name.
func (l *Lab) Router(name string) (Router, bool) {
	for _, r := range l.Routers {
		if r.Name == name {
			return r, true
		}
	}
	return Router{}, false
}

// Nodes returns the names of all the nodes of the lab: the routers, the
// switches of the LANs, Prometheus and Grafana.
func (l *Lab) Nodes() []string {
	var out []string
	for _, r := range l.Routers {
		out = append(out, r.Name)
	}
	for _, seg := range l.Segments {
		if seg.Switch != "" {
			out = append(out, seg.Switch)
		}
	}
	return append(out, PrometheusNode, GrafanaNode)
}

// Interfaces returns the data interfaces of a router. They are numbered from
// eth1 in the order of the segments, because eth0 is the management interface
// that Containerlab adds.
func (l *Lab) Interfaces(router string) []Interface {
	var out []Interface
	for _, seg := range l.Segments {
		for _, m := range seg.Members {
			if m.Router != router {
				continue
			}
			out = append(out, Interface{
				Name:        fmt.Sprintf("eth%d", len(out)+1),
				Address:     m.Address,
				CIDR:        fmt.Sprintf("%s/%d", m.Address, prefixBits(seg.Subnet)),
				Segment:     seg.Name,
				Description: seg.describeFor(router),
			})
		}
	}
	return out
}

// describeFor says what the segment is from the point of view of one member.
func (s Segment) describeFor(router string) string {
	if s.Switch != "" {
		return s.Name + " LAN"
	}
	for _, m := range s.Members {
		if m.Router != router {
			return "to " + m.Router
		}
	}
	return s.Name
}

// Links returns the wires of the lab. A direct link joins its two members. A
// LAN joins each member to a port of its switch.
func (l *Lab) Links() []Link {
	var out []Link
	for _, seg := range l.Segments {
		if seg.Switch == "" {
			if len(seg.Members) == 2 {
				a, b := seg.Members[0].Router, seg.Members[1].Router
				out = append(out, Link{
					A: a + ":" + l.interfaceOn(a, seg.Name),
					B: b + ":" + l.interfaceOn(b, seg.Name),
				})
			}
			continue
		}
		for i, m := range seg.Members {
			out = append(out, Link{
				A: m.Router + ":" + l.interfaceOn(m.Router, seg.Name),
				B: fmt.Sprintf("%s:eth%d", seg.Switch, i+1),
			})
		}
	}
	return out
}

// interfaceOn returns the name of the interface a router has on a segment.
func (l *Lab) interfaceOn(router, segment string) string {
	for _, ifc := range l.Interfaces(router) {
		if ifc.Segment == segment {
			return ifc.Name
		}
	}
	return ""
}

// segment returns the segment called name.
func (l *Lab) segment(name string) (Segment, bool) {
	for _, seg := range l.Segments {
		if seg.Name == name {
			return seg, true
		}
	}
	return Segment{}, false
}

func (s Segment) address(router string) (string, bool) {
	for _, m := range s.Members {
		if m.Router == router {
			return m.Address, true
		}
	}
	return "", false
}

// Neighbors returns the BGP neighbors of a router, in the order of the
// sessions.
func (l *Lab) Neighbors(router string) []Neighbor {
	local, ok := l.Router(router)
	if !ok {
		return nil
	}
	var out []Neighbor
	for _, s := range l.Sessions {
		var peerName string
		switch router {
		case s.A:
			peerName = s.B
		case s.B:
			peerName = s.A
		default:
			continue
		}
		peer, ok := l.Router(peerName)
		if !ok {
			continue
		}
		seg, ok := l.segment(s.Segment)
		if !ok {
			continue
		}
		localAddr, okLocal := seg.address(router)
		peerAddr, okPeer := seg.address(peerName)
		if !okLocal || !okPeer {
			continue
		}
		internal := local.ASN == peer.ASN
		out = append(out, Neighbor{
			Name:              peer.Name,
			Address:           peerAddr,
			ASN:               peer.ASN,
			LocalAddress:      localAddr,
			LocalInterface:    l.interfaceOn(router, seg.Name),
			Internal:          internal,
			RouteServer:       peer.RouteServer,
			RouteServerClient: local.RouteServer,
			ReflectorClient:   internal && local.RouteReflector,
		})
	}
	return out
}

// HasExternalNeighbors reports whether a router has at least one eBGP session.
func (l *Lab) HasExternalNeighbors(router string) bool {
	for _, n := range l.Neighbors(router) {
		if !n.Internal {
			return true
		}
	}
	return false
}

// PrefixesOf returns the prefixes originated inside an AS, in the order of
// the routers. They are what the AS announces to its eBGP neighbors.
func (l *Lab) PrefixesOf(asn uint32) []string {
	var out []string
	for _, r := range l.Routers {
		if r.ASN == asn && r.Prefix != "" {
			out = append(out, r.Prefix)
		}
	}
	return out
}

// Gateway returns the next hop address of a kernel route of router. It fails
// when router and the gateway are not both on the segment of the route.
func (l *Lab) Gateway(router string, kr KernelRoute) (string, bool) {
	seg, ok := l.segment(kr.Segment)
	if !ok {
		return "", false
	}
	if _, ok := seg.address(router); !ok {
		return "", false
	}
	return seg.address(kr.Via)
}

// prefixBits returns the prefix length of a CIDR, or 0 when it does not parse.
// Validate rejects such a lab before anything is rendered.
func prefixBits(cidr string) int {
	p, err := netip.ParsePrefix(cidr)
	if err != nil {
		return 0
	}
	return p.Bits()
}
