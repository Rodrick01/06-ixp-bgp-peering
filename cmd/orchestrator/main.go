// Command orchestrator renders the files of the IXP lab from the model in
// internal/lab: the Containerlab topology and the configuration of every node.
package main

import (
	"flag"
	"log/slog"
	"os"

	"github.com/Rodrick01/06-ixp-bgp-peering/internal/lab"
	"github.com/Rodrick01/06-ixp-bgp-peering/internal/topology"
)

func main() {
	out := flag.String("out", ".", "directory to write the files into")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	paths, err := topology.Write(*out, lab.IXP())
	if err != nil {
		logger.Error("rendering the lab failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	for _, path := range paths {
		logger.Info("file written", slog.String("path", path))
	}
}
