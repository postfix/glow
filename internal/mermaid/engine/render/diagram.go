// Package render dispatches Mermaid flowchart/graph and sequenceDiagram inputs
// to the internal Unicode/ASCII layout engines.
package render

import (
	"fmt"
	"strings"

	"charm.land/glow/v3/internal/mermaid/engine/diagram"
	"charm.land/glow/v3/internal/mermaid/engine/graph"
	"charm.land/glow/v3/internal/mermaid/engine/sequence"
	"github.com/mattn/go-runewidth"
)

// DiagramFactory selects the appropriate Diagram parser for input.
func DiagramFactory(input string) (diagram.Diagram, error) {
	input = strings.TrimSpace(input)

	if sequence.IsSequenceDiagram(input) {
		return &SequenceDiagram{}, nil
	}

	return &GraphDiagram{}, nil
}

// SequenceDiagram adapts the sequence package to diagram.Diagram.
type SequenceDiagram struct {
	parsed *sequence.Diagram
}

// Parse parses a sequenceDiagram input string.
func (sd *SequenceDiagram) Parse(input string) error {
	parsed, err := sequence.Parse(input)
	if err != nil {
		return fmt.Errorf("sequence parse: %w", err)
	}
	sd.parsed = parsed
	return nil
}

// Render renders the parsed sequence diagram using config.
func (sd *SequenceDiagram) Render(config *diagram.Config) (string, error) {
	if sd.parsed == nil {
		return "", fmt.Errorf("sequence diagram not parsed: call Parse() before Render()")
	}
	out, err := sequence.Render(sd.parsed, config)
	if err != nil {
		return "", fmt.Errorf("sequence render: %w", err)
	}
	return out, nil
}

// Type returns the canonical diagram family name.
func (sd *SequenceDiagram) Type() string {
	return "sequence"
}

// GraphDiagram adapts the graph package to diagram.Diagram.
type GraphDiagram struct {
	properties  *graph.Properties
	widthStatus WidthStatus
}

// Parse parses a flowchart or graph input string.
func (gd *GraphDiagram) Parse(input string) error {
	properties, err := graph.Parse(input, "cli")
	if err != nil {
		return fmt.Errorf("graph parse: %w", err)
	}
	gd.properties = properties
	return nil
}

// Render renders the parsed graph diagram using config.
func (gd *GraphDiagram) Render(config *diagram.Config) (string, error) {
	if gd.properties == nil {
		return "", fmt.Errorf("graph diagram not parsed: call Parse() before Render()")
	}

	if config == nil {
		config = diagram.DefaultConfig()
	}

	gd.widthStatus = WidthStatus{Requested: config.MaxWidth > 0, Limit: config.MaxWidth}
	gd.properties.Apply(config)
	output, err := graph.Draw(gd.properties)
	if err != nil {
		return "", fmt.Errorf("graph draw: %w", err)
	}
	gd.widthStatus.Width = displayWidth(output)
	gd.widthStatus.Met = !gd.widthStatus.Requested || gd.widthStatus.Width <= gd.widthStatus.Limit
	if gd.widthStatus.Requested && !gd.widthStatus.Met {
		compactConfig := *config
		compactConfig.PaddingBetweenX = 1
		compactConfig.PaddingBetweenY = 1
		gd.properties.Apply(&compactConfig)
		output, err = graph.Draw(gd.properties)
		if err != nil {
			return "", fmt.Errorf("graph draw compact: %w", err)
		}
		gd.widthStatus.Compacted = true
		gd.widthStatus.Width = displayWidth(output)
		gd.widthStatus.Met = gd.widthStatus.Width <= gd.widthStatus.Limit
	}

	return output, nil
}

// WidthStatus returns width-fitting metrics from the most recent Render call.
func (gd *GraphDiagram) WidthStatus() WidthStatus {
	return gd.widthStatus
}

// Type returns the canonical diagram family name.
func (gd *GraphDiagram) Type() string {
	return "graph"
}

// WidthStatus reports graph width fitting against Config.MaxWidth.
type WidthStatus struct {
	Requested bool
	Limit     int
	Width     int
	Compacted bool
	Met       bool
}

// Diagram parses and renders a Mermaid diagram into Unicode or ASCII text.
func Diagram(input string, config *diagram.Config) (string, error) {
	output, _, err := DiagramWithStatus(input, config)
	return output, err
}

// DiagramWithStatus renders input and returns width-fitting metadata.
func DiagramWithStatus(input string, config *diagram.Config) (string, WidthStatus, error) {
	if config == nil {
		config = diagram.DefaultConfig()
	}

	input, title := diagram.StripFrontmatter(input)

	diag, err := DiagramFactory(input)
	if err != nil {
		return "", WidthStatus{}, fmt.Errorf("failed to detect diagram type: %w", err)
	}

	if err := diag.Parse(input); err != nil {
		return "", WidthStatus{}, fmt.Errorf("failed to parse %s diagram: %w", diag.Type(), err)
	}

	output, err := diag.Render(config)
	if err != nil {
		return "", WidthStatus{}, fmt.Errorf("failed to render %s diagram: %w", diag.Type(), err)
	}

	if title != "" {
		output = title + "\n\n" + output
	}

	status := WidthStatus{}
	if provider, ok := diag.(interface{ WidthStatus() WidthStatus }); ok {
		status = provider.WidthStatus()
		status.Width = displayWidth(output)
		status.Met = status.Requested && status.Width <= status.Limit
	}
	return output, status, nil
}

func displayWidth(output string) int {
	width := 0
	for _, line := range strings.Split(output, "\n") {
		if lineWidth := runewidth.StringWidth(line); lineWidth > width {
			width = lineWidth
		}
	}
	return width
}
