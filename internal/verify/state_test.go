package verify

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Rodrick01/06-ixp-bgp-peering/internal/lab"
)

// fakeHost answers every command with a line that names it, except in the
// node that is down.
type fakeHost struct {
	down string
}

func (f fakeHost) Exec(_ context.Context, node string, args ...string) ([]byte, error) {
	if node == f.down {
		return nil, errors.New("container is not running")
	}
	return []byte("output of " + strings.Join(args, " ") + "\n"), nil
}

func (f fakeHost) Logs(_ context.Context, node string, _ int) ([]byte, error) {
	if node == f.down {
		return nil, errors.New("container is not running")
	}
	return []byte("log of " + node + "\n"), nil
}

func TestStateShowsEveryNodeAndGoesOnAfterAFailure(t *testing.T) {
	var out bytes.Buffer
	State(context.Background(), lab.IXP(), fakeHost{down: "r3"}, &out)
	report := out.String()

	for _, want := range []string{
		"===== rs: gobgp, AS 65686 =====",
		"--- rs: gobgp neighbor 10.173.176.3 adj-in\noutput of gobgp neighbor 10.173.176.3 adj-in\n",
		"--- rs: gobgp neighbor 10.173.176.3 local\n",
		"===== r1: frr, AS 65001 =====",
		"--- r1: vtysh -c show bgp ipv4 unicast summary\noutput of vtysh -c show bgp ipv4 unicast summary\n",
		"--- r1: vtysh -c show ip route\n",
		"--- g2: gobgp global rib\n",
		"--- g2: ip -4 route show\n",
		// r3 is down: its commands are reported and the report continues.
		"--- r3: vtysh -c show bgp ipv4 unicast summary\n\n(failed: container is not running)\n",
		"--- r4: traceroute -n -q 1 -w 2 -m 6 -s 10.1.4.1 10.3.3.1\n",
		"--- r3: container log, last 40 lines\n\n(failed: container is not running)\n",
		"--- ix-switch: container log, last 40 lines\nlog of ix-switch\n",
		"--- grafana: container log, last 40 lines\nlog of grafana\n",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("the state report does not contain %q", want)
		}
	}
}
