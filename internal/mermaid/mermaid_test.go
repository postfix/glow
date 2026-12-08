package mermaid

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/glamour/v2"
	"github.com/charmbracelet/log"
	xansi "github.com/charmbracelet/x/ansi"
)

func TestThemeStringAndFromPolarity(t *testing.T) {
	t.Parallel()

	if got := ThemeDark.String(); got != "dark" {
		t.Fatalf("ThemeDark.String() = %q, want %q", got, "dark")
	}
	if got := ThemeLight.String(); got != "light" {
		t.Fatalf("ThemeLight.String() = %q, want %q", got, "light")
	}
	if got := ThemeASCII.String(); got != "ascii" {
		t.Fatalf("ThemeASCII.String() = %q, want %q", got, "ascii")
	}
	if got := Theme(99).String(); got != "unknown" {
		t.Fatalf("Theme(99).String() = %q, want %q", got, "unknown")
	}

	cases := []struct {
		style string
		dark  bool
		want  Theme
	}{
		{"notty", true, ThemeASCII},
		{"notty", false, ThemeASCII},
		{"ascii", true, ThemeASCII},
		{"ascii", false, ThemeASCII},
		{"dark", true, ThemeDark},
		{"light", false, ThemeLight},
		{"dracula", true, ThemeDark},
		{"custom.json", false, ThemeLight},
	}
	for _, tc := range cases {
		if got := ThemeFromPolarity(tc.style, tc.dark); got != tc.want {
			t.Fatalf("ThemeFromPolarity(%q, %v) = %v, want %v", tc.style, tc.dark, got, tc.want)
		}
	}
}

func TestSanitizeOutputAndStyleDiagram(t *testing.T) {
	t.Parallel()

	raw := "\x1b[31m┌─┐\x1b[0m\r\n\x07│\tA│\x1b\n└─┘\x9b"
	got := sanitizeOutput(raw)
	want := "┌─┐\n│ A│\n└─┘"
	if got != want {
		t.Fatalf("sanitizeOutput = %q, want %q", got, want)
	}

	asciiIn := "+---+\n| Café 日本語 |\n+---+"
	if gotASCII := styleDiagram(asciiIn, ThemeASCII); gotASCII != asciiIn {
		t.Fatalf("ThemeASCII modified output: %q", gotASCII)
	}
	if strings.ContainsRune(styleDiagram(asciiIn, ThemeASCII), '\x1b') {
		t.Fatalf("ThemeASCII emitted escape sequence")
	}

	uni := "┌─┐\n│A│\n└─┘"
	darkOut := styleDiagram(uni, ThemeDark)
	lightOut := styleDiagram(uni, ThemeLight)
	if !strings.ContainsRune(darkOut, '\x1b') || !strings.ContainsRune(lightOut, '\x1b') {
		t.Fatalf("expected ANSI styling in dark/light outputs")
	}
	if darkOut == lightOut {
		t.Fatalf("expected distinct dark and light palettes")
	}
}

func TestCacheLRUAndLoggedDedup(t *testing.T) {
	t.Parallel()

	var nilCache *Cache
	k1 := cacheKey{sourceHash: sha256.Sum256([]byte("a")), useASCII: false}
	if _, ok := nilCache.get(k1); ok {
		t.Fatal("nil cache get should miss")
	}
	nilCache.put(cacheEntry{key: k1, unstyled: "x"})
	if !nilCache.markLogged(k1.sourceHash) {
		t.Fatal("nil cache markLogged should return true")
	}

	c := NewCache()
	c.maxEntries = 2
	c.maxBytes = 10

	// Oversized entry skipped.
	c.put(cacheEntry{key: k1, unstyled: strings.Repeat("x", 11)})
	if _, ok := c.get(k1); ok {
		t.Fatal("oversized entry should not be cached")
	}

	// Duplicate key update adjusts totalBytes and evicts oldest before self.
	k2 := cacheKey{sourceHash: sha256.Sum256([]byte("b")), useASCII: false}
	c.put(cacheEntry{key: k1, unstyled: "12345"})
	c.put(cacheEntry{key: k2, unstyled: "abcde"})
	if _, ok := c.get(k1); !ok {
		t.Fatal("k1 should still be present")
	}
	// Now k1 is MRU, k2 is LRU. Update k1 to 8 bytes -> evicts k2.
	c.put(cacheEntry{key: k1, unstyled: "12345678"})
	if _, ok := c.get(k2); ok {
		t.Fatal("k2 should have been evicted")
	}
	if got, ok := c.get(k1); !ok || got.unstyled != "12345678" || c.totalBytes != 8 {
		t.Fatalf("unexpected k1 state: ok=%v entry=%+v totalBytes=%d", ok, got, c.totalBytes)
	}

	// Eviction by maxEntries.
	k3 := cacheKey{sourceHash: sha256.Sum256([]byte("c")), useASCII: true}
	k4 := cacheKey{sourceHash: sha256.Sum256([]byte("d")), useASCII: true}
	c.put(cacheEntry{key: k3, unstyled: "x"})
	c.put(cacheEntry{key: k4, unstyled: "y"})
	if _, ok := c.get(k1); ok {
		t.Fatal("k1 should be evicted when maxEntries=2 exceeded")
	}

	// markLogged dedup and 256-entry overflow reset.
	if !c.markLogged(k1.sourceHash) {
		t.Fatal("first markLogged should return true")
	}
	if c.markLogged(k1.sourceHash) {
		t.Fatal("duplicate markLogged should return false")
	}
	for i := 0; i < 256; i++ {
		h := sha256.Sum256([]byte(fmt.Sprintf("item-%d", i)))
		c.markLogged(h)
	}
	if !c.markLogged(k1.sourceHash) {
		t.Fatal("after 256-entry reset, k1 hash should log again")
	}

	// Concurrent access under -race.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			key := cacheKey{sourceHash: sha256.Sum256([]byte(fmt.Sprintf("g-%d", id%3)))}
			c.put(cacheEntry{key: key, unstyled: "ok"})
			c.get(key)
			c.markLogged(key.sourceHash)
		}(i)
	}
	wg.Wait()
}

