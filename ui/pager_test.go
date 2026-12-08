package ui

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	glamansi "charm.land/glamour/v2/ansi"
	"charm.land/glow/v3/utils"
	xansi "github.com/charmbracelet/x/ansi"
)

func TestGlamourRenderTextSizing(t *testing.T) {
	t.Setenv("GLOW_TEXT_SIZING", "on")

	common := &commonModel{
		cfg: Config{
			GlamourEnabled:  true,
			GlamourStyle:    "dark",
			GlamourMaxWidth: 80,
		},
		styles: newStyles(true),
		isDark: true,
		width:  80,
		height: 24,
	}
	m := newPagerModel(common)
	m.currentDocument = markdown{Note: "test.md"}
	m.setSize(80, 24)

	out, _, err := glamourRender(m, "# Hello\n\n## World\n", false, true)
	if err != nil {
		t.Fatal(err)
	}
	// The dark style's H1 has a background color, which renders broken when
	// scaled, so it is left at normal size.
	if strings.Contains(out, "\x1b]66;s=3;") {
		t.Errorf("expected H1 with background to not be scaled, got %q", out)
	}
	if !strings.Contains(out, "Hello") {
		t.Errorf("expected H1 text in pager output, got %q", out)
	}
	if !strings.Contains(out, "\x1b]66;s=2;World\x1b\\") {
		t.Errorf("expected H2 at 2x scale in pager output, got %q", out)
	}
	if strings.Contains(out, "\x1b]6666;") {
		t.Errorf("expected no leftover markers in pager output, got %q", out)
	}
}

func TestPagerHorizontalScrollStickyLineNumbersAndProtectedLines(t *testing.T) {
	t.Parallel()

	common := &commonModel{
		cfg: Config{
			GlamourEnabled:  true,
			GlamourStyle:    "notty",
			GlamourMaxWidth: 80,
			ShowLineNumbers: true,
			Mermaid:         true,
		},
		styles: newStyles(true),
		isDark: true,
		width:  80,
		height: 24,
	}
	p := newPagerModel(common)
	p.setSize(80, 24)

	// Empty document must not render line number "1".
	if strings.Contains(p.View(), "   1") {
		t.Fatalf("empty document should not render line number 1, got:\n%s", p.View())
	}

	// Single-line OSC 66 content must be preserved in setContent when text sizing is enabled.
	if utils.TextSizingEnabled() {
		p.setContent("\x1b]66;s=2;Scaled\x1b\\")
		if len(p.rawLines) != 1 || !p.protectedLines[0] {
			t.Fatalf("single-line OSC 66 lost in setContent: rawLines=%v protected=%v", p.rawLines, p.protectedLines)
		}
	}

	// 140-column line alongside protected Kitty placeholder line (when sentGraphics non-empty) and OSC 66 line.
	wide := strings.Repeat("0123456789", 14) // 140 cols, ends with "130..139" -> "6789"
	wideTagged := strings.Repeat("A", 135) + "END14"
	kittyLine := string(rune(0x10EEEE)) + string(rune(0x10EEEE))
	osc66Line := "\x1b]66;s=2;Heading\x1b\\"
	p.currentDocument = markdown{Note: "doc.md", Body: "raw"}
	p.sentGraphics = map[string]bool{"\x1b_Ga=T": true}
	p.setContent(osc66Line + "\n" + kittyLine + "\n" + wideTagged + "\n" + wide)

	// Verify sticky line numbers and protected lines at col 0.
	v0 := p.View()
	if !strings.Contains(v0, "   1") || !strings.Contains(v0, "   3") {
		t.Fatalf("expected sticky line numbers in View, got:\n%s", v0)
	}
	if !strings.Contains(v0, kittyLine) {
		t.Fatalf("expected protected kitty line verbatim at xOffset=0, got:\n%s", v0)
	}
	if utils.TextSizingEnabled() && !strings.Contains(v0, osc66Line) {
		t.Fatalf("expected protected OSC 66 line verbatim at xOffset=0, got:\n%s", v0)
	}
	if strings.Contains(v0, "END14") {
		t.Fatalf("right edge END14 should not be visible at xOffset=0 in 80-col viewport")
	}

	// Pan right until clamped at right edge; all 140 columns reachable with -l gutter!
	for i := 0; i < 30; i++ {
		p, _ = p.update(tea.KeyPressMsg{Code: tea.KeyRight})
	}
	vRight := p.View()
	if !strings.Contains(vRight, "END14") {
		t.Fatalf("expected right edge END14 reachable with -l gutter, xOffset=%d maxW=%d cw=%d view:\n%s",
			p.xOffset, p.maxNonProtectedWidth, p.contentWidth(), vRight)
	}
	// Protected lines stay anchored at col 0 while panning!
	if !strings.Contains(vRight, kittyLine) {
		t.Fatalf("protected kitty line corrupted when panned right, view:\n%s", vRight)
	}
	if utils.TextSizingEnabled() && !strings.Contains(vRight, osc66Line) {
		t.Fatalf("protected OSC 66 line corrupted when panned right, view:\n%s", vRight)
	}
	// Line numbers stay sticky in left gutter!
	if !strings.Contains(vRight, "   3") || !strings.Contains(vRight, "   4") {
		t.Fatalf("line numbers not sticky while panned right, view:\n%s", vRight)
	}

	// Pan back left with 'h' via root model: stays in document while xOffset > 0, unloads at 0.
	m := model{
		common: common,
		state:  stateShowDocument,
		pager:  p,
		stash:  newStashModel(common),
	}
	m.stash.setSize(80, 24)
	for m.pager.xOffset > 0 {
		prev := m.pager.xOffset
		next, _ := m.Update(tea.KeyPressMsg{Code: 'h', Text: "h"})
		m = next.(model)
		if m.state != stateShowDocument {
			t.Fatalf("left/h unloaded document prematurely while xOffset was %d", prev)
		}
	}
	// Now at xOffset == 0, 'h' unloads back to stash.
	next, _ := m.Update(tea.KeyPressMsg{Code: 'h', Text: "h"})
	m = next.(model)
	if m.state != stateShowStash {
		t.Fatalf("expected 'h' at xOffset=0 to return to stash, state=%v", m.state)
	}

	// Esc unloads immediately even when panned right and resets xOffset.
	p.xOffset = 20
	m2 := model{
		common: common,
		state:  stateShowDocument,
		pager:  p,
		stash:  newStashModel(common),
	}
	m2.stash.setSize(80, 24)
	next2, _ := m2.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m2 = next2.(model)
	if m2.state != stateShowStash || m2.pager.xOffset != 0 {
		t.Fatalf("expected esc to unload and reset xOffset, state=%v xOffset=%d", m2.state, m2.pager.xOffset)
	}
}

