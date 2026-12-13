package models

import (
	"errors"
	"fmt"
	"net/netip"
)

// Validate checks that the lab is consistent and that the generator can render
// it. It returns every problem it finds, not only the first one.
func (l *Lab) Validate() error {
	var errs []error
	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf(format, args...))
	}

	if l.Name == "" {
		fail("the lab has no name")
	}
	for _, image := range []struct{ name, ref string }{
		{"FRR", l.Images.FRR}, {"GoBGP", l.Images.GoBGP}, {"switch", l.Images.Switch},
		{"Prometheus", l.Images.Prometheus}, {"Grafana", l.Images.Grafana},
	} {
		if image.ref == "" {
			fail("the %s image is not set", image.name)
		}
	}
	if l.Images.GoBGPVersion == "" {
		fail("the GoBGP version is not set")
	}
	if l.Timers.Keepalive <= 0 || l.Timers.Hold <= l.Timers.Keepalive || l.Timers.ConnectRetry <= 0 {
		fail("timers must be positive and the hold time longer than the keepalive: %+v", l.Timers)
	}
	for _, port := range []struct {
		name   string
		number int
	}{
		{"metrics", l.Monitoring.MetricsPort}, {"Prometheus", l.Monitoring.PrometheusPort},
		{"Grafana", l.Monitoring.GrafanaPort},
	} {
		if port.number < 1 || port.number > 65535 {
			fail("the %s port %d is out of range", port.name, port.number)
		}
	}

	// The monitoring nodes take their names first.
	nodeNames := map[string]bool{PrometheusNode: true, GrafanaNode: true}
	claim := func(kind, name string) {
		switch {
		case name == "":
			fail("a %s has no name", kind)
		case nodeNames[name]:
			fail("node name %q is used twice or is reserved", name)
		default:
			nodeNames[name] = true
		}
	}

	routerIDs := map[string]string{}
	prefixes := map[string]string{}
	for _, r := range l.Routers {
		claim("router", r.Name)
		if r.Daemon != FRR && r.Daemon != GoBGP {
			fail("router %s: unknown daemon %q", r.Name, r.Daemon)
		}
		if r.ASN == 0 {
			fail("router %s: AS number is not set", r.Name)
		}
		if id, err := netip.ParseAddr(r.RouterID); err != nil || !id.Is4() {
			fail("router %s: router ID %q is not an IPv4 address", r.Name, r.RouterID)
		} else if other, dup := routerIDs[r.RouterID]; dup {
			fail("router %s: router ID %s is also used by %s", r.Name, r.RouterID, other)
		} else {
			routerIDs[r.RouterID] = r.Name
		}
		if r.RouteServer && r.Daemon != GoBGP {
			fail("router %s: the generator renders a route server only for GoBGP", r.Name)
		}
		if r.RouteReflector && r.Daemon != FRR {
			fail("router %s: the generator renders a route reflector only for FRR", r.Name)
		}
		if (r.Prefix == "") != (r.Loopback == "") {
			fail("router %s: Prefix and Loopback must be set together", r.Name)
		}
		if r.Prefix != "" {
			if r.Daemon != FRR {
				fail("router %s: the generator originates a prefix only on FRR", r.Name)
			}
			prefix, err := parsePrefix(r.Prefix)
			if err != nil {
				fail("router %s: prefix: %v", r.Name, err)
			} else if addr, err := netip.ParseAddr(r.Loopback); err != nil || !prefix.Contains(addr) {
				fail("router %s: loopback %q is not an address inside %s", r.Name, r.Loopback, r.Prefix)
			}
			if other, dup := prefixes[r.Prefix]; dup {
				fail("router %s: prefix %s is also originated by %s", r.Name, r.Prefix, other)
			} else {
				prefixes[r.Prefix] = r.Name
			}
		}
		if len(r.KernelRoutes) > 0 && (r.Daemon != GoBGP || r.RouteServer) {
			fail("router %s: kernel routes are rendered only for GoBGP routers that are not route servers", r.Name)
		}
	}

	segmentNames := map[string]bool{}
	addresses := map[string]string{}
	for _, seg := range l.Segments {
		if seg.Name == "" || segmentNames[seg.Name] {
			fail("segment name %q is empty or used twice", seg.Name)
		}
		segmentNames[seg.Name] = true
		if seg.Switch != "" {
			claim("switch", seg.Switch)
			if len(seg.Members) < 2 {
				fail("segment %s: a LAN needs at least two members", seg.Name)
			}
		} else if len(seg.Members) != 2 {
			fail("segment %s: a direct link has exactly two members, found %d", seg.Name, len(seg.Members))
		}
		subnet, err := parsePrefix(seg.Subnet)
		if err != nil {
			fail("segment %s: subnet: %v", seg.Name, err)
		}
		seen := map[string]bool{}
		for _, m := range seg.Members {
			if _, ok := l.Router(m.Router); !ok {
				fail("segment %s: unknown router %q", seg.Name, m.Router)
			}
			if seen[m.Router] {
				fail("segment %s: router %s is attached twice", seg.Name, m.Router)
			}
			seen[m.Router] = true
			addr, aerr := netip.ParseAddr(m.Address)
			switch {
			case aerr != nil:
				fail("segment %s: address %q of %s does not parse", seg.Name, m.Address, m.Router)
			case err == nil && (!subnet.Contains(addr) || addr == subnet.Addr()):
				fail("segment %s: address %s of %s is not a host address in %s", seg.Name, m.Address, m.Router, seg.Subnet)
			}
			if other, dup := addresses[m.Address]; dup {
				fail("segment %s: address %s of %s is also used by %s", seg.Name, m.Address, m.Router, other)
			} else {
				addresses[m.Address] = m.Router
			}
		}
	}

	sessions := map[[2]string]bool{}
	for _, s := range l.Sessions {
		a, okA := l.Router(s.A)
		b, okB := l.Router(s.B)
		if !okA || !okB || s.A == s.B {
			fail("session %s-%s: needs two different known routers", s.A, s.B)
			continue
		}
		key := [2]string{min(s.A, s.B), max(s.A, s.B)}
		if sessions[key] {
			fail("session %s-%s is declared twice", s.A, s.B)
		}
		sessions[key] = true
		seg, ok := l.segment(s.Segment)
		if !ok {
			fail("session %s-%s: unknown segment %q", s.A, s.B, s.Segment)
		} else {
			_, onA := seg.address(s.A)
			_, onB := seg.address(s.B)
			if !onA || !onB {
				fail("session %s-%s: both routers must be on segment %s", s.A, s.B, s.Segment)
			}
		}
		if (a.RouteServer || b.RouteServer) && a.ASN == b.ASN {
			fail("session %s-%s: a route server and its client must be in different ASes", s.A, s.B)
		}
		if a.RouteServer && b.RouteServer {
			fail("session %s-%s: two route servers cannot peer", s.A, s.B)
		}
	}

	for _, r := range l.Routers {
		// The export policy towards eBGP neighbors is the list of prefixes of
		// the AS, so the list cannot be empty.
		if !r.RouteServer && l.HasExternalNeighbors(r.Name) && len(l.PrefixesOf(r.ASN)) == 0 {
			fail("router %s: AS %d has eBGP sessions but originates no prefix", r.Name, r.ASN)
		}
		for _, kr := range r.KernelRoutes {
			if _, err := parsePrefix(kr.Prefix); err != nil {
				fail("router %s: kernel route: %v", r.Name, err)
			}
			if _, ok := l.Gateway(r.Name, kr); !ok {
				fail("router %s: kernel route to %s: %s and %s are not both on segment %q", r.Name, kr.Prefix, r.Name, kr.Via, kr.Segment)
			}
		}
	}

	return errors.Join(errs...)
}

// parsePrefix parses an IPv4 prefix and rejects one with host bits set, so
// that a prefix is always written the way the daemons print it.
func parsePrefix(s string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("%q is not a prefix", s)
	}
	if !p.Addr().Is4() || p != p.Masked() {
		return netip.Prefix{}, fmt.Errorf("%q is not an IPv4 network address with a prefix length", s)
	}
	return p, nil
}