func TestExtractMermaidBlocks(t *testing.T) {
	t.Parallel()

	t.Run("basic_info_and_tilde_and_4backtick", func(t *testing.T) {
		t.Parallel()
		md := "Intro\n```go\nfmt.Println()\n```\n\n~~~Mermaid\tfoo\nflowchart TD\nA-->B\n~~~\n\n````mermaid\nflowchart LR\n```\nA-->B\n````\n"
		blocks := extractMermaidBlocks(md)
		if len(blocks) != 2 {
			t.Fatalf("got %d blocks, want 2: %+v", len(blocks), blocks)
		}
		if blocks[0].StartLine != 5 || blocks[0].EndLine != 8 || blocks[0].Source != "flowchart TD\nA-->B\n" {
			t.Fatalf("unexpected block 0: %+v", blocks[0])
		}
		if blocks[1].StartLine != 10 || blocks[1].EndLine != 14 || !strings.Contains(blocks[1].Source, "```\nA-->B") {
			t.Fatalf("unexpected block 1: %+v", blocks[1])
		}
	})

	t.Run("empty_fence", func(t *testing.T) {
		t.Parallel()
		blocks := extractMermaidBlocks("```mermaid\n```\n")
		if len(blocks) != 1 || blocks[0].StartLine != 0 || blocks[0].EndLine != 1 || blocks[0].Source != "" {
			t.Fatalf("unexpected empty block: %+v", blocks)
		}
	})

	t.Run("unclosed_eof_with_and_without_lf", func(t *testing.T) {
		t.Parallel()
		b1 := extractMermaidBlocks("```mermaid\nflowchart TD\nA-->B\n")
		if len(b1) != 1 || b1[0].EndLine != 2 {
			t.Fatalf("EOF with LF: got %+v", b1)
		}
		b2 := extractMermaidBlocks("```mermaid\nflowchart TD\nA-->B")
		if len(b2) != 1 || b2[0].EndLine != 2 {
			t.Fatalf("EOF without LF: got %+v", b2)
		}
	})

	t.Run("unclosed_blockquote_exiting", func(t *testing.T) {
		t.Parallel()
		md := "> ```mermaid\n> flowchart TD\n> A-->B\noutside\n"
		blocks := extractMermaidBlocks(md)
		if len(blocks) != 1 || blocks[0].StartLine != 0 || blocks[0].EndLine != 2 || blocks[0].BlockquoteDepth != 1 {
			t.Fatalf("got %+v", blocks)
		}
	})

	t.Run("blockquote_whitespace_variance", func(t *testing.T) {
		t.Parallel()
		md := " > ```mermaid\n>flowchart TD\n> A-->B\n >```\n"
		blocks := extractMermaidBlocks(md)
		if len(blocks) != 1 || blocks[0].StartLine != 0 || blocks[0].EndLine != 3 || blocks[0].BlockquoteDepth != 1 {
			t.Fatalf("got %+v", blocks)
		}
	})

	t.Run("list_first_line_and_tabs_and_ordered", func(t *testing.T) {
		t.Parallel()
		md := "- ```mermaid\n  flowchart TD\n  A-->B\n  ``` \n\n-\t```mermaid\n    flowchart LR\n    C-->D\n    ```\n\n10. ```mermaid\n    flowchart TD\n    E-->F\n    ```\n"
		blocks := extractMermaidBlocks(md)
		if len(blocks) != 3 {
			t.Fatalf("got %d blocks, want 3: %+v", len(blocks), blocks)
		}
		if blocks[0].OpenPrefix != "- " || blocks[0].ContinuationPrefix != "  " || blocks[0].EndLine != 3 {
			t.Fatalf("block 0 mismatch: %+v", blocks[0])
		}
		if blocks[1].ContinuationPrefix != "    " || blocks[1].EndLine != 8 {
			t.Fatalf("block 1 tab expansion mismatch: %+v", blocks[1])
		}
		if blocks[2].ContinuationPrefix != "    " || blocks[2].EndLine != 13 {
			t.Fatalf("block 2 ordered list mismatch: %+v", blocks[2])
		}
	})

	t.Run("unclosed_list_item_terminated_by_next_item_or_paragraph", func(t *testing.T) {
		t.Parallel()
		md := "- item\n  ```mermaid\n  flowchart TD\n  A-->B\n- next item\n\n- item2\n  ```mermaid\n  flowchart TD\n  C-->D\npara\n"
		blocks := extractMermaidBlocks(md)
		if len(blocks) != 2 {
			t.Fatalf("got %d blocks: %+v", len(blocks), blocks)
		}
		if blocks[0].EndLine != 3 || blocks[1].EndLine != 9 {
			t.Fatalf("unexpected end lines: %+v", blocks)
		}
	})

	t.Run("unsupported_mixed_container_and_indents", func(t *testing.T) {
		t.Parallel()
		mdClosed := "- > ```mermaid\n  > flowchart TD\n  > A-->B\n  > ```\n"
		if blocks := extractMermaidBlocks(mdClosed); len(blocks) != 0 {
			t.Fatalf("expected closed mixed container skipped, got %+v", blocks)
		}
		mdEOF := "- > ```mermaid\n  > flowchart TD\n  > A-->B"
		if blocks := extractMermaidBlocks(mdEOF); len(blocks) != 0 {
			t.Fatalf("expected EOF mixed container skipped, got %+v", blocks)
		}
		indented := "   ```mermaid\n   flowchart TD\n   A-->B\n   ```\n"
		if blocks := extractMermaidBlocks(indented); len(blocks) != 1 || blocks[0].EndLine != 3 {
			t.Fatalf("expected 3-space indent extracted, got %+v", blocks)
		}
		orphan := "> ```mermaid\n> flowchart TD\n> A-->B\n- > ```\n"
		if blocks := extractMermaidBlocks(orphan); len(blocks) != 0 {
			t.Fatalf("expected orphan closing fence skipped, got %+v", blocks)
		}
		unclosedEOFContainer := "> ```mermaid\n> flowchart TD\n> A-->B\n> not a fence\n"
		if blocks := extractMermaidBlocks(unclosedEOFContainer); len(blocks) != 1 || blocks[0].EndLine != 3 {
			t.Fatalf("expected unclosed blockquote EOF block at EndLine=3, got %+v", blocks)
		}
		if _, ok := resolveClosingLine([]string{"> ```mermaid", "> flowchart TD", "> A-->B", "> not a fence"}, 3, 1, false, 0, '`', 3); ok {
			t.Fatalf("expected non-closing same-container line at scanStart rejected")
		}
	})
}

