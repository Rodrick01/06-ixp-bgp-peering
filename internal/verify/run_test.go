package verify

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// countingRunner counts the commands it is asked to run and answers each one
// with the same output.
type countingRunner struct {
	calls int
}

func (c *countingRunner) Exec(context.Context, string, ...string) ([]byte, error) {
	c.calls++
	return []byte("output"), nil
}

func TestRunRepeatsUntilARoundPasses(t *testing.T) {
	attempts := 0
	checks := []Check{
		{Name: "always holds", Run: func(context.Context, Runner) (string, error) { return "", nil }},
		{Name: "holds on the third attempt", Run: func(context.Context, Runner) (string, error) {
			attempts++
			if attempts < 3 {
				return "", errors.New("not yet")
			}
			return "seen", nil
		}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var progress bytes.Buffer
	outcomes, ok := Run(ctx, &countingRunner{}, checks, time.Millisecond, &progress)

	if !ok {
		t.Fatalf("Run() reported a failure: %+v", outcomes)
	}
	if attempts != 3 {
		t.Errorf("the check ran %d times, want 3", attempts)
	}
	if got, want := progress.String(), "round 1: 1 of 2 checks pass\nround 2: 1 of 2 checks pass\n"; got != want {
		t.Errorf("progress = %q, want %q", got, want)
	}
	if len(outcomes) != 2 || outcomes[1].Detail != "seen" || outcomes[1].Err != nil {
		t.Errorf("outcomes = %+v, want the passing last round", outcomes)
	}
}

func TestRunReportsTheLastCompleteRoundWhenTimeRunsOut(t *testing.T) {
	checks := []Check{
		{Name: "never holds", Run: func(ctx context.Context, _ Runner) (string, error) {
			// A check that is cut short by the deadline fails with the
			// context error, which must not replace the real reason.
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", errors.New("the session is Active")
		}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	outcomes, ok := Run(ctx, &countingRunner{}, checks, 5*time.Millisecond, &bytes.Buffer{})

	if ok {
		t.Fatal("Run() reported success for a check that never holds")
	}
	if len(outcomes) != 1 || outcomes[0].Err == nil || outcomes[0].Err.Error() != "the session is Active" {
		t.Errorf("outcomes = %+v, want the failure reason of the check", outcomes)
	}
}

func TestRunRunsEachCommandOncePerRound(t *testing.T) {
	read := func(ctx context.Context, nodes Runner) (string, error) {
		_, err := nodes.Exec(ctx, "r1", "vtysh", "-c", "show bgp ipv4 unicast summary json")
		return "", err
	}
	checks := []Check{{Name: "first", Run: read}, {Name: "second", Run: read}}
	runner := &countingRunner{}

	if _, ok := Run(context.Background(), runner, checks, time.Millisecond, &bytes.Buffer{}); !ok {
		t.Fatal("Run() reported a failure")
	}
	if runner.calls != 1 {
		t.Errorf("the command ran %d times in one round, want 1", runner.calls)
	}
}

func TestReport(t *testing.T) {
	var out bytes.Buffer
	Report(&out, []Outcome{
		{Name: "plain"},
		{Name: "with detail", Detail: "next hop 10.173.176.1"},
		{Name: "broken", Err: errors.New("the session is Active")},
	})
	want := strings.Join([]string{
		"PASS  plain",
		"PASS  with detail (next hop 10.173.176.1)",
		"FAIL  broken: the session is Active",
		"",
	}, "\n")
	if out.String() != want {
		t.Errorf("Report() wrote\n%s\nwant\n%s", out.String(), want)
	}
}
