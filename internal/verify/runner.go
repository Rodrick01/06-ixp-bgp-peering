// Package verify checks a deployed lab against its model: BGP sessions,
// routes, forwarding and metrics.
package verify

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Runner runs a command inside a lab node and returns its standard output.
type Runner interface {
	Exec(ctx context.Context, node string, args ...string) ([]byte, error)
}

// Docker runs commands with "docker exec". The containers are named after the
// nodes because the topology sets an empty name prefix.
type Docker struct {
	// Binary is the docker command, "docker" when empty.
	Binary string
}

// Exec implements Runner. On failure the error carries what the command wrote
// to standard error, and the output is still returned.
func (d Docker) Exec(ctx context.Context, node string, args ...string) ([]byte, error) {
	binary := d.Binary
	if binary == "" {
		binary = "docker"
	}
	cmd := exec.CommandContext(ctx, binary, append([]string{"exec", node}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// Some commands, gobgp among them, report their errors on standard
		// output.
		said := strings.TrimSpace(stderr.String())
		if said == "" {
			said = snippet(stdout.Bytes())
		}
		return stdout.Bytes(), fmt.Errorf("%q in %s: %w: %s", strings.Join(args, " "), node, err, said)
	}
	return stdout.Bytes(), nil
}

// Logs returns the last lines a node wrote to its standard output and
// standard error.
func (d Docker) Logs(ctx context.Context, node string, lines int) ([]byte, error) {
	binary := d.Binary
	if binary == "" {
		binary = "docker"
	}
	out, err := exec.CommandContext(ctx, binary, "logs", "--tail", fmt.Sprint(lines), node).CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("reading the log of %s: %w", node, err)
	}
	return out, nil
}

// cache remembers the result of each command for one round of checks, so that
// checks which read the same table run the command once.
type cache struct {
	runner  Runner
	results map[string]result
}

type result struct {
	out []byte
	err error
}

func newCache(runner Runner) *cache {
	return &cache{runner: runner, results: map[string]result{}}
}

func (c *cache) Exec(ctx context.Context, node string, args ...string) ([]byte, error) {
	key := node + "\x00" + strings.Join(args, "\x00")
	if r, ok := c.results[key]; ok {
		return r.out, r.err
	}
	out, err := c.runner.Exec(ctx, node, args...)
	c.results[key] = result{out, err}
	return out, err
}
