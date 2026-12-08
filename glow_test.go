package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"charm.land/glamour/v2/ansi"
	"charm.land/glow/v3/ui"
	"github.com/caarlos0/env/v11"
	"github.com/spf13/viper"
)

func TestGlowFlags(t *testing.T) {
	tt := []struct {
		args  []string
		check func() bool
	}{
		{
			args: []string{"-p"},
			check: func() bool {
				return pager
			},
		},
		{
			args: []string{"-s", "light"},
			check: func() bool {
				return style == "light"
			},
		},
		{
			args: []string{"-w", "40"},
			check: func() bool {
				return width == 40
			},
		},
	}

	for _, v := range tt {
		err := rootCmd.ParseFlags(v.args)
		if err != nil {
			t.Fatal(err)
		}
		if !v.check() {
			t.Errorf("Parsing flag failed: %s", v.args)
		}
	}
}

// TestLoadRemoteImagesEnv checks the environment variable that enables
// loading remote images.
func TestLoadRemoteImagesEnv(t *testing.T) {
	t.Setenv("GLOW_LOAD_REMOTE_IMAGES", "false")
	cfg, err := env.ParseAs[ui.Config]()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LoadRemoteImages {
		t.Error("expected remote image loading to be disabled by default")
	}

	t.Setenv("GLOW_LOAD_REMOTE_IMAGES", "true")
	cfg, err = env.ParseAs[ui.Config]()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.LoadRemoteImages {
		t.Error("expected GLOW_LOAD_REMOTE_IMAGES to enable remote image loading")
	}
}

func saveMainGlobals(t *testing.T) {
	t.Helper()
	origStyle := style
	origWidth := width
	origPager := pager
	origTUI := tui
	origImages := images
	origMermaid := mermaidEnabled
	origLoadRemote := loadRemoteImages
	origRunTUI := runTUIFunc
	origViperMermaid := viper.GetBool("mermaid")
	origImageProto := imageProtocol
	t.Cleanup(func() {
		style = origStyle
		width = origWidth
		pager = origPager
		tui = origTUI
		images = origImages
		mermaidEnabled = origMermaid
		loadRemoteImages = origLoadRemote
		runTUIFunc = origRunTUI
		viper.Set("mermaid", origViperMermaid)
		detectOnce = sync.Once{}
		imageProtocol = origImageProto
	})
}

func TestMermaidFlagAndConfigDefaults(t *testing.T) {
	saveMainGlobals(t)

	if err := rootCmd.ParseFlags([]string{"--mermaid=false"}); err != nil {
		t.Fatal(err)
	}
	if err := validateOptions(rootCmd); err != nil {
		t.Fatal(err)
	}
	if mermaidEnabled {
		t.Fatal("expected --mermaid=false to disable mermaidEnabled")
	}

	if err := rootCmd.ParseFlags([]string{"--mermaid=true"}); err != nil {
		t.Fatal(err)
	}
	if err := validateOptions(rootCmd); err != nil {
		t.Fatal(err)
	}
	if !mermaidEnabled {
		t.Fatal("expected --mermaid=true to enable mermaidEnabled")
	}

	if !strings.Contains(defaultConfig, "mermaid: true") {
		t.Fatal("expected defaultConfig to include mermaid: true")
	}
}

