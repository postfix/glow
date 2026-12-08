// Package diagram defines shared configuration, interface, and preprocessing
// primitives for the internal Mermaid ASCII/Unicode rendering engine.
package diagram

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ErrQuotaExceeded reports that diagram layout exceeded an internal safety
// bound (canvas cell limit, A* pathfinding step budget, or output size cap).
var ErrQuotaExceeded = errors.New("diagram quota exceeded")

// Diagram is the interface for all supported diagram engines.
type Diagram interface {
	Parse(input string) error
	Render(config *Config) (string, error)
	Type() string
}

// Config holds configuration for diagram rendering.
type Config struct {
	UseASCII         bool
	ShowCoords       bool
	BoxBorderPadding int
	PaddingBetweenX  int
	PaddingBetweenY  int
	GraphDirection   string
	MaxWidth         int
	StyleType        string

	SequenceParticipantSpacing int
	SequenceMessageSpacing     int
	SequenceSelfMessageWidth   int
}

// DefaultConfig returns a Config with sensible defaults.
func DefaultConfig() *Config {
	return &Config{
		UseASCII:                   false,
		ShowCoords:                 false,
		BoxBorderPadding:           1,
		PaddingBetweenX:            5,
		PaddingBetweenY:            5,
		GraphDirection:             "LR",
		StyleType:                  "cli",
		SequenceParticipantSpacing: 5,
		SequenceMessageSpacing:     1,
		SequenceSelfMessageWidth:   4,
	}
}

const errMustBeNonNegative = "must be non-negative"

// Validate checks if the configuration values are valid.
func (c *Config) Validate() error {
	if c.BoxBorderPadding < 0 {
		return &ConfigError{Field: "BoxBorderPadding", Value: c.BoxBorderPadding, Message: errMustBeNonNegative}
	}
	if c.PaddingBetweenX < 0 {
		return &ConfigError{Field: "PaddingBetweenX", Value: c.PaddingBetweenX, Message: errMustBeNonNegative}
	}
	if c.PaddingBetweenY < 0 {
		return &ConfigError{Field: "PaddingBetweenY", Value: c.PaddingBetweenY, Message: errMustBeNonNegative}
	}
	if c.GraphDirection != "LR" && c.GraphDirection != "TD" {
		return &ConfigError{Field: "GraphDirection", Value: c.GraphDirection, Message: "must be \"LR\" or \"TD\""}
	}
	if c.MaxWidth < 0 {
		return &ConfigError{Field: "MaxWidth", Value: c.MaxWidth, Message: "must be positive or zero to disable"}
	}
	if c.StyleType != "cli" && c.StyleType != "html" {
		return &ConfigError{Field: "StyleType", Value: c.StyleType, Message: "must be \"cli\" or \"html\""}
	}
	if c.SequenceParticipantSpacing < 0 {
		return &ConfigError{Field: "SequenceParticipantSpacing", Value: c.SequenceParticipantSpacing, Message: errMustBeNonNegative}
	}
	if c.SequenceMessageSpacing < 0 {
		return &ConfigError{Field: "SequenceMessageSpacing", Value: c.SequenceMessageSpacing, Message: errMustBeNonNegative}
	}
	if c.SequenceSelfMessageWidth < 2 {
		return &ConfigError{Field: "SequenceSelfMessageWidth", Value: c.SequenceSelfMessageWidth, Message: "must be at least 2"}
	}
	return nil
}

// ConfigError represents an invalid configuration value.
type ConfigError struct {
	Field   string
	Value   any
	Message string
}

func (e *ConfigError) Error() string {
	return fmt.Sprintf("invalid config: %s = %v (%s)", e.Field, e.Value, e.Message)
}

var newlinePattern = regexp.MustCompile(`\n|\\n`)

// RemoveComments removes Mermaid comment lines and inline comments from input.
func RemoveComments(lines []string) []string {
	cleaned := make([]string, 0, len(lines))

	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "%%") {
			continue
		}
		if idx := strings.Index(line, "%%"); idx != -1 {
			line = strings.TrimSpace(line[:idx])
		}
		if len(strings.TrimSpace(line)) > 0 {
			cleaned = append(cleaned, line)
		}
	}

	return cleaned
}

// SplitLines splits input on both actual newlines and literal \n escapes.
func SplitLines(input string) []string {
	return newlinePattern.Split(input, -1)
}

// StripFrontmatter removes a leading YAML frontmatter block delimited by `---`
// lines, returning the remaining input and any extracted title.
func StripFrontmatter(input string) (rest, title string) {
	lines := strings.Split(input, "\n")

	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	if start >= len(lines) || !isDelimiter(lines[start]) {
		return input, ""
	}
	indent := lines[start][:strings.Index(lines[start], "-")]

	for i := start + 1; i < len(lines); i++ {
		if isDelimiter(lines[i]) && lines[i][:strings.Index(lines[i], "-")] == indent {
			return strings.Join(lines[i+1:], "\n"), title
		}
		trimmed := strings.TrimRight(lines[i], " \t\r")
		if v, ok := strings.CutPrefix(trimmed, indent+"title:"); ok && (v == "" || v[0] == ' ' || v[0] == '\t') {
			v = strings.TrimSpace(v)
			if !strings.HasPrefix(v, `"`) && !strings.HasPrefix(v, `'`) {
				if idx := strings.Index(v, " #"); idx != -1 {
					v = strings.TrimSpace(v[:idx])
				}
			}
			title = strings.Trim(v, `"'`)
		}
	}
	return input, ""
}

func isDelimiter(line string) bool {
	return strings.TrimSpace(line) == "---"
}