func TestPagerPolarityLifecycleRenderSeqAndCache(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "config.yaml")
	yamlBody := "---\nkey: value\n---\nother: 2\n"
	if err := os.WriteFile(yamlPath, []byte(yamlBody), 0o600); err != nil {
		t.Fatal(err)
	}

	// Direct open of YAML code file preserves leading frontmatter and raw Body.
	cfg := Config{
		GlamourEnabled:  true,
		GlamourStyle:    utils.AutoStyle,
		GlamourMaxWidth: 80,
		Mermaid:         true,
		Path:            yamlPath,
	}
	m := newModel(cfg, "").(model)
	if m.pager.currentDocument.Body != yamlBody {
		t.Fatalf("newModel stripped frontmatter from YAML code file: %q", m.pager.currentDocument.Body)
	}
	// Init must NOT mutate renderSeq on value receiver.
	_ = m.Init()
	if m.pager.renderSeq != 0 {
		t.Fatalf("Init mutated renderSeq on value receiver: %d", m.pager.renderSeq)
	}

	// Resize before render completes updates size and dispatches fresh renderSeq.
	nextM, cmd := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = nextM.(model)
	if cmd == nil || m.pager.renderSeq != 1 {
		t.Fatalf("expected WindowSizeMsg renderSeq=1, got %d cmd=%v", m.pager.renderSeq, cmd != nil)
	}

	// Stale renderSeq=0 is dropped.
	nextM, _ = m.Update(contentRenderedMsg{content: "STALE", width: 80, renderSeq: 0})
	m = nextM.(model)
	if m.pager.viewport.GetContent() == "STALE" {
		t.Fatal("stale renderSeq=0 was not dropped")
	}

	// BackgroundColorMsg flips isDark=false and triggers auto re-render.
	nextM, bgCmd := m.Update(tea.BackgroundColorMsg{Color: color.White})
	m = nextM.(model)
	if m.common.isDark || bgCmd == nil {
		t.Fatalf("expected BackgroundColorMsg(White) to set isDark=false and trigger re-render, isDark=%v cmd=%v", m.common.isDark, bgCmd != nil)
	}

	// Rendered YAML code retains "---" and "key: value".
	rendered, _, err := glamourRender(m.pager, m.pager.currentDocument.Body, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered, "key") || !strings.Contains(rendered, "---") {
		t.Fatalf("YAML frontmatter missing in code render:\n%s", rendered)
	}

	// WindowSizeMsg during stashStateLoadingDocument (including 0-byte file) triggers render.
	mLoad := newModel(Config{GlamourEnabled: true, GlamourStyle: "notty", GlamourMaxWidth: 80, Mermaid: true, Path: dir}, "").(model)
	mLoad.stash.viewState = stashStateLoadingDocument
	mLoad.pager.setDocument(markdown{Note: "empty.md", localPath: filepath.Join(dir, "empty.md"), Body: ""})
	nextLoad, loadCmd := mLoad.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	mLoad = nextLoad.(model)
	if loadCmd == nil || mLoad.pager.renderSeq == 0 {
		t.Fatal("expected WindowSizeMsg during stashStateLoadingDocument on 0-byte file to dispatch render")
	}

	// WindowSizeMsg strips frontmatter on markdown documents while keeping Body raw.
	mdBody := "---\ntitle: SecretFrontmatter\n---\nBody text\n"
	m.pager.setDocument(markdown{Note: "doc.md", Body: mdBody})
	var wsCmd tea.Cmd
	m.pager, wsCmd = m.pager.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if wsCmd == nil {
		t.Fatal("expected WindowSizeMsg render cmd")
	}
	wsMsg := wsCmd().(contentRenderedMsg)
	stripped := xansi.Strip(wsMsg.content)
	if strings.Contains(stripped, "SecretFrontmatter") || !strings.Contains(stripped, "Body text") {
		t.Fatalf("expected frontmatter stripped on md render, got:\n%q", wsMsg.content)
	}
	if m.pager.currentDocument.Body != mdBody {
		t.Fatal("pager mutated currentDocument.Body")
	}

	// unload() clears pendingContent, increments renderSeq, resets xOffset, and unwatches before clearing localPath.
	m.pager.pendingContent = "stale pending"
	m.pager.xOffset = 12
	prevSeq := m.pager.renderSeq
	m.pager.unload()
	if m.pager.pendingContent != "" || m.pager.xOffset != 0 || m.pager.renderSeq != prevSeq+1 {
		t.Fatalf("unload did not clear state: pending=%q xOffset=%d seq=%d (prev %d)",
			m.pager.pendingContent, m.pager.xOffset, m.pager.renderSeq, prevSeq)
	}
}

