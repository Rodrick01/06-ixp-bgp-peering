package models

import (
	"reflect"
	"strings"
	"testing"
)

// testLab is a small lab with every feature of the model: a route server, a
// LAN with a switch, two direct links, a route reflector, an originated
// prefix on each side and a kernel route. Its addresses come from the
// documentation ranges.
func testLab() *Lab {
	return &Lab{
		Name: "test",
		Images: Images{
			FRR: "frr:1", GoBGP: "gobgp:1", GoBGPVersion: "1",
			Switch: "switch:1", Prometheus: "prometheus:1", Grafana: "grafana:1",
		},
		Timers:     Timers{Keepalive: 3, Hold: 9, ConnectRetry: 5},
		Monitoring: Monitoring{MetricsPort: 2112, PrometheusPort: 9090, GrafanaPort: 3000},
		Routers: []Router{
			{Name: "rs", Daemon: GoBGP, ASN: 64500, RouterID: "192.0.2.126", RouteServer: true},
			{Name: "a1", Daemon: FRR, ASN: 64501, RouterID: "192.0.2.1", RouteReflector: true},
			{
				Name: "a2", Daemon: GoBGP, ASN: 64501, RouterID: "192.0.2.2",
				KernelRoutes: []KernelRoute{{Prefix: "198.51.100.0/24", Via: "a1", Segment: "a1-a2"}},
			},
			{Name: "a3", Daemon: FRR, ASN: 64501, RouterID: "192.0.2.3", Prefix: "198.51.100.0/24", Loopback: "198.51.100.1"},
			{Name: "b1", Daemon: FRR, ASN: 64502, RouterID: "192.0.2.11", Prefix: "203.0.113.0/24", Loopback: "203.0.113.1"},
		},
		Segments: []Segment{
			{
				Name: "exchange", Subnet: "192.0.2.0/25", Switch: "sw",
				Members: []Member{
					{Router: "rs", Address: "192.0.2.126"},
					{Router: "a1", Address: "192.0.2.1"},
					{Router: "a2", Address: "192.0.2.2"},
					{Router: "b1", Address: "192.0.2.11"},
				},
			},
			{
				Name: "a1-a3", Subnet: "192.0.2.128/30",
				Members: []Member{{Router: "a1", Address: "192.0.2.129"}, {Router: "a3", Address: "192.0.2.130"}},
			},
			{
				Name: "a1-a2", Subnet: "192.0.2.132/30",
				Members: []Member{{Router: "a1", Address: "192.0.2.133"}, {Router: "a2", Address: "192.0.2.134"}},
			},
		},
		Sessions: []Session{
			{A: "rs", B: "a1", Segment: "exchange"},
			{A: "rs", B: "a2", Segment: "exchange"},
			{A: "rs", B: "b1", Segment: "exchange"},
			{A: "a1", B: "a3", Segment: "a1-a3"},
			{A: "a1", B: "a2", Segment: "a1-a2"},
		},
	}
}

func TestInterfacesAreNumberedInSegmentOrder(t *testing.T) {
	got := testLab().Interfaces("a1")
	want := []Interface{
		{Name: "eth1", Address: "192.0.2.1", CIDR: "192.0.2.1/25", Segment: "exchange", Description: "exchange LAN"},
		{Name: "eth2", Address: "192.0.2.129", CIDR: "192.0.2.129/30", Segment: "a1-a3", Description: "to a3"},
		{Name: "eth3", Address: "192.0.2.133", CIDR: "192.0.2.133/30", Segment: "a1-a2", Description: "to a2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Interfaces(a1):\n got %+v\nwant %+v", got, want)
	}
}

func TestLinksJoinMembersDirectlyOrThroughTheSwitch(t *testing.T) {
	got := testLab().Links()
	want := []Link{
		{A: "rs:eth1", B: "sw:eth1"},
		{A: "a1:eth1", B: "sw:eth2"},
		{A: "a2:eth1", B: "sw:eth3"},
		{A: "b1:eth1", B: "sw:eth4"},
		{A: "a1:eth2", B: "a3:eth1"},
		{A: "a1:eth3", B: "a2:eth2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Links():\n got %+v\nwant %+v", got, want)
	}
}

