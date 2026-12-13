// Package lab holds the definition of the IXP lab. It is the only place where
// the addresses, the AS numbers and the image versions are written.
package lab

import "github.com/Rodrick01/06-ixp-bgp-peering/internal/models"

// gobgpVersion is the GoBGP release packaged by images/gobgp. The Dockerfile
// and its SHA256SUMS file must name the same release; a test checks it.
const gobgpVersion = "4.12.0"

// The prefix each member AS announces at the exchange.
const (
	prefixAS65001 = "10.1.4.0/24"
	prefixAS65003 = "10.3.3.0/24"
)

// IXP returns the lab: two member ASes that exchange routes through a route
// server on one exchange LAN.
//
// AS 65001 has three routers. r1 (FRR) and g2 (GoBGP) are on the exchange LAN.
// r4 (FRR) is behind r1 and originates the prefix of the AS. r1 reflects
// routes between r4 and g2. AS 65003 is the single router r3 (FRR), which
// originates its own prefix. rs is the GoBGP route server.
func IXP() *models.Lab {
	return &models.Lab{
		Name: "ixp-lab",
		Images: models.Images{
			FRR:          "quay.io/frrouting/frr:10.7.1",
			GoBGP:        "ixp-lab/gobgp:" + gobgpVersion,
			GoBGPVersion: gobgpVersion,
			Switch:       "alpine:3.24.4",
			Prometheus:   "prom/prometheus:v3.17.0",
			Grafana:      "grafana/grafana:13.3.3",
		},
		// Short timers, so a lost session shows up within seconds.
		Timers: models.Timers{Keepalive: 3, Hold: 9, ConnectRetry: 5},
		Monitoring: models.Monitoring{
			MetricsPort:    2112,
			PrometheusPort: 9090,
			GrafanaPort:    3000,
		},
		Routers: []models.Router{
			{Name: "rs", Daemon: models.GoBGP, ASN: 65686, RouterID: "10.173.176.254", RouteServer: true},
			{Name: "r1", Daemon: models.FRR, ASN: 65001, RouterID: "10.1.0.1", RouteReflector: true},
			{
				Name: "g2", Daemon: models.GoBGP, ASN: 65001, RouterID: "10.1.0.2",
				// gobgpd does not program the kernel. This route lets g2
				// forward what the exchange sends it for the prefix of its AS.
				KernelRoutes: []models.KernelRoute{{Prefix: prefixAS65001, Via: "r1", Segment: "r1-g2"}},
			},
			{Name: "r4", Daemon: models.FRR, ASN: 65001, RouterID: "10.1.0.4", Prefix: prefixAS65001, Loopback: "10.1.4.1"},
			{Name: "r3", Daemon: models.FRR, ASN: 65003, RouterID: "10.3.0.3", Prefix: prefixAS65003, Loopback: "10.3.3.1"},
		},
		Segments: []models.Segment{
			{
				Name: "exchange", Subnet: "10.173.176.0/24", Switch: "ix-switch",
				Members: []models.Member{
					{Router: "rs", Address: "10.173.176.254"},
					{Router: "r1", Address: "10.173.176.1"},
					{Router: "g2", Address: "10.173.176.2"},
					{Router: "r3", Address: "10.173.176.3"},
				},
			},
			{
				Name: "r1-r4", Subnet: "10.1.14.0/24",
				Members: []models.Member{
					{Router: "r1", Address: "10.1.14.1"},
					{Router: "r4", Address: "10.1.14.4"},
				},
			},
			{
				Name: "r1-g2", Subnet: "10.1.12.0/24",
				Members: []models.Member{
					{Router: "r1", Address: "10.1.12.1"},
					{Router: "g2", Address: "10.1.12.2"},
				},
			},
		},
		Sessions: []models.Session{
			{A: "rs", B: "r1", Segment: "exchange"},
			{A: "rs", B: "g2", Segment: "exchange"},
			{A: "rs", B: "r3", Segment: "exchange"},
			{A: "r1", B: "r4", Segment: "r1-r4"},
			{A: "r1", B: "g2", Segment: "r1-g2"},
		},
	}
}