func TestCheckQuotasAndDetectDiagramType(t *testing.T) {
	t.Parallel()

	if err := checkQuotas("flowchart TD\nA-->B\n"); err != nil {
		t.Fatalf("unexpected quota error: %v", err)
	}
	if err := checkQuotas(strings.Repeat("a", maxBytes+1)); !errors.Is(err, errQuotaExceeded) {
		t.Fatalf("expected byte quota error, got %v", err)
	}
	if err := checkQuotas(strings.Repeat("a\n", maxLines+1)); !errors.Is(err, errQuotaExceeded) {
		t.Fatalf("expected line count quota error, got %v", err)
	}
	if err := checkQuotas(strings.Repeat("a", maxLineBytes+1)); !errors.Is(err, errQuotaExceeded) {
		t.Fatalf("expected line length quota error, got %v", err)
	}

	// Valid headers and edge cases.
	for _, tc := range []struct {
		src      string
		wantType string
		wantHas  string
	}{
		{"flowchart TD\nA-->B", "flowchart", "flowchart TD\nA-->B"},
		{"Flowchart lr\nA-->B", "flowchart", "flowchart LR\nA-->B"},
		{"graph; A-->B", "graph", "graph\nA-->B"},
		{"flowchart TD %% comment\nA-->B", "flowchart", "flowchart TD\nA-->B"},
		{"---\ntitle: Demo\n---\n%%{init: {'theme':'dark'}}%%\nflowchart bt\nA-->B", "flowchart", "flowchart BT\nA-->B"},
		{"%%{\ninit: {}\n}%%\nGRAPH rl\nA-->B", "graph", "graph RL\nA-->B"},
		{"%%{init: {}}%% %% note\nflowchart TD\nA-->B", "flowchart", "flowchart TD\nA-->B"},
		{"%%{\ninit: {}\n}%% %% trailing note\nflowchart LR\nA-->B", "flowchart", "flowchart LR\nA-->B"},
		{"sequenceDiagram\nA->>B: hi", "sequenceDiagram", "sequenceDiagram\nA->>B: hi"},
		{"SequenceDiagram\nA->>B: hi", "sequenceDiagram", "sequenceDiagram\nA->>B: hi"},
	} {
		dt, cleaned, err := detectDiagramType(tc.src)
		if err != nil {
			t.Fatalf("src=%q unexpected err: %v", tc.src, err)
		}
		if dt != tc.wantType || cleaned != tc.wantHas {
			t.Fatalf("src=%q got (%q, %q), want (%q, %q)", tc.src, dt, cleaned, tc.wantType, tc.wantHas)
		}
	}

	// Rejections and closed diagramType mapping.
	for _, tc := range []struct {
		src      string
		wantType string
	}{
		{"flowchart XX\nA-->B", "flowchart"},
		{"flowchart TD extra\nA-->B", "flowchart"},
		{"gantt\nsection A", "unsupported"},
		{"erDiagram\nA ||--o{ B : has", "unsupported"},
		{"---\nunclosed frontmatter\nflowchart TD", "unsupported"},
		{"%%{unclosed directive\nflowchart TD", "unsupported"},
		{"", "unsupported"},
		{"sequenceDiagram extra\nA->>B: hi", "sequenceDiagram"},
	} {
		dt, _, err := detectDiagramType(tc.src)
		if !errors.Is(err, errUnsupportedDiagram) {
			t.Fatalf("src=%q expected errUnsupportedDiagram, got %v", tc.src, err)
		}
		if dt != tc.wantType {
			t.Fatalf("src=%q got diagramType=%q, want %q", tc.src, dt, tc.wantType)
		}
	}
}

