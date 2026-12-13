// Command verify checks a deployed lab against the model in internal/lab. It
// repeats the checks until all of them pass or the timeout ends, prints one
// line per check and exits with status 1 when a check still fails.
//
// With -failover it first shuts down the session between the route server and
// the router it prefers for an AS, checks that the second router of the AS
// takes over, and brings the session back. With -state it only prints the
// tables and the logs of the lab.
//
// It runs "docker exec" on the lab nodes, so it needs the same access to
// Docker that "docker ps" needs.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/Rodrick01/06-ixp-bgp-peering/internal/lab"
	"github.com/Rodrick01/06-ixp-bgp-peering/internal/verify"
)

func main() {
	if err := run(); err != nil {
		fmt.Printf("\n%v\n", err)
		os.Exit(1)
	}
}

func run() error {
	ixp := lab.IXP()

	timeout := flag.Duration("timeout", 3*time.Minute, "how long to wait for all checks to pass")
	interval := flag.Duration("interval", 3*time.Second, "pause between two rounds of checks")
	prometheusURL := flag.String("prometheus",
		fmt.Sprintf("http://127.0.0.1:%d", ixp.Monitoring.PrometheusPort), "base URL of Prometheus")
	grafanaURL := flag.String("grafana",
		fmt.Sprintf("http://127.0.0.1:%d", ixp.Monitoring.GrafanaPort), "base URL of Grafana")
	docker := flag.String("docker", "docker", "docker command")
	state := flag.Bool("state", false, "print the BGP tables, routes and logs of the lab instead of checking it")
	failover := flag.Bool("failover", false,
		"before the checks, shut down the route server session of the preferred router of an AS and check that its second router takes over")
	record := flag.String("record", "",
		"directory to save every answer the checks get from the lab; the unit tests replay such a recording")
	flag.Parse()

	host := verify.Docker{Binary: *docker}

	if *state {
		verify.State(context.Background(), ixp, host, os.Stdout)
		return nil
	}
	if *failover && *record != "" {
		return errors.New("-record saves the answers of a lab in its normal state, so it cannot be combined with -failover")
	}

	var nodes verify.Runner = host
	client := &http.Client{Timeout: 10 * time.Second}
	if *record != "" {
		if err := os.MkdirAll(*record, 0o755); err != nil {
			return err
		}
		nodes = verify.Recorder{Runner: host, Dir: *record}
		client.Transport = verify.RecordingTransport{Base: http.DefaultTransport, Dir: *record}
	}

	if *failover {
		test, err := verify.PlanFailover(ixp)
		if err != nil {
			return err
		}
		fmt.Printf("shutting down the session of %s with %s; %s must take over\n",
			test.Primary.Name, test.RouteServer.Name, test.Backup.Name)
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		outcomes, ok, err := test.Run(ctx, nodes, *interval, os.Stderr)
		cancel()
		verify.Report(os.Stdout, outcomes)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%s did not take over within %s; the session of %s is back",
				test.Backup.Name, *timeout, test.Primary.Name)
		}
		fmt.Printf("\n%s took over; the session of %s is back, checking the lab again\n\n",
			test.Backup.Name, test.Primary.Name)
	}

	checks := verify.Plan(ixp, verify.Options{
		PrometheusURL: *prometheusURL,
		GrafanaURL:    *grafanaURL,
		HTTP:          client,
	})

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	outcomes, ok := verify.Run(ctx, nodes, checks, *interval, os.Stderr)
	verify.Report(os.Stdout, outcomes)
	if !ok {
		return fmt.Errorf("not all checks passed within %s; run with -state to see the tables and the logs", *timeout)
	}
	fmt.Printf("\nall %d checks pass\n", len(checks))
	return nil
}
