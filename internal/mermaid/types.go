// Package mermaid extracts, renders, styles, caches, and splices pure-Go
// Mermaid diagrams into rendered Glamour Markdown output.
package mermaid

import "errors"

// Theme selects the palette and character mode used to render Mermaid diagrams.
type Theme int

// Supported Mermaid rendering themes.
const (
	ThemeDark Theme = iota
	ThemeLight
	ThemeASCII
)

// String returns the canonical log and display name of t.
func (t Theme) String() string {
	switch t {
	case ThemeDark:
		return "dark"
	case ThemeLight:
		return "light"
	case ThemeASCII:
		return "ascii"
	default:
		return "unknown"
	}
}

// Options configures Mermaid extraction and diagram rendering.
type Options struct {
	Theme     Theme
	WrapWidth int
}

var (
	errUnsupportedDiagram = errors.New("unsupported mermaid diagram")
	errQuotaExceeded      = errors.New("mermaid diagram quota exceeded")
	errTimeout            = errors.New("mermaid diagram render timed out")
	errBackendPanic       = errors.New("mermaid backend panicked")
)