func TestRenderGuardedConcurrencyAndFaultInjection(t *testing.T) {
	origFn := renderDiagramFn
	origTimeout := diagramTimeout
	origMaxOut := maxOutputBytes
	unblock := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-unblock:
		default:
			close(unblock)
		}
		// Drain semaphore so any blocked worker finishes its defer before restoring.
		upstreamSem <- struct{}{}
		<-upstreamSem
		renderDiagramFn = origFn
		diagramTimeout = origTimeout
		maxOutputBytes = origMaxOut
	})

	// 1. Coalesced double-checked cache lookup across concurrent cold-cache renders.
	c := NewCache()
	var calls atomic.Int32
	started := make(chan struct{})
	gate := make(chan struct{})
	renderDiagramFn = func(src string, useASCII bool) (string, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-gate
		}
		return "+-+\n|A|\n+-+", nil
	}
	key := cacheKey{sourceHash: sha256.Sum256([]byte("coalesce")), useASCII: true}
	var wg sync.WaitGroup
	results := make([]bool, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, hit, _, err := renderGuarded("graph\nA", true, time.Second, c, key)
		if err != nil {
			t.Errorf("caller 0 err: %v", err)
		}
		results[0] = hit
	}()
	<-started
	go func() {
		defer wg.Done()
		_, hit, _, err := renderGuarded("graph\nA", true, time.Second, c, key)
		if err != nil {
			t.Errorf("caller 1 err: %v", err)
		}
		results[1] = hit
	}()
	time.Sleep(15 * time.Millisecond)
	close(gate)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("expected 1 upstream call due to double-checked cache, got %d", calls.Load())
	}
	if results[0] || !results[1] {
		t.Fatalf("expected caller 0 miss and caller 1 cache hit, got %v", results)
	}

	// 2. timeout <= 0 fast-fail without touching semaphore.
	if _, _, kind, err := renderGuarded("graph\nA", false, 0, c, cacheKey{}); !errors.Is(err, errTimeout) || kind != "timeout" {
		t.Fatalf("expected immediate timeout, got (%q, %v)", kind, err)
	}

	// 3. Panic recovery returns immediately without waiting for timeout.
	renderDiagramFn = func(string, bool) (string, error) {
		panic("boom")
	}
	panicKey := cacheKey{sourceHash: sha256.Sum256([]byte("panic"))}
	if _, _, kind, err := renderGuarded("graph\nA", false, time.Second, c, panicKey); !errors.Is(err, errBackendPanic) || kind != "panic" {
		t.Fatalf("expected panic recovery, got (%q, %v)", kind, err)
	}
	// Deterministic panic is cached.
	if _, hit, kind, err := renderGuarded("graph\nA", false, time.Second, c, panicKey); !hit || !errors.Is(err, errBackendPanic) || kind != "panic" {
		t.Fatalf("expected cached panic, got hit=%v kind=%q err=%v", hit, kind, err)
	}

	// 4. Empty sanitized output fails deterministically as render_failed.
	renderDiagramFn = func(string, bool) (string, error) {
		return "\x1b[31m   \x1b[0m\t\n", nil
	}
	emptyKey := cacheKey{sourceHash: sha256.Sum256([]byte("empty"))}
	if _, _, kind, err := renderGuarded("graph\nA", false, time.Second, c, emptyKey); err == nil || kind != "render_failed" {
		t.Fatalf("expected render_failed on empty sanitized output, got (%q, %v)", kind, err)
	}

	// 5. Output quota breach.
	maxOutputBytes = 10
	renderDiagramFn = func(string, bool) (string, error) {
		return strings.Repeat("x", 11), nil
	}
	outKey := cacheKey{sourceHash: sha256.Sum256([]byte("outquota"))}
	if _, _, kind, err := renderGuarded("graph\nA", false, time.Second, c, outKey); !errors.Is(err, errQuotaExceeded) || kind != "quota" {
		t.Fatalf("expected quota error, got (%q, %v)", kind, err)
	}
	maxOutputBytes = origMaxOut

	// 6. Worker hang timeout: not negative-cached, fast-fails via monotonic lease,
	// truncated remainingDocBudget does not poison lease, and recovers once worker exits.
	diagramTimeout = 40 * time.Millisecond
	workerStarted := make(chan struct{})
	renderDiagramFn = func(string, bool) (string, error) {
		close(workerStarted)
		<-unblock
		return "+-+\n|Z|\n+-+", nil
	}
	hangKey := cacheKey{sourceHash: sha256.Sum256([]byte("hang"))}
	if _, _, kind, err := renderGuarded("graph\nA", true, 30*time.Millisecond, c, hangKey); !errors.Is(err, errTimeout) || kind != "timeout" {
		t.Fatalf("expected timeout on hang, got (%q, %v)", kind, err)
	}
	<-workerStarted
	// Wait past diagramTimeout so monotonic lease triggers non-blocking fast-fail.
	time.Sleep(50 * time.Millisecond)
	if _, _, kind, err := renderGuarded("graph\nA", true, time.Second, c, hangKey); !errors.Is(err, errTimeout) || kind != "timeout" {
		t.Fatalf("expected fast-fail from expired monotonic lease, got (%q, %v)", kind, err)
	}
	// Transient timeout must NOT be negative-cached.
	if _, ok := c.get(hangKey); ok {
		t.Fatal("transient timeout must not be negative-cached")
	}
	close(unblock)
	// Wait for worker defer cleanup and verify recovery on a fresh key.
	upstreamSem <- struct{}{}
	<-upstreamSem
	renderDiagramFn = func(string, bool) (string, error) {
		return "+-+\n|OK|\n+-+", nil
	}
	okKey := cacheKey{sourceHash: sha256.Sum256([]byte("after-hang"))}
	out, _, kind, err := renderGuarded("graph\nA", true, time.Second, c, okKey)
	if err != nil || kind != "" || !strings.Contains(out, "OK") {
		t.Fatalf("expected recovery after worker exit, got out=%q kind=%q err=%v", out, kind, err)
	}

	// 7. Truncated remainingDocBudget timeout on a normal slow render does NOT
	// trip the monotonic lease hang check (which checks full diagramTimeout).
	diagramTimeout = 150 * time.Millisecond
	gate7 := make(chan struct{})
	renderDiagramFn = func(string, bool) (string, error) {
		<-gate7
		return "+-+\n|G7|\n+-+", nil
	}
	k7 := cacheKey{sourceHash: sha256.Sum256([]byte("g7"))}
	go func() {
		time.Sleep(30 * time.Millisecond)
		close(gate7)
	}()
	// First caller has small truncated budget (5ms) -> times out.
	if _, _, kind, err := renderGuarded("graph\nA", true, 5*time.Millisecond, c, k7); !errors.Is(err, errTimeout) || kind != "timeout" {
		t.Fatalf("expected truncated timeout, got (%q, %v)", kind, err)
	}
	// Second caller with full budget waits on semaphore (not rejected by monotonic lease)
	// and hits double-checked cache once worker finishes.
	out7, hit7, kind7, err7 := renderGuarded("graph\nA", true, time.Second, c, k7)
	if err7 != nil || kind7 != "" || !hit7 || !strings.Contains(out7, "G7") {
		t.Fatalf("expected coalesced cache hit after truncated timeout, got out=%q hit=%v kind=%q err=%v", out7, hit7, kind7, err7)
	}
}