func TestNeighborsSeenFromEachRole(t *testing.T) {
	lab := testLab()
	tests := []struct {
		router string
		want   []Neighbor
	}{
		{
			// A route server sees clients.
			router: "rs",
			want: []Neighbor{
				{Name: "a1", Address: "192.0.2.1", ASN: 64501, LocalAddress: "192.0.2.126", LocalInterface: "eth1", RouteServerClient: true},
				{Name: "a2", Address: "192.0.2.2", ASN: 64501, LocalAddress: "192.0.2.126", LocalInterface: "eth1", RouteServerClient: true},
				{Name: "b1", Address: "192.0.2.11", ASN: 64502, LocalAddress: "192.0.2.126", LocalInterface: "eth1", RouteServerClient: true},
			},
		},
		{
			// A reflector sees the route server and its iBGP clients. It
			// peers with a2 over their direct link, not over the exchange.
			router: "a1",
			want: []Neighbor{
				{Name: "rs", Address: "192.0.2.126", ASN: 64500, LocalAddress: "192.0.2.1", LocalInterface: "eth1", RouteServer: true},
				{Name: "a3", Address: "192.0.2.130", ASN: 64501, LocalAddress: "192.0.2.129", LocalInterface: "eth2", Internal: true, ReflectorClient: true},
				{Name: "a2", Address: "192.0.2.134", ASN: 64501, LocalAddress: "192.0.2.133", LocalInterface: "eth3", Internal: true, ReflectorClient: true},
			},
		},
		{
			// A reflector client sees a plain iBGP neighbor.
			router: "a3",
			want: []Neighbor{
				{Name: "a1", Address: "192.0.2.129", ASN: 64501, LocalAddress: "192.0.2.130", LocalInterface: "eth1", Internal: true},
			},
		},
	}
	for _, tt := range tests {
		if got := lab.Neighbors(tt.router); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Neighbors(%s):\n got %+v\nwant %+v", tt.router, got, tt.want)
		}
	}
}

func TestHasExternalNeighbors(t *testing.T) {
	lab := testLab()
	for router, want := range map[string]bool{"rs": true, "a1": true, "a2": true, "a3": false, "b1": true} {
		if got := lab.HasExternalNeighbors(router); got != want {
			t.Errorf("HasExternalNeighbors(%s) = %v, want %v", router, got, want)
		}
	}
}

func TestPrefixesOf(t *testing.T) {
	lab := testLab()
	if got, want := lab.PrefixesOf(64501), []string{"198.51.100.0/24"}; !reflect.DeepEqual(got, want) {
		t.Errorf("PrefixesOf(64501) = %v, want %v", got, want)
	}
	if got := lab.PrefixesOf(64500); got != nil {
		t.Errorf("PrefixesOf(64500) = %v, want none", got)
	}
}

func TestGateway(t *testing.T) {
	lab := testLab()
	got, ok := lab.Gateway("a2", KernelRoute{Prefix: "198.51.100.0/24", Via: "a1", Segment: "a1-a2"})
	if !ok || got != "192.0.2.133" {
		t.Errorf("Gateway through a1 on a1-a2 = %q, %v; want 192.0.2.133, true", got, ok)
	}
	// a2 is not on the link between a1 and a3.
	if _, ok := lab.Gateway("a2", KernelRoute{Via: "a1", Segment: "a1-a3"}); ok {
		t.Error("Gateway accepted a segment the router is not on")
	}
}

func TestNodes(t *testing.T) {
	got := testLab().Nodes()
	want := []string{"rs", "a1", "a2", "a3", "b1", "sw", "prometheus", "grafana"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Nodes() = %v, want %v", got, want)
	}
}

func TestValidateAcceptsTheTestLab(t *testing.T) {
	if err := testLab().Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}
}

