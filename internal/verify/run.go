package verify

import (
	"context"
	"fmt"
	"io"
	"time"
)

// attemptTimeout bounds one check, so that a hung command fails its check and
// does not stop the run.
const attemptTimeout = 20 * time.Second

// Outcome is the result of a check.
type Outcome struct {
	Name   string
	Detail string
	Err    error
}

// Run runs all checks in rounds until one round passes completely or ctx
// ends. BGP needs some seconds to converge after a deploy, so the first rounds
// are expected to fail. It returns the outcomes of the last complete round and
// whether all of them passed.
func Run(ctx context.Context, nodes Runner, checks []Check, interval time.Duration, progress io.Writer) ([]Outcome, bool) {
	var last []Outcome
	for round := 1; ; round++ {
		outcomes, passed := runRound(ctx, nodes, checks)
		if passed == len(checks) {
			return outcomes, true
		}
		if ctx.Err() != nil && last != nil {
			// The time ran out in the middle of this round, so its failures
			// say nothing about the lab. Report the round before it.
			return last, false
		}
		last = outcomes
		fmt.Fprintf(progress, "round %d: %d of %d checks pass\n", round, passed, len(checks))
		select {
		case <-ctx.Done():
			return last, false
		case <-time.After(interval):
		}
	}
}

// runRound runs every check once. Commands are cached for the round, so all
// checks of a round judge the same output.
func runRound(ctx context.Context, nodes Runner, checks []Check) ([]Outcome, int) {
	cached := newCache(nodes)
	outcomes := make([]Outcome, 0, len(checks))
	passed := 0
	for _, c := range checks {
		attempt, cancel := context.WithTimeout(ctx, attemptTimeout)
		detail, err := c.Run(attempt, cached)
		cancel()
		if err == nil {
			passed++
		}
		outcomes = append(outcomes, Outcome{Name: c.Name, Detail: detail, Err: err})
	}
	return outcomes, passed
}

// Report writes one line per outcome.
func Report(w io.Writer, outcomes []Outcome) {
	for _, o := range outcomes {
		switch {
		case o.Err != nil:
			fmt.Fprintf(w, "FAIL  %s: %v\n", o.Name, o.Err)
		case o.Detail != "":
			fmt.Fprintf(w, "PASS  %s (%s)\n", o.Name, o.Detail)
		default:
			fmt.Fprintf(w, "PASS  %s\n", o.Name)
		}
	}
}
