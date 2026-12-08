package utils

import (
	"os"
	"path/filepath"
	"testing"

	"charm.land/glamour/v2/styles"
)

func TestResolveStyle(t *testing.T) {
	t.Run("auto_and_builtins", func(t *testing.T) {
		if eff, dark := ResolveStyle(AutoStyle, true); eff != styles.DarkStyle || !dark {
			t.Fatalf("ResolveStyle(auto, true) = (%q, %v)", eff, dark)
		}
		if eff, dark := ResolveStyle(AutoStyle, false); eff != styles.LightStyle || dark {
			t.Fatalf("ResolveStyle(auto, false) = (%q, %v)", eff, dark)
		}

		for _, tc := range []struct {
			style string
			dark  bool
		}{
			{styles.LightStyle, false},
			{styles.DarkStyle, true},
			{styles.DraculaStyle, true},
			{styles.TokyoNightStyle, true},
			{styles.PinkStyle, true},
			{styles.NoTTYStyle, true},
			{styles.AsciiStyle, true},
		} {
			eff, dark := ResolveStyle(tc.style, !tc.dark)
			if eff != tc.style || dark != tc.dark {
				t.Fatalf("ResolveStyle(%q) = (%q, %v), want (%q, %v)", tc.style, eff, dark, tc.style, tc.dark)
			}
		}
	})

	t.Run("custom_json_and_expand_path", func(t *testing.T) {
		tmpHome := t.TempDir()
		t.Setenv("HOME", tmpHome)

		writeStyle := func(name, body string) string {
			p := filepath.Join(tmpHome, name)
			if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			return p
		}

		// ~/ expansion + light foreground text => dark theme.
		writeStyle("dark_fg.json", `{"document":{"color":"#f0f0f0"}}`)
		eff, dark := ResolveStyle("~/dark_fg.json", false)
		wantExpanded := filepath.Join(tmpHome, "dark_fg.json")
		if eff != wantExpanded || !dark {
			t.Fatalf("~/dark_fg.json got (%q, %v), want (%q, true)", eff, dark, wantExpanded)
		}

		// Dark foreground text (#111111) => light theme.
		pLight := writeStyle("light_fg.json", `{"document":{"color":"#111111"}}`)
		if _, dark := ResolveStyle(pLight, true); dark {
			t.Fatalf("dark foreground should resolve to light theme")
		}

		// ANSI 256 indices ("252" light gray fg -> dark theme; "234" dark fg -> light theme).
		p252 := writeStyle("ansi252.json", `{"document":{"color":"252"}}`)
		if _, dark := ResolveStyle(p252, false); !dark {
			t.Fatalf("ANSI 252 foreground should resolve to dark theme")
		}
		p234 := writeStyle("ansi234.json", `{"document":{"color":"234"}}`)
		if _, dark := ResolveStyle(p234, true); dark {
			t.Fatalf("ANSI 234 foreground should resolve to light theme")
		}

		// BackgroundColor fallback when Color is omitted.
		pBgLight := writeStyle("bg_light.json", `{"document":{"background_color":"#ffffff"}}`)
		if _, dark := ResolveStyle(pBgLight, true); dark {
			t.Fatalf("light background_color should resolve to light theme")
		}
		pBgDark := writeStyle("bg_dark.json", `{"document":{"background_color":"#000000"}}`)
		if _, dark := ResolveStyle(pBgDark, false); !dark {
			t.Fatalf("dark background_color should resolve to dark theme")
		}

		// Invalid lipgloss color (NoColor) and missing file default to true.
		pBadColor := writeStyle("nocolor.json", `{"document":{"color":"notacolor"}}`)
		if _, dark := ResolveStyle(pBadColor, false); !dark {
			t.Fatalf("invalid color should default to dark=true")
		}
		if _, dark := ResolveStyle(filepath.Join(tmpHome, "missing.json"), false); !dark {
			t.Fatalf("missing file should default to dark=true")
		}
	})
}

func TestStyleConfigForCodeModes(t *testing.T) {
	cfgASCII, err := styleConfigFor(styles.AsciiStyle, true)
	if err != nil {
		t.Fatalf("styleConfigFor(ascii, true) error: %v", err)
	}
	if cfgASCII.CodeBlock.Margin == nil || *cfgASCII.CodeBlock.Margin != 0 {
		t.Fatalf("expected zero codeblock margin for ascii, got %v", cfgASCII.CodeBlock.Margin)
	}

	cfgAuto, err := styleConfigFor(AutoStyle, true)
	if err != nil {
		t.Fatalf("styleConfigFor(auto, true) error: %v", err)
	}
	if cfgAuto.CodeBlock.Margin == nil || *cfgAuto.CodeBlock.Margin != 0 {
		t.Fatalf("expected zero codeblock margin for auto, got %v", cfgAuto.CodeBlock.Margin)
	}
}
