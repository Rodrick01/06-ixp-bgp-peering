// Command verify checks a deployed lab against the model in internal/lab. It
// repeats the checks until all of them pass or the timeout ends, prints one
// line per check and exits with status 1 when a check still fails.
//
// With -state it only prints the tables and the logs of the lab.
//
// It runs "docker exec" on the lab nodes, so it needs the same access to
// Docker that "docker ps" needs.
package main

import (
	"context"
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
	record := flag.String("record", "",
		"directory to save every answer the checks get from the lab; the unit tests replay such a recording")
	flag.Parse()

	host := verify.Docker{Binary: *docker}

	if *state {
		verify.State(context.Background(), ixp, host, os.Stdout)
		return nil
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
