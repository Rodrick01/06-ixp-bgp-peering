package verify

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/Rodrick01/06-ixp-bgp-peering/internal/models"
)

// Failover is a test that changes the lab for a moment. An AS has two routers
// on the exchange, and the route server prefers the announcements of one of
// them. The test shuts down the session between that router and the route
// server, checks that the other members now reach the AS through its second
// router, and brings the session back.
type Failover struct {
	lab *models.Lab
	// Primary is the router whose session is shut down. Backup is the router
	// that must take over.
	Primary models.Router
	Backup  models.Router
	// RouteServer is the route server as a neighbor of Primary.
	RouteServer models.Neighbor
}

// PlanFailover picks the routers of the test from the model: the first AS
// that has two clients on a route server.
func PlanFailover(lab *models.Lab) (*Failover, error) {
	for _, rs := range lab.Routers {
		if !rs.RouteServer {
			continue
		}
		for _, client := range lab.Neighbors(rs.Name) {
			exits := exchangeExits(lab, rs.Name, client.ASN)
			if len(exits) < 2 {
				continue
			}
			primary, _ := lab.Router(exits[0].Name)
			backup, _ := lab.Router(exits[1].Name)
			if primary.Daemon != models.FRR {
				return nil, fmt.Errorf("the failover test shuts a session down with vtysh, and %s does not run FRR", primary.Name)
			}
			f := &Failover{lab: lab, Primary: primary, Backup: backup}
			for _, n := range lab.Neighbors(primary.Name) {
				if n.Name == rs.Name {
					f.RouteServer = n
				}
			}
			return f, nil
		}
	}
	return nil, fmt.Errorf("no AS of the lab has two routers on a route server")
}

// Shut shuts down the session of the primary router with the route server.
func (f *Failover) Shut(ctx context.Context, nodes Runner) error {
	return f.configure(ctx, nodes, fmt.Sprintf("neighbor %s shutdown", f.RouteServer.Address))
}

// Restore brings the session back.
func (f *Failover) Restore(ctx context.Context, nodes Runner) error {
	return f.configure(ctx, nodes, fmt.Sprintf("no neighbor %s shutdown", f.RouteServer.Address))
}

// configure runs one command in the BGP configuration of the primary router.
// It changes the running configuration only, not the file of the node.
func (f *Failover) configure(ctx context.Context, nodes Runner, command string) error {
	_, err := nodes.Exec(ctx, f.Primary.Name, "vtysh",
		"-c", "configure terminal",
		"-c", fmt.Sprintf("router bgp %d", f.Primary.ASN),
		"-c", command)
	return err
}

// Checks returns what must hold while the session is down: the route server
// has lost the session, the routers of the other ASes on the exchange reach
// the prefixes of the AS through the backup router, and the loopbacks still
// answer each other.
func (f *Failover) Checks() []Check {
	var checks []Check
	rs, _ := f.lab.Router(f.RouteServer.Name)
	for _, client := range f.lab.Neighbors(rs.Name) {
		if client.Name == f.Primary.Name {
			checks = append(checks, sessionDownCheck(rs, client))
		}
	}
	prefixes := f.lab.PrefixesOf(f.Primary.ASN)
	for _, want := range expectedRoutes(f.lab, f.Primary.Name) {
		if want.NextHop == "" || !slices.Contains(prefixes, want.Prefix) {
			continue
		}
		checks = append(checks, routeCheck(want))
		if want.Router.Daemon == models.FRR {
			checks = append(checks, installedCheck(want))
		}
	}
	return append(checks, pingChecks(f.lab)...)
}

// sessionDownCheck holds when a route server does not have an established
// session with a client.
func sessionDownCheck(rs models.Router, client models.Neighbor) Check {
	return Check{
		Name: fmt.Sprintf("%s has no established session with %s (%s)", rs.Name, client.Name, client.Address),
		Run: func(ctx context.Context, nodes Runner) (string, error) {
			out, err := nodes.Exec(ctx, rs.Name, gobgp("neighbor")...)
			if err != nil {
				return "", err
			}
			states, err := parseGoBGPNeighbors(out)
			if err != nil {
				return "", err
			}
			state, ok := states[client.Address]
			if !ok {
				return "", fmt.Errorf("neighbor %s is not in the neighbor list", client.Address)
			}
			if state == sessionEstablished {
				return "", fmt.Errorf("the session is still established")
			}
			return "the session is " + sessionStateName(state), nil
		},
	}
}

// Run shuts the session down, repeats the checks until they pass or ctx ends,
// and brings the session back whatever the result was.
func (f *Failover) Run(ctx context.Context, nodes Runner, interval time.Duration, progress io.Writer) ([]Outcome, bool, error) {
	if err := f.Shut(ctx, nodes); err != nil {
		return nil, false, fmt.Errorf("shutting the session down: %w", err)
	}
	outcomes, ok := Run(ctx, nodes, f.Checks(), interval, progress)

	// ctx may have ended, and the session must come back anyway.
	restore, cancel := context.WithTimeout(context.WithoutCancel(ctx), attemptTimeout)
	defer cancel()
	if err := f.Restore(restore, nodes); err != nil {
		return outcomes, false, fmt.Errorf("bringing the session back: %w", err)
	}
	return outcomes, ok, nil
}