func TestPagerMermaidRenderCacheAndHelpView(t *testing.T) {
	t.Parallel()

	common := &commonModel{
		cfg: Config{
			GlamourEnabled:  true,
			GlamourStyle:    "notty",
			GlamourMaxWidth: 80,
			Mermaid:         true,
		},
		styles: newStyles(true),
		isDark: true,
		width:  80,
		height: 24,
	}
	p := newPagerModel(common)
	p.setSize(80, 24)
	md := fmt.Sprintf("```mermaid\nflowchart LR\n%s\n```\n", "A[Start] --> B[Finish]")
	p.currentDocument = markdown{Note: "diag.md", Body: md}

	out1, _, err := glamourRender(p, md, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out1, "Start") || !strings.Contains(out1, "Finish") {
		t.Fatalf("expected rendered mermaid diagram, got:\n%s", out1)
	}
	if p.currentDocument.Body != md {
		t.Fatal("Body mutated during glamourRender")
	}
	// Cache is populated and survives setDocument switch.
	p.setDocument(markdown{Note: "other.md", Body: "hi"})
	if p.mermaidCache == nil {
		t.Fatal("mermaidCache unexpectedly nil after document switch")
	}

	hv := p.helpView()
	if !strings.Contains(hv, "pan left/right") || !strings.Contains(hv, "quit") {
		t.Fatalf("helpView missing horizontal pan or quit line:\n%s", hv)
	}

	// OSC 66 scaled heading + wide Mermaid diagram co-existence end-to-end.
	wideMD := "## Scaled Section\n\n```mermaid\nflowchart LR\nA[AlphaNode000000000000000000000] --> B[BetaNode111111111111111111111] --> C[GammaEnd]\n```\n"
	pOSC := newPagerModel(&commonModel{
		cfg: Config{
			GlamourEnabled:  true,
			GlamourStyle:    "dark",
			GlamourMaxWidth: 80,
			ShowLineNumbers: true,
			Mermaid:         true,
		},
		styles: newStyles(true),
		isDark: true,
		width:  80,
		height: 24,
	})
	pOSC.setSize(80, 24)
	pOSC.currentDocument = markdown{Note: "osc.md", Body: wideMD}
	renderedOSC, _, err := glamourRender(pOSC, wideMD, false, true)
	if err != nil {
		t.Fatal(err)
	}
	pOSC.setContent(renderedOSC)
	for i := 0; i < 20; i++ {
		pOSC, _ = pOSC.update(tea.KeyPressMsg{Code: tea.KeyRight})
	}
	viewOSC := pOSC.View()
	if utils.TextSizingEnabled() && !strings.Contains(viewOSC, "\x1b]66;s=2;") {
		t.Fatalf("expected OSC 66 heading preserved at col 0 while diagram panned, view:\n%q", viewOSC)
	}
	if !strings.Contains(xansi.Strip(viewOSC), "GammaEnd") {
		t.Fatalf("expected wide diagram right edge reachable beneath OSC 66 heading, view:\n%s", xansi.Strip(viewOSC))
	}
}

