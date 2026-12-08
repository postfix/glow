package mermaid

import (
	"strings"

	"charm.land/lipgloss/v2"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

// ThemeFromPolarity maps a resolved Glamour style name and polarity to a Theme.
func ThemeFromPolarity(style string, styleIsDark bool) Theme {
	if style == "notty" || style == "ascii" {
		return ThemeASCII
	}
	if styleIsDark {
		return ThemeDark
	}
	return ThemeLight
}

// sanitizeOutput strips ANSI escape sequences and bare C0/C1 control runes,
// keeping newlines and normalizing tabs to spaces.
func sanitizeOutput(raw string) string {
	stripped := xansi.Strip(raw)
	var sb strings.Builder
	sb.Grow(len(stripped))
	for _, r := range stripped {
		switch {
		case r == '\n':
			sb.WriteRune('\n')
		case r == '\t':
			sb.WriteByte(' ')
		case r == kitty.Placeholder || r < 0x20 || (r >= 0x7f && r <= 0x9f):
			continue
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func isBorderRune(r rune) bool {
	return (r >= 0x2500 && r <= 0x257F) || (r >= 0x25B2 && r <= 0x25C4)
}

type runKind int

const (
	runSpace runKind = iota
	runBorder
	runLabel
)

func classifyRune(r rune) runKind {
	if r == ' ' {
		return runSpace
	}
	if isBorderRune(r) {
		return runBorder
	}
	return runLabel
}

func styleDiagram(unstyled string, theme Theme) string {
	var borderColor, labelColor string
	switch theme {
	case ThemeASCII:
		return unstyled
	case ThemeDark:
		borderColor = "244"
		labelColor = "252"
	case ThemeLight:
		borderColor = "242"
		labelColor = "235"
	default:
		return unstyled
	}

	borderStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(borderColor))
	labelStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(labelColor))

	lines := strings.Split(unstyled, "\n")
	var out strings.Builder
	out.Grow(len(unstyled))

	for li, line := range lines {
		if li > 0 {
			out.WriteByte('\n')
		}
		if line == "" {
			continue
		}
		var runBuf strings.Builder
		curKind := runSpace
		hasRun := false
		flush := func() {
			if !hasRun || runBuf.Len() == 0 {
				return
			}
			s := runBuf.String()
			switch curKind {
			case runSpace:
				out.WriteString(s)
			case runBorder:
				out.WriteString(borderStyle.Render(s))
			case runLabel:
				out.WriteString(labelStyle.Render(s))
			}
			runBuf.Reset()
		}

		for _, r := range line {
			k := classifyRune(r)
			if !hasRun {
				curKind = k
				hasRun = true
			} else if k != curKind {
				flush()
				curKind = k
			}
			runBuf.WriteRune(r)
		}
		flush()
	}

	return out.String()
}
