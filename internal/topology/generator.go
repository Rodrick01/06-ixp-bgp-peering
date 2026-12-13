// Package topology renders a lab topology into a Containerlab file.
package topology

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"text/template"

	"github.com/Rodrick01/06-ixp-bgp-peering/internal/models"
)

// Generator renders a topology through a text template.
type Generator struct {
	logger       *slog.Logger
	templatePath string
	outputPath   string
}

// NewGenerator returns a generator that reads templatePath and writes outputPath.
func NewGenerator(logger *slog.Logger, templatePath, outputPath string) *Generator {
	return &Generator{
		logger:       logger,
		templatePath: templatePath,
		outputPath:   outputPath,
	}
}

// Render writes the Containerlab file for topo. It returns early when ctx is done.
func (g *Generator) Render(ctx context.Context, topo *models.Topology) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("render cancelled: %w", err)
	}

	tmpl, err := template.ParseFiles(g.templatePath)
	if err != nil {
		return fmt.Errorf("parsing the template %s: %w", g.templatePath, err)
	}

	out, err := os.Create(g.outputPath)
	if err != nil {
		return fmt.Errorf("creating %s: %w", g.outputPath, err)
	}

	if err := tmpl.Execute(out, topo); err != nil {
		out.Close()
		return fmt.Errorf("executing the template: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", g.outputPath, err)
	}

	g.logger.Info("topology written",
		slog.String("file", g.outputPath),
		slog.String("name", topo.Name),
		slog.Int("nodes", len(topo.Nodes)),
		slog.Int("links", len(topo.Links)),
	)
	return nil
}
