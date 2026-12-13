package verify

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/Rodrick01/06-ixp-bgp-peering/internal/models"
)

// logLines is how many lines of each log the state report shows.
const logLines = 40

// Host is a Runner that can also read what a node wrote to its standard
// output and standard error.
type Host interface {
	Runner
	Logs(ctx context.Context, node string, lines int) ([]byte, error)
}

// State writes the BGP tables, the routing tables, the path between the
// loopbacks and the logs of the lab. It is what a person looks at when a check
// fails. A command that fails is reported in place and the report goes on.
func State(ctx context.Context, lab *models.Lab, host Host, w io.Writer) {
	show := func(node string, args ...string) {
		fmt.Fprintf(w, "\n--- %s: %s\n", node, strings.Join(args, " "))
		attempt, cancel := context.WithTimeout(ctx, attemptTimeout)
		defer cancel()
		out, err := host.Exec(attempt, node, args...)
		w.Write(bytes.TrimRight(out, "\n"))
		fmt.Fprintln(w)
		if err != nil {
			fmt.Fprintf(w, "(failed: %v)\n", err)
		}
	}

	for _, r := range lab.Routers {
		fmt.Fprintf(w, "\n===== %s: %s, AS %d =====\n", r.Name, r.Daemon, r.ASN)
		switch r.Daemon {
		case models.FRR:
			show(r.Name, "vtysh", "-c", "show bgp ipv4 unicast summary")
			show(r.Name, "vtysh", "-c", "show bgp ipv4 unicast")
			show(r.Name, "vtysh", "-c", "show ip route")
		case models.GoBGP:
			show(r.Name, "gobgp", "neighbor")
			if r.RouteServer {
				for _, client := range lab.Neighbors(r.Name) {
					show(r.Name, "gobgp", "neighbor", client.Address, "adj-in")
					show(r.Name, "gobgp", "neighbor", client.Address, "local")
				}
			} else {
				show(r.Name, "gobgp", "global", "rib")
			}
		}
		show(r.Name, "ip", "-4", "route", "show")
	}

	fmt.Fprintf(w, "\n===== paths between the loopbacks =====\n")
	for _, from := range lab.Routers {
		for _, to := range lab.Routers {
			if from.Loopback != "" && to.Loopback != "" && from.ASN != to.ASN {
				show(from.Name, "traceroute", "-n", "-q", "1", "-w", "2", "-m", "6", "-s", from.Loopback, to.Loopback)
			}
		}
	}

	fmt.Fprintf(w, "\n===== logs =====\n")
	for _, node := range lab.Nodes() {
		fmt.Fprintf(w, "\n--- %s: container log, last %d lines\n", node, logLines)
		attempt, cancel := context.WithTimeout(ctx, attemptTimeout)
		out, err := host.Logs(attempt, node, logLines)
		cancel()
		w.Write(bytes.TrimRight(out, "\n"))
		fmt.Fprintln(w)
		if err != nil {
			fmt.Fprintf(w, "(failed: %v)\n", err)
		}
	}
}