func TestValidateRejects(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(l *Lab)
		wantErr string
	}{
		{"no name", func(l *Lab) { l.Name = "" }, "the lab has no name"},
		{"missing image", func(l *Lab) { l.Images.FRR = "" }, "the FRR image is not set"},
		{"hold not longer than keepalive", func(l *Lab) { l.Timers.Hold = 3 }, "timers must be positive"},
		{"port out of range", func(l *Lab) { l.Monitoring.MetricsPort = 70000 }, "the metrics port 70000 is out of range"},
		{"duplicate router", func(l *Lab) { l.Routers[1].Name = "rs" }, `node name "rs" is used twice`},
		{"reserved node name", func(l *Lab) { l.Segments[0].Switch = "grafana" }, `node name "grafana" is used twice or is reserved`},
		{"unknown daemon", func(l *Lab) { l.Routers[1].Daemon = "bird" }, `unknown daemon "bird"`},
		{"no AS number", func(l *Lab) { l.Routers[1].ASN = 0 }, "AS number is not set"},
		{"bad router ID", func(l *Lab) { l.Routers[1].RouterID = "one" }, "is not an IPv4 address"},
		{"duplicate router ID", func(l *Lab) { l.Routers[1].RouterID = "192.0.2.126" }, "is also used by rs"},
		{"route server on FRR", func(l *Lab) { l.Routers[1].RouteServer = true }, "route server only for GoBGP"},
		{"route reflector on GoBGP", func(l *Lab) { l.Routers[2].RouteReflector = true }, "route reflector only for FRR"},
		{"prefix without loopback", func(l *Lab) { l.Routers[3].Loopback = "" }, "Prefix and Loopback must be set together"},
		{"prefix on GoBGP", func(l *Lab) {
			l.Routers[2].Prefix, l.Routers[2].Loopback = "192.0.2.192/26", "192.0.2.193"
		}, "originates a prefix only on FRR"},
		{"prefix with host bits", func(l *Lab) { l.Routers[3].Prefix = "198.51.100.1/24" }, "is not an IPv4 network address"},
		{"loopback outside the prefix", func(l *Lab) { l.Routers[3].Loopback = "203.0.113.9" }, "is not an address inside 198.51.100.0/24"},
		{"prefix originated twice", func(l *Lab) {
			l.Routers[4].Prefix, l.Routers[4].Loopback = "198.51.100.0/24", "198.51.100.2"
		}, "is also originated by a3"},
		{"kernel route on FRR", func(l *Lab) {
			l.Routers[1].KernelRoutes = []KernelRoute{{Prefix: "203.0.113.0/24", Via: "a3", Segment: "a1-a3"}}
		}, "kernel routes are rendered only for GoBGP"},
		{"kernel route through a foreign segment", func(l *Lab) { l.Routers[2].KernelRoutes[0].Segment = "a1-a3" }, `are not both on segment "a1-a3"`},
		{"link with three members", func(l *Lab) {
			l.Segments[1].Members = append(l.Segments[1].Members, Member{Router: "b1", Address: "192.0.2.131"})
		}, "a direct link has exactly two members, found 3"},
		{"bad subnet", func(l *Lab) { l.Segments[1].Subnet = "192.0.2.129/30" }, "is not an IPv4 network address"},
		{"member is not a router", func(l *Lab) { l.Segments[1].Members[1].Router = "nobody" }, `unknown router "nobody"`},
		{"address outside the subnet", func(l *Lab) { l.Segments[1].Members[1].Address = "192.0.2.200" }, "is not a host address in 192.0.2.128/30"},
		{"address used twice", func(l *Lab) { l.Segments[0].Members[2].Address = "192.0.2.1" }, "is also used by a1"},
		{"session with an unknown router", func(l *Lab) { l.Sessions[0].B = "nobody" }, "needs two different known routers"},
		{"session declared twice", func(l *Lab) {
			l.Sessions = append(l.Sessions, Session{A: "a1", B: "rs", Segment: "exchange"})
		}, "is declared twice"},
		{"session over a segment one end is not on", func(l *Lab) { l.Sessions[3].Segment = "a1-a2" }, "both routers must be on segment a1-a2"},
		{"route server inside the client AS", func(l *Lab) { l.Routers[0].ASN = 64501 }, "must be in different ASes"},
		{"AS with eBGP and no prefix", func(l *Lab) {
			l.Routers[4].Prefix, l.Routers[4].Loopback = "", ""
		}, "AS 64502 has eBGP sessions but originates no prefix"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lab := testLab()
			tt.mutate(lab)
			err := lab.Validate()
			if err == nil {
				t.Fatalf("Validate() = nil, want an error containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Validate() = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}