func TestContainsASCIIFold(t *testing.T) {
	t.Parallel()

	if containsASCIIFold("plain markdown without diagrams", "mermaid") {
		t.Fatal("unexpected match")
	}
	if !containsASCIIFold("```MeRmAiD\nflowchart TD\nA-->B\n```", "mermaid") {
		t.Fatal("expected case-insensitive match")
	}
}

func TestPipelineRenderThemesContainersAndFallback(t *testing.T) {
	t.Parallel()

	t.Run("glamour_roundtrip_themes_and_utf8_labels", func(t *testing.T) {
		t.Parallel()
		md := "Before\n```mermaid\nflowchart LR\nA[Café] --> B[日本語]\n```\n---"
		for _, tc := range []struct {
			name  string
			style string
			theme Theme
		}{
			{"dark", "dark", ThemeDark},
			{"light", "light", ThemeLight},
			{"notty", "notty", ThemeASCII},
		} {
			r, err := glamour.NewTermRenderer(glamour.WithStandardStyle(tc.style), glamour.WithWordWrap(80))
			if err != nil {
				t.Fatal(err)
			}
			out, err := Render(md, Options{Theme: tc.theme, WrapWidth: 80}, NewCache(), r.Render)
			if err != nil {
				t.Fatalf("%s Render err: %v", tc.name, err)
			}
			if !strings.Contains(out, "Café") || !strings.Contains(out, "日本語") {
				t.Fatalf("%s missing UTF-8 labels in:\n%s", tc.name, out)
			}
			if strings.Contains(out, "GM") {
				t.Fatalf("%s sentinel leaked into output:\n%s", tc.name, out)
			}
			if tc.theme == ThemeASCII {
				if strings.ContainsRune(out, '\x1b') {
					t.Fatalf("ThemeASCII emitted ANSI escapes:\n%q", out)
				}
				if strings.ContainsAny(out, "┌┐└┘─│►◄") {
					t.Fatalf("ThemeASCII emitted unicode box glyphs:\n%s", out)
				}
			}
		}
	})

	t.Run("blockquote_and_list_continuation_alignment", func(t *testing.T) {
		t.Parallel()
		md := "> ```mermaid\n> flowchart TD\n> A[Café] --> B[Tea]\n> ```\n\n- ```mermaid\n  flowchart LR\n  X --> Y\n  ```\n"
		r, err := glamour.NewTermRenderer(glamour.WithStandardStyle("notty"), glamour.WithWordWrap(80))
		if err != nil {
			t.Fatal(err)
		}
		out, err := Render(md, Options{Theme: ThemeASCII, WrapWidth: 80}, NewCache(), r.Render)
		if err != nil {
			t.Fatal(err)
		}
		if strings.ContainsRune(out, '\x1b') {
			t.Fatalf("blockquote ASCII emitted ANSI escape: %q", out)
		}
		// Verify blockquote rows keep blockquote bar and list rows keep marker on line 0 only.
		if strings.Count(out, "•") > 1 {
			t.Fatalf("expected list bullet on line 0 only, got:\n%s", out)
		}
	})

	t.Run("splice_missing_sentinel_and_trailing_text_fallback", func(t *testing.T) {
		t.Parallel()
		md := "```mermaid\nflowchart TD\nA-->B\n```\n"
		// Stub renderFn drops sentinel on call 1, returns fallback on call 2.
		var calls int
		out, err := Render(md, Options{Theme: ThemeDark, WrapWidth: 80}, NewCache(), func(in string) (string, error) {
			calls++
			if calls == 1 {
				return "dropped sentinel output", nil
			}
			return "ORIGINAL:" + in, nil
		})
		if err != nil || calls != 2 || !strings.HasPrefix(out, "ORIGINAL:") {
			t.Fatalf("expected missing sentinel fallback, calls=%d out=%q err=%v", calls, out, err)
		}

		// Printable trailing text on sentinel line triggers fallback.
		calls = 0
		out2, err := Render(md, Options{Theme: ThemeDark, WrapWidth: 80}, NewCache(), func(in string) (string, error) {
			calls++
			if calls == 1 {
				// Keep the line containing sentinel and append printable text.
				for _, l := range strings.Split(in, "\n") {
					if strings.HasPrefix(l, "GM") {
						return l + " trailing", nil
					}
				}
			}
			return "FALLBACK:" + in, nil
		})
		if err != nil || calls != 2 || !strings.HasPrefix(out2, "FALLBACK:") {
			t.Fatalf("expected trailing text fallback, calls=%d out=%q err=%v", calls, out2, err)
		}
	})

	t.Run("narrow_wrap_width_fails_soft", func(t *testing.T) {
		t.Parallel()
		md := "```mermaid\nflowchart TD\nA-->B\n```\n"
		out, err := Render(md, Options{Theme: ThemeASCII, WrapWidth: 10}, NewCache(), func(in string) (string, error) {
			return in, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "```mermaid") {
			t.Fatalf("expected narrow width to leave original fence intact, got:\n%s", out)
		}
	})

	t.Run("crlf_and_non_mermaid_fast_path", func(t *testing.T) {
		t.Parallel()
		plain := "# Heading\r\nNo diagrams here.\r\n"
		out, err := Render(plain, Options{Theme: ThemeDark, WrapWidth: 80}, nil, func(in string) (string, error) {
			return in, nil
		})
		if err != nil || out != plain {
			t.Fatalf("fast-path modified plain markdown: %q", out)
		}

		crlf := "```mermaid\r\nflowchart TD\r\nA-->B\r\n```\r\n"
		out2, err := Render(crlf, Options{Theme: ThemeASCII, WrapWidth: 80}, NewCache(), func(in string) (string, error) {
			return in, nil
		})
		if err != nil || !strings.Contains(out2, "+---+") {
			t.Fatalf("CRLF render failed: %q err=%v", out2, err)
		}
	})

	t.Run("renderfn_error_and_quota_and_osc_prefix", func(t *testing.T) {
		t.Parallel()
		wantErr := errors.New("glamour boom")
		if _, err := Render("```mermaid\nflowchart TD\nA-->B\n```\n", Options{Theme: ThemeDark, WrapWidth: 80}, NewCache(), func(string) (string, error) {
			return "", wantErr
		}); !errors.Is(err, wantErr) {
			t.Fatalf("expected wrapped renderFn error, got %v", err)
		}

		// Oversized block fails soft via checkQuotas and leaves raw fence intact.
		big := "```mermaid\nflowchart TD\n" + strings.Repeat("a", maxLineBytes+10) + "\n```\n"
		out, err := Render(big, Options{Theme: ThemeDark, WrapWidth: 80}, NewCache(), func(in string) (string, error) {
			return in, nil
		})
		if err != nil || !strings.Contains(out, "```mermaid") {
			t.Fatalf("expected oversized block to fail soft, got err=%v", err)
		}

		// OSC 8 hyperlink prefix on sentinel line preserves escape sequence and replaces text with spaces.
		cp := buildContinuationPrefix("\x1b]8;;https://example.com\x07•\x1b]8;;\x07 │ ")
		if !strings.Contains(cp, "\x1b]8;;https://example.com\x07") || !strings.Contains(cp, " │ ") || strings.Contains(cp, "•") {
			t.Fatalf("unexpected continuation prefix: %q", cp)
		}
	})
}

func TestPipelineDocBudgetsAndSanitizedLogging(t *testing.T) {
	var buf bytes.Buffer
	prevLogger := log.Default()
	testLogger := log.NewWithOptions(&buf, log.Options{Level: log.DebugLevel})
	log.SetDefault(testLogger)
	t.Cleanup(func() {
		log.SetDefault(prevLogger)
	})

	origDocTimeout := docTimeout
	t.Cleanup(func() {
		docTimeout = origDocTimeout
	})

	// 1. maxScannedBlocksPerDoc = 128 (with syntax-failing blocks after 32? Wait:
	// first 128 are un-evaluated? No, if > 128 blocks, evaluated hits 32 first unless narrow-width skips them!).
	var manyNarrow strings.Builder
	for i := 0; i < 135; i++ {
		fmt.Fprintf(&manyNarrow, "```mermaid\nflowchart TD\nA%d-->B%d\n```\n\n", i, i)
	}
	buf.Reset()
	_, err := Render(manyNarrow.String(), Options{Theme: ThemeASCII, WrapWidth: 8}, NewCache(), func(in string) (string, error) {
		return in, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "err_kind=quota") {
		t.Fatalf("expected single doc quota warning at maxScannedBlocksPerDoc, log:\n%s", buf.String())
	}

	// 2. maxDiagramsPerDoc = 32 with repeated identical cached blocks.
	var repeated strings.Builder
	for i := 0; i < 40; i++ {
		repeated.WriteString("```mermaid\nflowchart TD\nA-->B\n```\n\n")
	}
	buf.Reset()
	out, err := Render(repeated.String(), Options{Theme: ThemeASCII, WrapWidth: 80}, NewCache(), func(in string) (string, error) {
		return in, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "A-->B") == false {
		t.Fatalf("expected blocks beyond 32 to remain untouched raw fences")
	}
	if strings.Count(out, "A-->B") != 8 {
		t.Fatalf("expected 8 untouched blocks (40-32), got %d", strings.Count(out, "A-->B"))
	}

	// 3. Log sanitization: raw source must NEVER appear in logs, even on failure.
	secretToken := "SECRET_RAW_MERMAID_PAYLOAD_XYZ"
	badMD := fmt.Sprintf("```mermaid\ngantt\ntitle %s\n```\n", secretToken)
	buf.Reset()
	cache := NewCache()
	_, err = Render(badMD, Options{Theme: ThemeDark, WrapWidth: 80}, cache, func(in string) (string, error) {
		return in, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	logged := buf.String()
	if strings.Contains(logged, secretToken) {
		t.Fatalf("raw diagram source leaked into logs:\n%s", logged)
	}
	if !strings.Contains(logged, "diagram_type=unsupported") || !strings.Contains(logged, "stage=gate") || !strings.Contains(logged, "err_kind=unsupported") {
		t.Fatalf("expected closed log enums, got:\n%s", logged)
	}
	// Second render of same failed block deduplicates log entry.
	buf.Reset()
	_, _ = Render(badMD, Options{Theme: ThemeDark, WrapWidth: 80}, cache, func(in string) (string, error) {
		return in, nil
	})
	if buf.Len() != 0 {
		t.Fatalf("expected deduplicated log on repeat failure, got:\n%s", buf.String())
	}

	// 4. docTimeout exceeded emits stage=quota err_kind=timeout diagram_type=unknown.
	docTimeout = 0
	buf.Reset()
	_, err = Render("```mermaid\nflowchart TD\nA-->B\n```\n", Options{Theme: ThemeASCII, WrapWidth: 80}, NewCache(), func(in string) (string, error) {
		return in, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "stage=quota") || !strings.Contains(buf.String(), "err_kind=timeout") || !strings.Contains(buf.String(), "diagram_type=unknown") {
		t.Fatalf("expected docTimeout log fields, got:\n%s", buf.String())
	}
	_ = xansi.StringWidth("a")
}

func BenchmarkRenderFlowchart(b *testing.B) {
	var sb strings.Builder
	sb.WriteString("```mermaid\nflowchart TD\n")
	for i := 0; i < 15; i++ {
		fmt.Fprintf(&sb, "N%d --> N%d\n", i, i+1)
	}
	sb.WriteString("```\n")
	md := sb.String()
	opts := Options{Theme: ThemeDark, WrapWidth: 80}
	stub := func(in string) (string, error) { return in, nil }

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Render(md, opts, nil, stub); err != nil {
			b.Fatal(err)
		}
	}
}

func TestPhase2SequenceDiagramRender(t *testing.T) {
	md := strings.Join([]string{
		"```mermaid",
		"sequenceDiagram",
		"    autonumber",
		"    participant A as Alice",
		"    participant B as Bob",
		"    A->>B: Hello Bob",
		"    B-->>A: Hi Alice",
		"    A->>A: Self check",
		"    loop Every minute",
		"        A->>B: Ping",
		"    end",
		"    alt Online",
		"        B-->>A: Pong",
		"    else Offline",
		"        B-->>A: Timeout",
		"    end",
		"    opt Trace",
		"        A->>B: Span",
		"    end",
		"```",
		"",
	}, "\n")

	renderIdentity := func(in string) (string, error) { return in, nil }

	t.Run("ascii theme has zero ansi and 7-bit clean", func(t *testing.T) {
		out, err := Render(md, Options{Theme: ThemeASCII, WrapWidth: 100}, NewCache(), renderIdentity)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if strings.Contains(out, "\x1b") {
			t.Fatalf("expected zero ANSI escapes in ASCII theme, got:\n%s", out)
		}
		for i := 0; i < len(out); i++ {
			if out[i] > 127 {
				t.Fatalf("non-ASCII byte %d in ASCII sequence diagram output", out[i])
			}
		}
		for _, want := range []string{"Alice", "Bob", "Hello Bob", "Hi Alice", "Self check", "loop", "alt", "opt"} {
			if !strings.Contains(out, want) {
				t.Fatalf("expected %q in rendered sequence diagram, got:\n%s", want, out)
			}
		}
		if strings.Contains(out, "sequenceDiagram") {
			t.Fatalf("expected rendered diagram instead of raw fence, got:\n%s", out)
		}
	})

	t.Run("dark and light themes style sequence output", func(t *testing.T) {
		for _, theme := range []Theme{ThemeDark, ThemeLight} {
			out, err := Render(md, Options{Theme: theme, WrapWidth: 100}, NewCache(), renderIdentity)
			if err != nil {
				t.Fatalf("theme=%v unexpected err: %v", theme, err)
			}
			stripped := xansi.Strip(out)
			if !strings.Contains(stripped, "Alice") || !strings.Contains(stripped, "Hello Bob") {
				t.Fatalf("theme=%v missing labels in output:\n%s", theme, stripped)
			}
			if !strings.Contains(out, "\x1b[") {
				t.Fatalf("theme=%v expected ANSI styling on sequence diagram", theme)
			}
		}
	})

	t.Run("quota and parse fail-soft fallback", func(t *testing.T) {
		var big strings.Builder
		big.WriteString("```mermaid\nsequenceDiagram\n")
		for i := 0; i < maxLines+5; i++ {
			fmt.Fprintf(&big, "A->>B: msg %d\n", i)
		}
		big.WriteString("```\n")
		out, err := Render(big.String(), Options{Theme: ThemeDark, WrapWidth: 80}, NewCache(), renderIdentity)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "sequenceDiagram") {
			t.Fatalf("expected oversized sequence diagram fallback to raw fence, got:\n%s", out)
		}

		badSeq := "```mermaid\nsequenceDiagram\nA->>B\n```\n"
		var buf bytes.Buffer
		prevLogger := log.Default()
		testLogger := log.NewWithOptions(&buf, log.Options{Level: log.DebugLevel})
		log.SetDefault(testLogger)
		t.Cleanup(func() {
			log.SetDefault(prevLogger)
		})
		outBad, err := Render(badSeq, Options{Theme: ThemeDark, WrapWidth: 80}, NewCache(), renderIdentity)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(outBad, "sequenceDiagram") {
			t.Fatalf("expected malformed sequence diagram fallback, got:\n%s", outBad)
		}
		if !strings.Contains(buf.String(), "diagram_type=sequenceDiagram") {
			t.Fatalf("expected log diagram_type=sequenceDiagram, got %q", buf.String())
		}
	})
}

func TestCodeReviewRegressions(t *testing.T) {
	// 1. maxDiagramsPerDoc cap on syntax-failing blocks.
	t.Run("maxDiagramsPerDoc_syntax_failing_blocks", func(t *testing.T) {
		origFn := renderDiagramFn
		t.Cleanup(func() { renderDiagramFn = origFn })

		var calls atomic.Int32
		renderDiagramFn = func(src string, useASCII bool) (string, error) {
			calls.Add(1)
			return "", errors.New("syntax error")
		}

		var md strings.Builder
		for i := 0; i < 36; i++ {
			fmt.Fprintf(&md, "```mermaid\nflowchart TD\nA%d-->B%d\n```\n\n", i, i)
		}
		var buf bytes.Buffer
		prevLogger := log.Default()
		log.SetDefault(log.NewWithOptions(&buf, log.Options{Level: log.DebugLevel}))
		t.Cleanup(func() { log.SetDefault(prevLogger) })

		out, err := Render(md.String(), Options{Theme: ThemeDark, WrapWidth: 80}, NewCache(), func(in string) (string, error) {
			return in, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if calls.Load() != int32(maxDiagramsPerDoc) {
			t.Fatalf("expected %d evaluated syntax-failing blocks, got %d", maxDiagramsPerDoc, calls.Load())
		}
		if !strings.Contains(buf.String(), "mermaid document diagram limit reached") {
			t.Fatalf("expected diagram limit warning, got logs:\n%s", buf.String())
		}
		if strings.Count(out, "-->") != 36 {
			t.Fatalf("expected all 36 blocks preserved as raw fences, got %d", strings.Count(out, "-->"))
		}
	})

	// 2. Dark -> Light Render shares a single upstream invocation via Cache.
	t.Run("dark_to_light_cache_reuse", func(t *testing.T) {
		origFn := renderDiagramFn
		t.Cleanup(func() { renderDiagramFn = origFn })

		var calls atomic.Int32
		renderDiagramFn = func(src string, useASCII bool) (string, error) {
			calls.Add(1)
			return origFn(src, useASCII)
		}

		md := "```mermaid\nflowchart TD\nAlice[Alice] --> Bob[Bob]\n```\n"
		cache := NewCache()
		identity := func(in string) (string, error) { return in, nil }

		darkOut, err := Render(md, Options{Theme: ThemeDark, WrapWidth: 80}, cache, identity)
		if err != nil {
			t.Fatal(err)
		}
		lightOut, err := Render(md, Options{Theme: ThemeLight, WrapWidth: 80}, cache, identity)
		if err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 1 {
			t.Fatalf("expected 1 upstream layout invocation across dark->light flip, got %d", calls.Load())
		}
		if darkOut == lightOut {
			t.Fatalf("expected distinct dark vs light theme ANSI output")
		}
		if !strings.Contains(xansi.Strip(lightOut), "Alice") {
			t.Fatalf("expected rendered diagram labels in light output:\n%s", lightOut)
		}
	})

	// 3. Nonce generation exhaustion fails soft with zero sentinel tokens.
	t.Run("nonce_exhaustion_fails_soft", func(t *testing.T) {
		origRand := randReader
		t.Cleanup(func() { randReader = origRand })

		// Deterministic colliding bytes (always produces "010101") present in doc.
		randReader = collidingRandReader{}
		md := "marker GM010101 present\n\n```mermaid\nflowchart TD\nA-->B\n```\n"
		out, err := Render(md, Options{Theme: ThemeASCII, WrapWidth: 80}, NewCache(), func(in string) (string, error) {
			return in, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if out != md {
			t.Fatalf("expected fail-soft original markdown on nonce exhaustion, got:\n%s", out)
		}

		// Explicit read errors across all 32 attempts.
		randReader = errRandReader{}
		mdPlain := "```mermaid\nflowchart TD\nA-->B\n```\n"
		out2, err := Render(mdPlain, Options{Theme: ThemeASCII, WrapWidth: 80}, NewCache(), func(in string) (string, error) {
			return in, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if out2 != mdPlain {
			t.Fatalf("expected fail-soft original markdown on rand read error, got:\n%s", out2)
		}
	})

	// 4. Post-acquire expired-deadline releases upstreamSem with zero worker invocations.
	t.Run("post_acquire_expired_deadline_releases_sem", func(t *testing.T) {
		origFn := renderDiagramFn
		origNow := nowFn
		t.Cleanup(func() {
			renderDiagramFn = origFn
			nowFn = origNow
		})

		var workerCalls atomic.Int32
		renderDiagramFn = func(src string, useASCII bool) (string, error) {
			workerCalls.Add(1)
			return origFn(src, useASCII)
		}

		base := time.Unix(1_700_000_000, 0)
		var tick atomic.Int32
		nowFn = func() time.Time {
			if tick.Add(1) == 1 {
				return base // deadline = base + 100ms
			}
			// Past deadline when remaining := deadline.Sub(nowFn()) runs after acquiring upstreamSem.
			return base.Add(200 * time.Millisecond)
		}

		key := cacheKey{sourceHash: sha256.Sum256([]byte("deadline-test")), useASCII: false}
		_, _, errKind, err := renderGuarded("flowchart TD\nA-->B", false, 100*time.Millisecond, NewCache(), key)
		if !errors.Is(err, errTimeout) || errKind != errKindTimeout {
			t.Fatalf("expected errTimeout, got (%q, %v)", errKind, err)
		}
		if workerCalls.Load() != 0 {
			t.Fatalf("expected 0 worker invocations, got %d", workerCalls.Load())
		}
		select {
		case upstreamSem <- struct{}{}:
			<-upstreamSem
		default:
			t.Fatalf("expected upstreamSem to be released on post-acquire expired deadline")
		}
	})

	// 5. security-1-3: sanitizeOutput strips spoofed Kitty Unicode placeholder U+10EEEE.
	t.Run("security_1_3_strips_kitty_placeholder", func(t *testing.T) {
		raw := "Header \U0010EEEE\U0010EEEE Body \x1b[31mRed\x1b[0m"
		got := sanitizeOutput(raw)
		if strings.ContainsRune(got, '\U0010EEEE') || strings.ContainsRune(got, '\x1b') {
			t.Fatalf("expected U+10EEEE and ANSI stripped, got %q", got)
		}
		if got != "Header  Body Red" {
			t.Fatalf("got %q, want %q", got, "Header  Body Red")
		}
	})

	// 6. security-1-4: consumeBlockquotes handles 50,000 ">\t" prefixes in O(L) memory/time.
	t.Run("security_1_4_consumeBlockquotes_linear_time", func(t *testing.T) {
		huge := strings.Repeat(">\t", 50000) + "text"
		start := time.Now()
		depth, _, rest, _ := consumeBlockquotes(huge)
		elapsed := time.Since(start)
		if depth != 50000 || !strings.HasSuffix(rest, "text") {
			t.Fatalf("unexpected parse result depth=%d restTail=%q", depth, rest)
		}
		if elapsed > 200*time.Millisecond {
			t.Fatalf("consumeBlockquotes took too long (O(L^2)?): %v", elapsed)
		}
		allocs := testing.AllocsPerRun(5, func() {
			d, _, _, _ := consumeBlockquotes(huge)
			if d != 50000 {
				t.Fatal(d)
			}
		})
		if allocs > 64 {
			t.Fatalf("expected O(L) bounded allocations (<=64), got %.0f (O(L^2)?)", allocs)
		}
	})
}

type collidingRandReader struct{}

func (collidingRandReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0x01
	}
	return len(p), nil
}

type errRandReader struct{}

func (errRandReader) Read([]byte) (int, error) {
	return 0, io.ErrUnexpectedEOF
}
