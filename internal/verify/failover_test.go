package verify

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Rodrick01/06-ixp-bgp-peering/internal/lab"
	"github.com/Rodrick01/06-ixp-bgp-peering/internal/models"
)

// The recording was made with every session up. These are the answers that
// change when r1 loses its session with the route server and r3 reaches
// AS 65001 through g2.
func duringFailover(t *testing.T) map[string]string {
	t.Helper()
	const (
		rsNeighbor = "rs__gobgp_--json_neighbor"
		r3BGPRoute = "r3__vtysh_-c_show_bgp_ipv4_unicast_10.1.4.0_24_json"
		r3IPRoute  = "r3__vtysh_-c_show_ip_route_10.1.4.0_24_json"
	)
	return map[string]string{
		// r1 is the first neighbor in the list of the route server.
		rsNeighbor: recorded(t, rsNeighbor, `"session_state":6`, `"session_state":3`),
		r3BGPRoute: recorded(t, r3BGPRoute, `"ip":"10.173.176.1"`, `"ip":"10.173.176.2"`),
		r3IPRoute:  recorded(t, r3IPRoute, `"ip":"10.173.176.1"`, `"ip":"10.173.176.2"`),
	}
}

// commandLog wraps a Runner and keeps the commands it ran, in order.
type commandLog struct {
	Runner
	commands []string
}

func (c *commandLog) Exec(ctx context.Context, node string, args ...string) ([]byte, error) {
	c.commands = append(c.commands, node+": "+strings.Join(args, " "))
	if args[0] == "vtysh" && args[2] == "configure terminal" {
		// A configuration command prints nothing.
		return nil, nil
	}
	return c.Runner.Exec(ctx, node, args...)
}

func TestPlanFailoverPicksThePreferredRouterAndTheNextOne(t *testing.T) {
	test, err := PlanFailover(lab.IXP())
	if err != nil {
		t.Fatal(err)
	}
	if test.Primary.Name != "r1" || test.Backup.Name != "g2" || test.RouteServer.Address != "10.173.176.254" {
		t.Errorf("PlanFailover() shuts %s towards %s and expects %s; want r1, 10.173.176.254 and g2",
			test.Primary.Name, test.RouteServer.Address, test.Backup.Name)
	}

	var names []string
	for _, c := range test.Checks() {
		names = append(names, c.Name)
	}
	want := []string{
		"rs has no established session with r1 (10.173.176.1)",
		"r3 has 10.1.4.0/24 with AS path [65001] and next hop 10.173.176.2",
		"r3 has the BGP route to 10.1.4.0/24 in its kernel table",
		"ping from 10.1.4.1 (r4) to 10.3.3.1 (r3)",
		"ping from 10.3.3.1 (r3) to 10.1.4.1 (r4)",
	}
	if !slices.Equal(names, want) {
		t.Errorf("the failover checks are\n%s\nwant\n%s", strings.Join(names, "\n"), strings.Join(want, "\n"))
	}
}

func TestPlanFailoverNeedsTwoRoutersOfAnASOnTheExchange(t *testing.T) {
	ixp := lab.IXP()
	// Without its session with the route server, g2 is no second exit.
	ixp.Sessions = slices.DeleteFunc(ixp.Sessions, func(s models.Session) bool {
		return s.A == "rs" && s.B == "g2"
	})
	if _, err := PlanFailover(ixp); err == nil || !strings.Contains(err.Error(), "no AS of the lab has two routers") {
		t.Errorf("PlanFailover() error = %v, want it to say that no AS has two routers on a route server", err)
	}
}

func TestFailoverShutsTheSessionChecksAndBringsItBack(t *testing.T) {
	test, err := PlanFailover(lab.IXP())
	if err != nil {
		t.Fatal(err)
	}
	nodes := &commandLog{Runner: replay{changed: duringFailover(t)}}

	outcomes, ok, err := test.Run(context.Background(), nodes, time.Millisecond, &bytes.Buffer{})
	if err != nil || !ok {
		t.Fatalf("Run() = %+v, %v, %v; want every check to pass", outcomes, ok, err)
	}
	if got := outcomes[0].Detail; got != "the session is active" {
		t.Errorf("the route server reports %q for r1, want %q", got, "the session is active")
	}

	first, last := nodes.commands[0], nodes.commands[len(nodes.commands)-1]
	if want := "r1: vtysh -c configure terminal -c router bgp 65001 -c neighbor 10.173.176.254 shutdown"; first != want {
		t.Errorf("the first command was %q, want %q", first, want)
	}
	if want := "r1: vtysh -c configure terminal -c router bgp 65001 -c no neighbor 10.173.176.254 shutdown"; last != want {
		t.Errorf("the last command was %q, want %q", last, want)
	}
}

func TestFailoverBringsTheSessionBackWhenTheBackupDoesNotTakeOver(t *testing.T) {
	test, err := PlanFailover(lab.IXP())
	if err != nil {
		t.Fatal(err)
	}
	// The answers of the recording say that nothing changed: r3 still goes
	// through r1 and the route server still has the session.
	nodes := &commandLog{Runner: replay{}}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	outcomes, ok, err := test.Run(ctx, nodes, 5*time.Millisecond, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("Run() reported that the backup took over")
	}
	if outcomes[0].Err == nil || outcomes[0].Err.Error() != "the session is still established" {
		t.Errorf("the first outcome is %+v, want the session to be reported as still established", outcomes[0])
	}
	if last := nodes.commands[len(nodes.commands)-1]; !strings.HasSuffix(last, "no neighbor 10.173.176.254 shutdown") {
		t.Errorf("the last command was %q, want the one that brings the session back", last)
	}
}
