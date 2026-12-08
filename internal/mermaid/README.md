# internal/mermaid

## Overview

The `internal/mermaid` package extracts fenced ```` ```mermaid ```` / `~~~mermaid` blocks from Markdown via Goldmark, validates per-diagram and per-document resource quotas, renders supported pure-Go Unicode/ASCII box-drawing diagrams (`flowchart`, `graph`, and `sequenceDiagram`) using `./engine`, applies Glow theme styling or clean 7-bit ASCII mode, caches deterministic outcomes per session, and splices styled diagrams into Glamour output using collision-safe sentinel tokens.

## Interface

- `Theme` (`ThemeDark`, `ThemeLight`, `ThemeASCII`) with `(Theme).String() string` — selects the output palette/character mode (`"dark"`, `"light"`, `"ascii"`, or `"unknown"`) `[types.go:Theme]`, `[types.go:Theme.String]`.
- `Options` (`Theme Theme`, `WrapWidth int`) — configures diagram theme polarity and Glamour wrap width `[types.go:Options]`, `[pipeline.go:preprocess]`.
- `Cache` / `NewCache() *Cache` — bounded thread-safe LRU session cache (`64` entries, `4 MiB` total unstyled bytes) shared across TUI resizes and background polarity flips `[cache.go:Cache]`, `[cache.go:NewCache]`.
- `ThemeFromPolarity(style string, styleIsDark bool) Theme` — maps `"notty"` / `"ascii"` to `ThemeASCII` and otherwise selects `ThemeDark` or `ThemeLight` from `styleIsDark` `[theme.go:ThemeFromPolarity]`.
- `Render(md string, opts Options, cache *Cache, renderFn func(string) (string, error)) (string, error)` — extracts supported Mermaid fences, substitutes random sentinel paragraphs, calls `renderFn`, and splices rendered diagrams back into `renderFn`'s output; fails soft to `renderFn(md)` on splice mismatch and leaves individual failed/unsupported/oversized blocks as untouched fenced code `[pipeline.go:Render]`.

## Invariants

- **Offline & Zero Global Logger Mutation:** `renderWithUpstream` delegates strictly to `internal/mermaid/engine/render` (`render.Diagram` / `render.DiagramWithStatus`) with zero network I/O, zero `os.Exit`, zero `logrus`, and zero mutable cross-call engine globals `[adapter.go:renderWithUpstream]`, `[engine/render/diagram.go:DiagramWithStatus]`.
- **Supported Diagrams & Preamble Normalization:** `detectDiagramType` strips optional leading YAML frontmatter (`--- ... ---`), blank lines, `%%` comment lines, and `%%{...}%%` directives (including directives followed by inline `%%` comments), strips inline `%%` comments and `;` suffixes, and accepts only `flowchart`/`graph` (`TD`/`TB`/`BT`/`LR`/`RL`) and `sequenceDiagram` (exact single-token header), mapping unsupported diagrams to `"unsupported"` `[adapter.go:detectDiagramType]`.
- **Per-Diagram & Pre-Layout Quotas:** `checkQuotas` enforces `maxBytes = 65536`, `maxLines = 300`, and `maxLineBytes = 1024` before parsing; `engine/graph` enforces `maxGraphLogicalLines = 512`, `maxGraphLogicalLineBytes = 4096`, `maxGraphNodes = 512`, `maxGraphEdges = 2048`, `maxParallelEdgesPerPair = 16`, `maxParseDepth = 64`, `maxLabelCheckSteps = 20000`, `maxAStarSteps = 15000`, `maxTotalAStarSteps = 40000`, and `maxCanvasCells = 131072`; `engine/sequence` enforces `maxSequenceLogicalLines = 512` and `maxSequenceOutputBytes = 262144`; `renderWithLease` caps output at `maxOutputBytes = 262144` and enforces `diagramTimeout = 500ms`; `preprocess` skips evaluation when `opts.WrapWidth > 0` and available width (`opts.WrapWidth - 4 - xansi.StringWidth(block.ContinuationPrefix)`) is smaller than the sentinel length, and caps a document at `maxScannedBlocksPerDoc = 128`, `maxDiagramsPerDoc = 32`, and `docTimeout = 2s` `[adapter.go:checkQuotas]`, `[adapter.go:renderWithLease]`, `[pipeline.go:preprocess]`.
- **Bounded Concurrency & Worker-Owned Lease:** `renderWithLease` serializes engine calls behind a 1-slot channel semaphore (`upstreamSem`) with a worker-owned `upstreamInFlight` monotonic lease (cleared strictly by the worker's `defer`), double-checks `cache` under `upstreamSem` before spawning a worker, recovers panics into `errBackendPanic`, and never negative-caches transient `errTimeout` `[adapter.go:renderWithLease]`, `[cache.go:Cache]`.
- **Container-Safe Extraction & Atomic Splicing:** `extractMermaidBlocks` parses with Goldmark (`GFM` + `DefinitionList`), rejects interleaved `- >` container openings, strips blockquote markers in `O(L)` time/memory (`consumeBlockquotes`), enforces exact EOF-newline preservation (`splitLinesPreservingEOF`), inserts collision-checked `crypto/rand` nonces (`GM...`), fails soft if nonce generation exhausts, advances `splice` linearly with `searchFrom`, and re-prefixes rendered lines with blockquote/list `ContinuationPrefix` `[extract.go:extractMermaidBlocks]`, `[extract.go:consumeBlockquotes]`, `[pipeline.go:preprocess]`, `[pipeline.go:splice]`.
- **Sanitization & ANSI Slicing Safety:** `sanitizeOutput` strips ANSI escapes, `kitty.Placeholder` (`U+10EEEE`), and C0/C1 control runes before `styleDiagram` applies ANSI foreground colors (`ThemeDark`/`ThemeLight`) or passes `ThemeASCII` through untouched with zero ANSI escapes `[theme.go:sanitizeOutput]`, `[theme.go:styleDiagram]`.
- **Sanitized Logging:** Diagnostic logs emit only fixed enum fields (`stage`, `diagram_index`, `diagram_type`, `theme`, `cache_hit`, `duration_ms`, `err_kind`) deduplicated by block SHA-256 hash (`defaultLoggedHashesLimit = 256`); raw diagram source and upstream error messages are never logged `[pipeline.go:preprocess]`, `[pipeline.go:logRenderFailure]`, `[cache.go:Cache.markLogged]`.

## Side Effects

- Reads `crypto/rand` (`randReader`) to generate collision-free sentinel nonces (failing soft cleanly if generation exhausts or errors) and inspects `time.Now()` / `time.NewTimer` for per-diagram and per-document deadlines `[pipeline.go:generateNonce]`, `[adapter.go:renderGuarded]`, `[pipeline.go:preprocess]`.
- Spawns at most one background worker goroutine per non-timed-out miss behind `upstreamSem` `[adapter.go:renderGuarded]`.
- Emits structured `Debug`/`Warn` log entries via global `github.com/charmbracelet/log` `[pipeline.go:preprocess]`, `[pipeline.go:logRenderFailure]`, `[pipeline.go:splice]`.

## Verification

- Run: `go test -race -cover ./internal/mermaid/...`
- Benchmark: `go test -bench=BenchmarkRenderFlowchart ./internal/mermaid/...`