func TestSecurityProtectedLineSpoofingAndTUIGraphicalMermaid(t *testing.T) {
	// Spoofed U+10EEEE and \x1b]66; lines must NOT be protected when sentGraphics is empty
	// and textSizingEnabledFn is false.
	t.Run("security_1_3_spoofed_lines_not_protected", func(t *testing.T) {
		origTextSizing := textSizingEnabledFn
		t.Cleanup(func() { textSizingEnabledFn = origTextSizing })
		textSizingEnabledFn = func() bool { return false }

		common := &commonModel{
			cfg:    Config{GlamourEnabled: true, GlamourStyle: "notty", GlamourMaxWidth: 80, Mermaid: true},
			styles: newStyles(true),
			isDark: true,
			width:  40,
			height: 20,
		}
		p := newPagerModel(common)
		p.setSize(40, 20)
		p.sentGraphics = nil // No Kitty graphics emitted.

		kittySpoof := string(rune(0x10EEEE)) + "SPOOF"
		oscSpoof := "\x1b]66;s=2;FakeHeading\x1b\\"
		p.setContent(kittySpoof + "\n" + oscSpoof)
		if p.protectedLines[0] || p.protectedLines[1] {
			t.Fatalf("expected spoofed lines NOT to be marked protected, got %+v", p.protectedLines)
		}
	})

	// TUI glamourRender renders Mermaid as crisp Unicode text (no Kitty PNG placeholders)
	// even when terminal Kitty graphics are enabled.
	t.Run("tui_glamour_render_unicode_even_when_kitty_active", func(t *testing.T) {
		md := "```mermaid\nflowchart TD\nA[Client] --> B[Server]\n```\n"
		kittyCommon := &commonModel{
			cfg: Config{
				GlamourEnabled:  true,
				GlamourStyle:    "dark",
				GlamourMaxWidth: 80,
				Images:          true,
				Mermaid:         true,
			},
			imageProtocol: glamansi.ImageProtocolKittyPlaceholders,
			styles:        newStyles(true),
			isDark:        true,
			width:         80,
			height:        24,
		}
		pKitty := newPagerModel(kittyCommon)
		pKitty.setSize(80, 24)
		pKitty.currentDocument = markdown{Note: "arch.md", Body: md}
		outKitty, graphics, err := glamourRender(pKitty, md, false, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(graphics) != 0 || strings.ContainsRune(outKitty, rune(0x10EEEE)) {
			t.Fatalf("expected Unicode Mermaid without Kitty graphics commands/placeholders, graphics=%d out=%q", len(graphics), outKitty)
		}
		if !strings.Contains(xansi.Strip(outKitty), "Client") || !strings.Contains(xansi.Strip(outKitty), "┌") {
			t.Fatalf("expected Unicode box-drawing diagram in TUI render, got:\n%s", xansi.Strip(outKitty))
		}
	})
}