func TestExecuteCLIMermaidModesAndFallback(t *testing.T) {
	saveMainGlobals(t)

	md := "# Title\n\n```mermaid\nflowchart TD\nA[Café] --> B[End]\n```\n"

	for _, tc := range []struct {
		name      string
		style     string
		mermaidOn bool
		imagesOn  bool
		width     uint
		wantASCII bool
		wantRaw   bool
	}{
		{"dark_enabled", "dark", true, false, 80, false, false},
		{"light_enabled", "light", true, true, 80, false, false},
		{"notty_ascii_zero_ansi", "notty", true, true, 80, true, false},
		{"mermaid_disabled_images_on", "notty", false, true, 80, true, true},
		{"narrow_width_fallback", "notty", true, false, 5, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			style = tc.style
			width = tc.width
			pager = false
			tui = false
			images = tc.imagesOn
			mermaidEnabled = tc.mermaidOn

			var out bytes.Buffer
			src := &source{
				reader: io.NopCloser(strings.NewReader(md)),
				URL:    "doc.md",
			}
			if err := executeCLI(src, &out); err != nil {
				t.Fatalf("executeCLI error: %v", err)
			}
			got := out.String()
			if tc.wantASCII && strings.ContainsRune(got, '\x1b') {
				t.Fatalf("expected zero ANSI escapes in %s, got %q", tc.name, got)
			}
			if tc.wantRaw {
				if strings.Contains(got, "+---") || strings.Contains(got, "┌─") || !strings.Contains(got, "--> B") {
					t.Fatalf("expected raw mermaid block fallback in %s, got:\n%s", tc.name, got)
				}
			} else {
				if !strings.Contains(got, "Café") || !strings.Contains(got, "End") {
					t.Fatalf("expected rendered diagram labels in %s, got:\n%s", tc.name, got)
				}
				if tc.wantASCII && !strings.Contains(got, "+---") {
					t.Fatalf("expected 7-bit ASCII box drawing in %s, got:\n%s", tc.name, got)
				}
			}
		})
	}

	// Unsupported diagram fails soft cleanly.
	t.Run("unsupported_diagram_fail_soft", func(t *testing.T) {
		style = "notty"
		width = 80
		pager = false
		tui = false
		mermaidEnabled = true

		var out bytes.Buffer
		src := &source{
			reader: io.NopCloser(strings.NewReader("```mermaid\ngantt\ntitle Plan\n```\n")),
			URL:    "doc.md",
		}
		if err := executeCLI(src, &out); err != nil {
			t.Fatalf("executeCLI error: %v", err)
		}
		if !strings.Contains(out.String(), "gantt") {
			t.Fatalf("expected unsupported diagram to fail soft to raw fence, got:\n%s", out.String())
		}
	})

	// Custom wide-margin stylesheet splits sentinel inside Glamour, triggering
	// splice !ok fallback to raw fenced code without leaking sentinel tokens.
	t.Run("sentinel_split_custom_margin_fallback", func(t *testing.T) {
		stylePath := filepath.Join(t.TempDir(), "wide_margin.json")
		if err := os.WriteFile(stylePath, []byte(`{"document":{"margin":6,"color":"#f0f0f0"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		style = stylePath
		width = 18
		pager = false
		tui = false
		mermaidEnabled = true

		var out bytes.Buffer
		src := &source{
			reader: io.NopCloser(strings.NewReader("```mermaid\nflowchart TD\nA-->B\n```\n")),
			URL:    "doc.md",
		}
		if err := executeCLI(src, &out); err != nil {
			t.Fatalf("executeCLI error: %v", err)
		}
		got := out.String()
		if strings.Contains(got, "GM") || strings.Contains(got, "┌─") || !strings.Contains(got, "-->") {
			t.Fatalf("expected sentinel-split fallback without sentinel/diagram leak, got:\n%s", got)
		}
	})

	t.Run("sequenceDiagram rendered when mermaid enabled and raw when disabled", func(t *testing.T) {
		seqDoc := "# Seq\n\n```mermaid\nsequenceDiagram\nAlice->>Bob: Ping\n```\n"

		style = "dark"
		width = 80
		pager = false
		tui = false
		mermaidEnabled = true
		var out strings.Builder
		src := &source{reader: io.NopCloser(strings.NewReader(seqDoc)), URL: "/tmp/seq.md"}
		if err := executeCLI(src, &out); err != nil {
			t.Fatalf("executeCLI error: %v", err)
		}
		if !strings.Contains(out.String(), "Alice") || !strings.Contains(out.String(), "Ping") || strings.Contains(out.String(), "sequenceDiagram") {
			t.Fatalf("expected rendered sequence diagram in CLI output, got:\n%s", out.String())
		}

		mermaidEnabled = false
		out.Reset()
		srcDisabled := &source{reader: io.NopCloser(strings.NewReader(seqDoc)), URL: "/tmp/seq.md"}
		if err := executeCLI(srcDisabled, &out); err != nil {
			t.Fatalf("executeCLI disabled error: %v", err)
		}
		if !strings.Contains(out.String(), "sequenceDiagram") {
			t.Fatalf("expected raw sequenceDiagram fence when mermaid disabled, got:\n%s", out.String())
		}
	})
}

func TestExecuteCLITUIShortCircuitAndCodeWrapping(t *testing.T) {
	saveMainGlobals(t)

	var gotPath, gotContent string
	var calls int
	runTUIFunc = func(path, content string) error {
		calls++
		gotPath = path
		gotContent = content
		return nil
	}

	tui = true
	pager = false

	// Local markdown: frontmatter preserved for TUI raw body, path kept.
	srcMD := &source{
		reader: io.NopCloser(strings.NewReader("---\ntitle: Hi\n---\n# Body\n")),
		URL:    "/tmp/readme.md",
	}
	if err := executeCLI(srcMD, io.Discard); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || gotPath != "/tmp/readme.md" || !strings.Contains(gotContent, "title: Hi") {
		t.Fatalf("local md tui short-circuit mismatch: calls=%d path=%q content=%q", calls, gotPath, gotContent)
	}

	// Remote code URL: path cleared and code block wrapped.
	srcRemoteCode := &source{
		reader: io.NopCloser(strings.NewReader("package main\n")),
		URL:    "https://example.com/main.go",
	}
	if err := executeCLI(srcRemoteCode, io.Discard); err != nil {
		t.Fatal(err)
	}
	if gotPath != "" || !strings.HasPrefix(gotContent, "```.go\n") {
		t.Fatalf("remote code URL tui short-circuit mismatch: path=%q content=%q", gotPath, gotContent)
	}

	// Local code file: NOT pre-wrapped (ui/pager.go wraps using Note extension).
	srcLocalCode := &source{
		reader: io.NopCloser(strings.NewReader("key: val\n")),
		URL:    "/tmp/cfg.yaml",
	}
	if err := executeCLI(srcLocalCode, io.Discard); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/tmp/cfg.yaml" || gotContent != "key: val\n" {
		t.Fatalf("local code tui short-circuit mismatch: path=%q content=%q", gotPath, gotContent)
	}
}

func TestExecuteCLIMermaidImagesOrthogonal(t *testing.T) {
	saveMainGlobals(t)

	doc := "# Diagram\n\n```mermaid\nflowchart TD\nA[Start] --> B[End]\n```\n"
	runWithProto := func(proto, styleName string, imagesOn bool) string {
		t.Setenv("GLOW_IMAGE_PROTOCOL", proto)
		detectOnce = sync.Once{}
		imageProtocol = ansi.ImageProtocolNone

		style = styleName
		width = 80
		pager = false
		tui = false
		images = imagesOn
		mermaidEnabled = true

		var out bytes.Buffer
		src := &source{reader: io.NopCloser(strings.NewReader(doc)), URL: "diag.md"}
		if err := executeCLI(src, &out); err != nil {
			t.Fatalf("proto=%s style=%s images=%v err: %v", proto, styleName, imagesOn, err)
		}
		return out.String()
	}

	// Styled Unicode box-drawing regardless of Sixel/Kitty/None image protocol.
	for _, proto := range []string{"sixel", "kitty", "none"} {
		out := runWithProto(proto, "dark", true)
		if strings.Contains(out, "\x1bPq") || strings.Contains(out, "\x1b_G") {
			t.Fatalf("proto=%s expected pure Unicode Mermaid without Sixel/Kitty image escapes, got %q", proto, out)
		}
		if !strings.Contains(out, "Start") || !strings.Contains(out, "┌") {
			t.Fatalf("proto=%s expected Unicode box-drawing diagram, got %q", proto, out)
		}
	}

	// Style "notty" emits 7-bit ASCII without ANSI escapes even when sixel env is set.
	nottyOut := runWithProto("sixel", "notty", true)
	if strings.ContainsRune(nottyOut, '\x1b') || !strings.Contains(nottyOut, "+---") {
		t.Fatalf("expected zero-ANSI ASCII diagram for notty style, got %q", nottyOut)
	}
}
