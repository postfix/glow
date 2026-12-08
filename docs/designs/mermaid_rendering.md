# Pure-Go Mermaid Rendering for Glow

*   **Author:** OKF Workspace
*   **Status:** Proposed
*   **Date:** 2026-12-07

--------------------------------------------------------------------------------

## Overview

Glow renders Markdown documents in the terminal across CLI mode (`glow file.md`, stdin, URLs, external `-p` pager) and an interactive Bubble Tea TUI (`glow` / `glow -t`). Today, fenced `mermaid` code blocks display only as raw source text, forcing readers to leave the terminal or mentally trace graph edges when reading READMEs, architecture docs, and RFCs.

This design adds offline, pure-Go Mermaid diagram rendering to Glow (`charm.land/glow/v3`) using a single Unicode/ASCII text renderer in v1. Rollout is phased: Phase 0 audits and pins the upstream dependency, Phase 1 delivers `flowchart`/`graph` (`TD`, `TB`, `BT`, `LR`, `RL`) along with CLI/TUI integration and TUI horizontal scrolling, and Phase 2 enables `sequenceDiagram` and final documentation updates. Diagram rendering is controlled by a dedicated `--mermaid` CLI flag, `mermaid` config key, and `GLOW_MERMAID` environment variable (default `true`), leaving `--images` reserved for Kitty and Sixel graphics. Diagrams adapt to Glow's active styles (`dark`, `light`, `auto`, custom JSON, `notty`/`ascii`), scroll horizontally in the TUI pager when wider than the viewport, and fail soft to the original syntax-highlighted fenced block whenever a diagram is unsupported, malformed, or exceeds resource limits.

## The Problem

Technical Markdown documents commonly use fenced `mermaid` blocks to explain control flow, service topology, and request sequences. Glow already renders tables, headings, links, syntax-highlighted code, and inline images, but leaves `mermaid` blocks as unrendered text:

1. **Broken reading flow:** Readers inspecting local docs, GitHub/GitLab READMEs, or design documents in Glow must switch to a browser, IDE preview, or external CLI tool (`mmdc`) to understand embedded diagrams.
2. **Incompatible official toolchain:** Mermaid's reference renderer requires Node.js and a headless browser DOM to lay out SVG, conflicting with Glow's distribution as a self-contained static Go binary with zero runtime dependencies.
3. **Privacy and offline constraints:** Calling a remote rendering service (such as `mermaid.ink`) transmits private document contents and the reader's IP address over the network, conflicting with Glow's default offline and privacy posture (`loadRemoteImages: false`).
4. **Uneven terminal graphics and SVG constraints:** Glow runs across plain terminals, SSH sessions, tmux, external pagers (`-p`), piped stdout (`notty`), Sixel-only terminals (CLI only; TUI supports only Kitty Unicode placeholders, `U+10EEEE` cells whose column 0 encodes the row diacritic), and Kitty terminals. In addition, `charm.land/glamour/v2`'s built-in SVG rasterizer (`oksvg`) lacks support for standard Mermaid SVG features (`<marker>` arrowheads, compound CSS `<style>` selectors, CSS variables (`var(--...)`), `<style>`-based text styling, `<foreignObject>`, `dy`/`dominant-baseline` text offsets), and `--image-max-rows` (default `20`) shrinks tall graphical flowcharts until labels become hard to read.
5. **TUI horizontal scroll blockers:** Wide text diagrams cannot currently be panned horizontally across their full width in Glow's TUI pager because `ui/ui.go` intercepts `left`/`h` to close the document back to the stash (Glow's TUI file browser) before the pager can pan left, and `ui/pager.go` hard-truncates lines whenever `--line-numbers` (`-l`) is enabled.

The proposed solution renders supported Mermaid diagrams directly to Unicode/ASCII box-drawing text inside a new pure-Go `internal/mermaid` package, splices them into rendered Markdown after `glamour.TermRenderer.Render` so word-wrapping and syntax highlighters do not corrupt diagram geometry, enables horizontal scrolling in the TUI pager without breaking Kitty images or scaled headings, and keeps `--images` decoupled for Kitty/Sixel graphics.

## Goals

*   **Pure-Go, offline execution:** Render Mermaid diagrams with `CGO_ENABLED=0`, zero external subprocesses, and zero network calls.
*   **Phased v1 diagram coverage:** Render `flowchart`/`graph` (`TD`, `TB`, `BT`, `LR`, `RL`) in Phase 1 and `sequenceDiagram` in Phase 2, via a narrowed, MIT-attributed internal pure-Go engine (`internal/mermaid/engine/`, derived from `github.com/AlexanderGrooff/mermaid-ascii` tag `1.6.2` commit `e7a2d2f81cdb`) with zero new external `go.mod` dependencies.
*   **Cross-mode terminal support:** Produce consistent diagram layout and topology across CLI direct stdout, external pagers (`-p`), piped output (`notty`), and the TUI regardless of Kitty or Sixel graphics support, with character set and ANSI styling governed by the active theme and TTY mode.
*   **Theme and style adaptation:** Render styled Unicode box-drawing diagrams for `dark`, `light`, `auto` (detecting terminal background polarity in both CLI and TUI), other built-in styles (`dracula`, `tokyo-night`, `pink`), and custom JSON stylesheets, and render monochrome 7-bit ASCII box-drawing and connector glyphs with zero ANSI escape sequences (preserving UTF-8 diagram labels) for `notty` and `ascii` styles.
*   **Orthogonal configuration:** Provide a dedicated `--mermaid` CLI flag, `mermaid` key in `glow.yml`, and `GLOW_MERMAID` environment variable (default `true`), leaving `--images` strictly for Kitty/Sixel graphics.
*   **TUI horizontal scrolling:** Allow users to pan wide diagrams left and right (`left`/`h`, `right`/`l`) in the TUI pager while having `left`/`h` return to the stash at column 0 (`esc` and `delete`, Glow's existing back-navigation keys, always return to the stash immediately). Keep line numbers sticky when `-l` is enabled, reset horizontal pan on document switch or unload, and keep Kitty Unicode placeholders and OSC 66 scaled headings (Kitty terminal escape sequences scaling H1–H3 text) anchored at column 0 so horizontal panning works even when headings or images share the viewport.
*   **Fail-soft safety and bounded resource use:** Enforce per-diagram, per-document, output-size, timeout, and panic (`recover()`) guards; on any parse error, unsupported diagram type, or limit breach, fall back to the original syntax-highlighted fenced `mermaid` block while recording structured diagnostic metadata (without raw diagram source) to `glow.log` (Glow's user-cache debug log file configured in `log.go`).
*   **Responsive TUI and immutable document body:** Cache unstyled diagram layouts across a TUI session in a bounded, thread-safe map with negative caching of deterministic failures (excluding transient timeouts) and failure-log deduplication. Skip wasted CLI rendering when `-t` / `--tui` is passed, and keep the TUI pager's stored raw document text unmodified so clipboard copy (`c`) always copies raw Markdown.

## Non-Goals

*   **Pixel or SVG diagram rendering in v1:** Neither `oksvg` SVG nor direct PNG diagram rasterization is in scope for v1 (direct pure-Go PNG may be added in v2 under an image-oriented contract if user demand justifies it).
*   **Modifying or forking `charm.land/glamour/v2`:** v1 integrates via Goldmark AST extraction and post-Glamour sentinel splicing inside Glow without requiring an upstream `glamour/v2` release.
*   **External or networked renderers:** No shelling out to `mmdc`, Node.js, Chromium, or Graphviz, and no calls to external services such as `mermaid.ink`.
*   **Other Mermaid diagram types in v1:** `gantt`, `erDiagram`, `classDiagram`, `stateDiagram`, `mindmap`, `gitGraph`, `pie`, `quadrantChart`, and other Mermaid diagram families are out of scope for v1 and will fail soft to raw fenced code blocks.
*   **Standalone `.mmd` / `.mermaid` files:** Files without Markdown extensions remain classified as code files by `utils.IsMarkdownFile` and are not rendered as diagrams in v1.
*   **TUI Sixel support:** TUI graphics handling remains Kitty Unicode placeholders only.
*   **Dynamic diagram reflow to CLI width:** Diagrams are laid out at their natural character width; CLI direct stdout does not reflow or horizontally scroll diagrams wider than the terminal.

## Open Questions

*   **Resolved (Phase 0 audit & architectural decision):**
    *   **Upstream baseline audited:** `github.com/AlexanderGrooff/mermaid-ascii` tag `1.6.2` (`v0.0.0-20261117200642-e7a2d2f81cdb`).
    *   **Gate 1 (License):** **PASS** — MIT License (`Copyright (c) 2023 Alexander Grooff`).
    *   **Gate 2 (API & Cancellation):** **PASS** — Non-`cmd` packages (`pkg/render`, `pkg/diagram`) expose `render.Diagram` / `diagram.DefaultConfig()`; no `context.Context` cancellation is supported, confirming the 1-slot semaphore + worker-owned monotonic lease guard is required.
    *   **Gate 3 (Diagram & Directive Handling):** **PASS with adapter normalization** — Supports `flowchart`/`graph` (`TD`/`TB`/`BT`/`LR`/`RL`) and `sequenceDiagram`, but upstream `graph.Parse` is case-sensitive on keywords/directions, only trims trailing `;` (`graph; A-->B` fails), and only strips single-line `%%` comments (multi-line `%%{...}%%` fails). `detectDiagramType` strips skipped preamble/frontmatter, splits `;` onto a newline when non-empty, and canonicalizes header keyword/direction case in `cleanedSrc`.
    *   **Gate 4 (Safety, Logger, Globals & `<= 32 MiB` Peak Heap):** **Resolved via narrowed internal copy (`internal/mermaid/engine/`)** — Upstream `pkg/` has zero `os.Exit`, `logrus.Fatal`, `init()`, or cross-call mutable globals, and `CGO_ENABLED=0` binary-size delta was `+0.18 MiB` (`<= 3 MiB`). However, upstream `pkg/` unconditionally pulled in `sirupsen/logrus`, `elliotchance/orderedmap/v2`, and `gookit/color` (plus `cmd/`/`gin` in `go.mod`), wrote `fmt.Printf` on path errors in `mapping_edge.go`, and allocated `O(E * W * H)` `[][]string` grids reaching `8,430 MiB` (`flowchart_64KiB_chain`) and `1,539 MiB` (`star_300_lines_TD`) under `64 KiB` / `300`-line quotas. To eliminate third-party supply-chain risk and enforce hard memory/step bounds, Glow reverts `mermaid-ascii` from `go.mod`/`go.sum` and vendors a narrowed, MIT-attributed internal copy of `pkg/{diagram,graph,sequence,render}` under `internal/mermaid/engine/` with zero new external `go.mod` dependencies (stdlib + `github.com/mattn/go-runewidth` already in `go.mod`), zero `logrus`/`gookit/color`/`orderedmap/v2`/`fmt.Printf`, shared 5-layer graph drawing (`O(W * H)`), `maxCanvasCells = 131072`, `maxAStarSteps = 15000` / `maxTotalAStarSteps = 80000`, and `maxSequenceWidth = 16384` / `maxSequenceOutputBytes = 262144` returning `diagram.ErrQuotaExceeded`. Adversarial worst-case fixtures (`flowchart_64KiB_chain`, `star_300_lines_TD`, `flowchart_300_lines_chain`, `bintree_31n_TD_30B`, `chain_15_LR_1000B`, `sequence_300_lines`) all measure `<= 17.42 MiB` (`<= 32 MiB`) while preserving full `64 KiB` / `300`-line / `1 KiB`-line quotas.
    *   **Gate 5 (Static Binary Delta):** **PASS** — `+191,343` bytes (`+0.18 MiB`, well within `<= 3 MiB`).

## Critical User Journeys (CUJs)

### CUJ 1: Reading a README with Flowcharts in the CLI (Interactive TTY)

*   **Given:** A user runs `glow README.md` in an interactive terminal (with or without Kitty/Sixel support), `mermaid` is enabled (default `true`), and `README.md` contains a valid ` ```mermaid ` `flowchart TD` block narrower than the terminal width alongside normal prose.
*   **When:** Glow parses and renders `README.md` to stdout.
*   **Then:** Surrounding Markdown prose wraps to the active `--width`, the `mermaid` block renders in place as a Unicode box-drawing diagram styled for the resolved terminal theme (`dark` or `light` under `--style=auto`), and Glamour's word-wrapper does not break box-drawing lines.

### CUJ 2: Piping Markdown or Disabling Mermaid Rendering

*   **Given:** A Markdown document contains a supported ` ```mermaid ` block (`flowchart` in Phase 1; `sequenceDiagram` once Phase 2 ships).
*   **When:** Glow renders the document in piped `notty` mode (`glow doc.md | cat`) with default settings, and separately with Mermaid disabled (`glow --mermaid=false doc.md`, `mermaid: false` in `glow.yml`, or `GLOW_MERMAID=false`).
*   **Then:** In piped `notty` mode (with `--mermaid=true`), Glow outputs a monochrome diagram using 7-bit ASCII box-drawing and connector glyphs with zero ANSI escape sequences (preserving UTF-8 labels); when Mermaid is disabled, Glow renders the original fenced `mermaid` code block untouched while keeping `--images` behavior unaffected.

### CUJ 3: Viewing a Wide Flowchart in the TUI Pager with Line Numbers Enabled

*   **Given:** A user opens a Markdown file containing a 140-column `flowchart LR` (even beneath an OSC 66 scaled section heading or a Kitty header image) in an 80-column terminal with `glow -t -l doc.md` (TUI pager).
*   **When:** The user pans right (`right`/`l`) to the right edge of the diagram, pans back left (`left`/`h`) to column 0, presses `left`/`h` again (or `esc` at any offset), and presses `c` to copy the document.
*   **Then:**
    *   All 140 columns of the diagram are reachable without clipping the rightmost 4 columns (the width of the line-number gutter).
    *   Line numbers remain pinned in the left gutter while panning.
    *   On-screen Kitty image placeholders and OSC 66 scaled headings stay anchored at column 0 without corruption.
    *   Pressing `left`/`h` while panned right scrolls left instead of closing the document.
    *   Pressing `left`/`h` at column 0 (or `esc` from any offset) returns to the stash with the horizontal scroll position reset to column 0.
    *   Pressing `c` copies the original Markdown source, including the raw ` ```mermaid ` fence.

### CUJ 4: Graceful Fallback on Malformed or Unsupported Diagrams

*   **Given:** A Markdown file contains both a valid `flowchart LR` block and either a syntax-broken `mermaid` block, an unsupported diagram type (`gantt` / `erDiagram`), or a graph exceeding complexity or time limits.
*   **When:** Glow renders the file in CLI or TUI mode (and when the user resizes the TUI window multiple times).
*   **Then:** The valid diagram renders as a styled diagram; the invalid, unsupported, or oversized block falls back to the original syntax-highlighted fenced `mermaid` code block without failing the document render or panicking; a structured diagnostic entry (containing fixed error classifications and excluding raw diagram source) is written once per unique failed block to `glow.log` without repeating on resizes.

--------------------------------------------------------------------------------

## Technical Plan (Architecture)

### High-Level Pipeline

Glow integrates Mermaid rendering via a single exported entry point (`mermaid.Render`) in a new internal package (`internal/mermaid`) wrapping `charm.land/glamour/v2`, leaving `glamour/v2` unmodified and keeping the raw Markdown input immutable across CLI and TUI flows. `utils.ApplyTextSizing` (Glow's post-processor that converts heading markers into Kitty OSC 66 scaled text sequences) continues to run after `mermaid.Render`, affecting only marked headings.

```text
Markdown input (after utils.RemoveFrontmatter)
  │
  ├─ if !mermaidEnabled || isCode (where isCode = !utils.IsMarkdownFile) ─────┐
  │                                                                           │
  ▼ (mermaidEnabled && !isCode)                                               │
internal/mermaid.Render(md, opts, cache, renderFn)                            │
  ├─ 1. Preprocess: LF-normalize; parse AST with goldmark (GFM + DefList)     │
  ├─ 2. Locate FencedCodeBlock nodes whose info-string language == "mermaid"  │
  ├─ 3. Enforce per-document evaluated-block cap and cumulative time budget   │
  ├─ 4. For each block:                                                       │
  │     ├─ Check pre-parse quotas & v1 header allowlist                       │
  │     ├─ Check session cache: (sha256(src), useASCII)                       │
  │     ├─ Render via semaphore-guarded AlexanderGrooff/mermaid-ascii         │
  │     │    (timed acquire, worker-owned lease, recover(), output-size cap)  │
  │     ├─ Strip ANSI & C0/C1 control runes; apply theme (ASCII or ANSI-256)  │
  │     └─ On success (if effective width fits sentinel): substitute blank-   │
  │          line-isolated sentinel; else leave original fence intact         │
  ├─ 5. Invoke renderFn(preprocessed) ──► fresh glamour.TermRenderer.Render   │
  └─ 6. Splice rendered diagrams back into ANSI output:                       │
        ├─ if ok:  preserve blockquote bars, keep list markers on line 0 only │
        └─ if !ok: log Warn (sentinel_missing) and call renderFn(originalMd)  │
                                                                              │
glamour.TermRenderer.Render(originalMd) ◄─────────────────────────────────────┘
  ▼
utils.ApplyTextSizing(out)
  │
  ├─ CLI direct / -p pager / piped stdout ──► write out
  └─ TUI pager ──► pagerModel view-time visible-window slicer (protected
                   Kitty/OSC 66 lines pinned at col 0; sticky -l gutter)
```

### Package Boundaries & Responsibilities

#### `internal/mermaid` — Pure Diagram Extraction, Rendering & Splicing

Placing Mermaid support under `internal/` keeps Glow's public Go API unchanged and isolates the internal `internal/mermaid/engine/` packages from `main`, `ui`, and `utils` with zero new external `go.mod` dependencies. `internal/mermaid` performs zero filesystem I/O and does not import `charm.land/glamour/v2/ansi`.

*   **Single Orchestration Entry Point:** Exposes `mermaid.Render(md, opts, cache, renderFn)` while keeping sentinel planning, preprocessing, and splicing unexported. Prevents sentinel leakage by design: if Glamour ever splits or drops a sentinel, `mermaid.Render` itself invokes `renderFn(originalMd)` to fall back to the unmodified syntax-highlighted Markdown without duplicating fallback logic across callers.
*   **Goldmark AST Fence Extraction:** Parses LF-normalized (`\n`) Markdown using Goldmark with the same extensions as `glamour/v2` (`GFM` and `DefinitionList`) and walks fenced code blocks whose first info-string token matches `"mermaid"` case-insensitively. Validates supported container prefixes (blockquotes and single list items), inspects only the single candidate closing-fence line following Goldmark's parsed block body, and fails soft to raw fenced code on unsupported mixed containers rather than scanning forward or truncating surrounding prose.
*   **Fail-Soft Sentinel Substitution & Splicing:** Substitutes rendered diagrams with compact, collision-checked single-line sentinels surrounded by container-aware blank lines so Glamour does not merge adjacent paragraphs or convert sentinels into Setext headings. Per-block width checks deduct Glamour's document margin and container indentation before substituting. Spliced lines preserve blockquote bars (Unicode `│` and ASCII `|`) on every row, keep list markers on line 0 only, and emit SGR resets solely when the captured prefix contains ANSI escapes in non-ASCII themes.
*   **Bounded Engine Containment:** Wraps `internal/mermaid/engine/render.Diagram` behind an unexported render hook (for unit-test fault injection without exporting a speculative interface). Has zero `logrus` or global logger mutation, and protects concurrent TUI renders with a 1-slot semaphore plus a worker-owned monotonic lease: normal overlapping renders wait up to the per-diagram timeout without spawning extra worker goroutines, while a worker still running past the per-diagram timeout (`diagramTimeout`) triggers immediate non-blocking fail-soft until it finishes and clears its lease in its deferred cleanup. Inside `internal/mermaid/engine/`, hard canvas-cell (`131072` cells), A* step (`15000`/`80000`), and sequence width/output caps return `diagram.ErrQuotaExceeded` before unbounded allocation.
*   **Pre-Parse Quotas, Header Gate & Sanitized Logging:** Enforces grammar-agnostic size, physical line count, line-length, output-size, per-diagram timeout, and per-document evaluated-block budgets before invoking upstream layout, and validates diagram headers against the v1 allowlist (`flowchart`/`graph` `TD`/`TB`/`BT`/`LR`/`RL` in Phase 1; adding `sequenceDiagram` in Phase 2). Structured log entries to `glow.log` use closed `stage`, `err_kind`, and `diagram_type` enumerations (mapping unrecognized headers to `"unsupported"`) and never log raw diagram source or raw upstream error strings.
*   **Theme Styling & Session Layout Cache:** Strips upstream ANSI escapes and bare C0/C1 control characters, outputs monochrome 7-bit ASCII box-drawing and connector glyphs with zero ANSI escape sequences (preserving UTF-8 diagram labels) for `ThemeASCII` (`notty` and `ascii` styles), and styles Unicode box-drawing borders and label runs with ANSI-256 palettes for `ThemeDark` and `ThemeLight`. Caches unstyled layouts and deterministic failures (never transient timeouts or document-budget skips) in a bounded thread-safe LRU cache keyed by `(sourceHash, useASCII)`—re-checked inside the semaphore hold to coalesce overlapping cold-cache TUI renders—alongside a separate bounded set for log deduplication so positive layouts cannot evict failure-logging records.

#### `main` (`main.go`, `config_cmd.go`) and `utils` (`utils/utils.go`) — CLI Configuration & Stateless Theme Polarity

*   **Orthogonal Configuration & Precedence:** Adds `--mermaid` (default `true`), Viper key `"mermaid"`, `defaultConfig` entry `mermaid: true` (the default `glow.yml` template in `config_cmd.go`), and `ui.Config.Mermaid` (`GLOW_MERMAID`). Precedence in CLI and `runTUI` is `--mermaid` flag > `GLOW_MERMAID` environment variable (via Viper's `"glow"` env prefix and `AutomaticEnv`) > `glow.yml` > default `true`; `ui.Config`'s `env` tag serves standalone `ui` library callers and tests. `--images` remains reserved for Kitty/Sixel graphics.
*   **`executeCLI` Short-Circuit & Flag Cleanup:** Branches to TUI execution before constructing Glamour or rendering Markdown, eliminating wasted CLI work on `glow -t`. Preserves code-block wrapping for remote code-file URLs (where `runTUI` receives an empty local path, whereas local code files are wrapped inside `ui/pager.go` using their filename). Evaluates `pager`, `tui`, and `useImages` from the booleans already resolved by `validateOptions` (from flags, env, and `glow.yml`) instead of redundant `cmd.Flags().Changed(...)` calls.
*   **Lazy CLI Probing & Stateless Style Resolution:** Probes terminal background polarity in `main.go` *only* when `--style` is `"auto"`, both stdin and stdout are TTYs, and `TERM` is neither empty nor `"dumb"`. A single stateless `utils.ResolveStyle(style, terminalIsDark)` helper resolves `"auto"`, all built-in styles (including `"notty"` and `"ascii"` with zero disk I/O), and custom JSON stylesheets (via `utils/utils.go`'s existing `ExpandPath` and `styleConfigFromFile`, which returns `charm.land/glamour/v2/ansi.StyleConfig`, plus `lipgloss.Color` luminance) into `(effectiveStyle, styleIsDark)`, which both `main.go` and `ui/pager.go` pass into `utils.GlamourStyle` and `mermaid.ThemeFromPolarity`. Removes the live `os.Stdin` query from `utils.styleConfigFor` (the existing unexported helper invoked by `utils.GlamourStyle`) so style loading is deterministic for all callers.

#### `ui` (`ui/config.go`, `ui/ui.go`, `ui/pager.go`) — Race-Free Polarity Updates & Segmented Horizontal Scrolling

Glow's Bubble Tea TUI is structured around a root `model` (holding shared `*commonModel` config/styles/dimensions and active `state`), a `stashModel` file browser, and a `pagerModel` document viewer (`stateShowDocument`) built on `charm.land/bubbles/v2/viewport` (`bubbles/v2/viewport`). Each loaded document lives in `pagerModel.currentDocument` (`Body` for raw source text and `Note` for display name/filename), and Markdown rendering runs asynchronously in background `tea.Cmd` goroutines via `glamourRender` in `ui/pager.go`. Today, `pagerModel` renders documents containing remote images in two passes—pass 1 displays text immediately while pass 2 fetches and re-renders remote images (currently correlated by a dedicated pass counter)—and stages unseen Kitty graphics escape sequences out-of-band via `tea.Raw`, holding the rendered document text in a pending buffer until Bubble Tea delivers `tea.RawMsg` confirming those graphics were written.

*   **Race-Free `tea.BackgroundColorMsg` Re-Rendering:** Stores terminal dark-mode polarity on `commonModel` and snapshots it by value on the Bubble Tea main loop before spawning any background render command. `pagerModel` maintains a single monotonic render sequence counter (unifying pass-1 document renders and pass-2 remote-image loads), incremented via one render helper on every render dispatch and on document unload. Update handlers check this counter to discard out-of-order renders, stale remote-image loads, stale staged graphics text, and post-unload completions before transitioning into `stateShowDocument`, and re-render if a window resize arrives while a document is still loading from the stash.
*   **View-Time Visible-Window Horizontal Scrolling & Sticky Line Numbers:** `pagerModel` owns horizontal pan offset and line classification while delegating vertical scroll state, raw content retrieval, and vertical key/mouse navigation to `bubbles/v2/viewport` (with its internal horizontal offset fixed at `0`). On `right`/`l`, `left`/`h`, and resize, horizontal offset updates and clamps in `O(1)`. `pagerModel.View()` renders only the visible vertical window (work proportional to viewport height rather than total document lines, `O(viewport height × line width)`), prepending the sticky 4-column line-number gutter directly when enabled, horizontally slicing non-protected lines, and emitting Kitty Unicode placeholder and OSC 66 scaled-heading lines verbatim at column 0 without passing them through the viewport's internal line-clipping pass. Pressing `left`/`h` returns to the stash only at column 0, and `helpView()` displays the horizontal scroll keys.

--------------------------------------------------------------------------------

## Alternatives Considered

### Alternative A: External CLI Renderer (`mmdc` / Node.js / Headless Chromium)

*   **Pros:** Full upstream Mermaid.js grammar and diagram coverage natively, including all SVG styling and `<foreignObject>` HTML labels.
*   **Cons:** Requires users to install Node.js, `mermaid-cli`, and a headless browser; adds hundreds of milliseconds to seconds of subprocess startup latency per diagram; breaks cross-platform static binary portability.
*   **Reason for Rejection:** Rejected by author: violates Glow's single self-contained pure-Go binary constraint and introduces external runtime dependencies and subprocess startup overhead.

### Alternative B: Remote Rendering Service (`mermaid.ink`)

*   **Pros:** Zero local parsing or layout code; supports full Mermaid.js diagram types via Glamour's existing remote image fetcher.
*   **Cons:** Transmits private Markdown diagram source and the user's IP address to a third-party server; fails offline; does not work when `loadRemoteImages` is disabled (Glow's default).
*   **Reason for Rejection:** Rejected by author: leaks private document contents and user IP addresses over the network, contradicting Glow's default offline and privacy posture (`loadRemoteImages: false`).

### Alternative C: Dual `oksvg`-Compatible SVG + ASCII Renderer in v1

*   **Pros:** Renders graphical diagrams on Kitty and Sixel terminals using `charm.land/glamour/v2`'s existing `oksvg` rasterizer while falling back to ASCII on other terminals.
*   **Cons:** Inspection of pinned `glamour/v2/ansi/svg.go:278-293`, `glamour/v2/ansi/image.go:276-286`, `srwiley/oksvg/draw.go`, `srwiley/oksvg/utils.go:63-96`, and `srwiley/oksvg/icon_cursor.go:373-380` shows Glamour's SVG rasterizer lacks `<marker>` arrowheads, 2-point `<polyline>` segments, compound CSS `<style>` selectors, CSS variables (`var(--...)`), `<style>`-based text styling, `<foreignObject>`, `dy`/`dx`, and `dominant-baseline`, and dumps raw `data:` URIs on parse failure. Existing pure-Go SVG Mermaid libraries (`zkrebbekx/go-mermaid`, `f1sherb0y/mermaid-go`, `yashikota/mermaigo`) emit constructs outside `oksvg`'s subset or require HarfBuzz/Graphviz dependencies. Pairing two separate parsers also introduces syntax parity drift between Kitty and non-Kitty terminals, triggers an ASCII-to-SVG flash on TUI startup (when async `uv.KittyGraphicsEvent`, Bubble Tea v2's `ultraviolet` response to Glow's startup Kitty capability query, upgrades `ImageProtocolNone` to Kitty placeholders), and shrinks tall flowcharts under `--image-max-rows=20`.
*   **Reason for Rejection:** Rejected by author: high engineering and maintenance cost around `oksvg` incompatibilities, dual-parser divergence, and 20-row text legibility degradation compared to a single Unicode/ASCII renderer.

### Alternative D: Dual Direct Pure-Go `image.RGBA`/PNG + ASCII Renderer in v1

*   **Pros:** Produces pixel graphics on Kitty and Sixel while bypassing `oksvg` limitations by feeding PNG bytes into Glamour's image encoder.
*   **Cons:** Requires building and maintaining two separate layout and drawing backends (pixel + character grid) in v1, still suffers from 20-row downscaling legibility limits and Sixel nearest-neighbor scaling, and reintroduces the TUI startup ASCII-to-graphics flash.
*   **Reason for Rejection:** Rejected by author for v1 (deferred to v2): dual-backend maintenance is not justified before validating single-renderer Unicode/ASCII usage; a v2 pixel backend can be introduced behind a dedicated image-oriented contract in `internal/mermaid` if users request it.

### Alternative E: Upstream Fenced-Code-Block Hook in `charm.land/glamour/v2`

*   **Pros:** Eliminates the second Goldmark AST parse inside Glow, provides direct access to Glamour's `blockStack` width and indentation, and lets all `glamour` consumers reuse the extension point.
*   **Cons:** Blocks Glow on cross-repo API design, release, and version bumping in `charm.land/glamour/v2`, and still requires an opt-out inside Glamour's document-level `lipgloss.Wrap(..., " ,.;-+|")` pass so wide ASCII diagrams are not wrapped.
*   **Reason for Rejection:** Rejected by author for v1 (deferred): keeping v1 self-contained in `internal/mermaid` via Goldmark extraction and post-Glamour sentinel splicing avoids cross-repo coupling while matching Glow's existing `utils.ApplyTextSizing` post-processing pattern.

### Alternative F: `github.com/pgavlin/mermaid-ascii` or a Narrow In-House Renderer

*   **Pros:** `pgavlin/mermaid-ascii` exposes modular `pkg/` subpackages without routing through a `cmd` package (unlike `AlexanderGrooff/mermaid-ascii`, whose rendering entry point `cmd.RenderDiagram` lives in `cmd`) and supports 20+ additional diagram types; an in-house renderer adds zero third-party dependencies, zero `logrus`/global-state risk, and exact control over mid-parse quotas and styling.
*   **Cons:** `pgavlin/mermaid-ascii` is a downstream fork with a broad 22-diagram scope beyond Glow's v1 requirements; an in-house renderer carries high upfront implementation cost and ongoing parser/layout maintenance for Mermaid's flowchart and sequence grammar variants (subgraphs, quoting, arrows, control-flow blocks).
*   **Reason for Rejection:** Rejected by author: upstream `github.com/AlexanderGrooff/mermaid-ascii` (expected MIT license; to be confirmed in Phase 0) matches Glow's scoped v1 diagram set (`flowchart`/`graph` `TD`/`TB`/`BT`/`LR`/`RL` and `sequenceDiagram`), while its `cmd`/global/`logrus` risks are audited in Phase 0 and contained inside `internal/mermaid` via a timed 1-slot channel semaphore, a worker-owned monotonic lease, `logrus.SetOutput(io.Discard)` (if no injectable logger is available), and `defer recover()`.

### Alternative G: Tying Mermaid Rendering to `--images`

*   **Pros:** Introduces no new CLI flags or `glow.yml` configuration keys.
*   **Cons:** Overloads a terminal pixel-graphics flag with pure-text diagram rendering, makes `--images=false` ambiguous (disable graphics only vs. disable all diagrams), prevents users over SSH/tmux from disabling terminal graphics without disabling text diagrams, and leaves piped/`notty` scripts with no dedicated opt-out.
*   **Reason for Rejection:** Rejected by author: decoupling `--mermaid` (`mermaid` config / `GLOW_MERMAID`) from `--images` keeps both controls orthogonal and predictable.

### Alternative H: Dedicated Non-Default TUI Horizontal Scroll Keys (`H`/`L` or `shift+left`/`shift+right`)

*   **Pros:** Leaves `ui/ui.go`'s unconditional `left`/`h` document-unload behavior untouched.
*   **Cons:** Conflicts with standard pager `left`/`h` and `right`/`l` horizontal scroll conventions, making horizontal panning less discoverable.
*   **Reason for Rejection:** Rejected by author: context-aware `left`/`h` (scrolling left while panned right and returning to the stash only at column 0, with `esc`/`delete` always returning to the stash immediately) preserves existing stash-return navigation while matching standard pager navigation.

### Alternative I: Full Mermaid Diagram Coverage & Two-Pass Async TUI Pipeline in v1

*   **Pros:** Covers lower-frequency diagram types (`gantt`, `erDiagram`, `classDiagram`, `stateDiagram`, `mindmap`) immediately and prevents any slow render from delaying initial prose display in the TUI.
*   **Cons:** Broad diagram coverage multiplies grammar edge cases and failure modes before the core pipeline is proven; a two-pass spinner/token pipeline duplicates the multi-pass reconciliation complexity of Glow's existing async remote-image loader in `ui/pager.go` for local text layout.
*   **Reason for Rejection:** Rejected by author: phased v1 scope (`flowchart`/`graph` first, `sequenceDiagram` second) and synchronous rendering inside `glamourRender`'s background `tea.Cmd` goroutine (guarded by hard quotas, `recover()`, and a bounded session cache) avoid adding a second async render pass and token-reconciliation state to `pagerModel`.

--------------------------------------------------------------------------------

## Non-Functional Requirements

*   **Security & Privacy:**
    *   Zero outbound network requests are made for Mermaid rendering (`CGO_ENABLED=0`, fully offline).
    *   Structured `charmbracelet/log` entries written to `glow.log` record only `stage`, `diagram_index`, `diagram_type` (supported v1 canonical keyword, `"unsupported"`, or `"unknown"`), `theme`, `cache_hit`, `duration_ms`, and (on failure or skip) a fixed `err_kind`. Log levels are `Debug` for successful renders and expected unsupported diagram types, and `Warn` for syntax errors, quota breaches, timeouts, recovered panics, and missing sentinels. Raw Mermaid source text and raw upstream error strings are never logged.
    *   Sentinel nonces are generated with `crypto/rand` and collision-checked against input Markdown so untrusted Markdown cannot spoof sentinel markers.
*   **Performance & Latency:**
    *   Target mean latency is `<10ms/op` in `BenchmarkRenderFlowchart` (5–40 node diagrams calling `mermaid.Render` with a pass-through stub `renderFn`, measuring extraction, upstream layout, sanitization/styling, and splicing without Glamour overhead), validated via Go benchmarks in Phase 1. In TUI mode, `glamourRender` already executes on a background `tea.Cmd` goroutine so the Bubble Tea UI loop stays responsive.
    *   Hard per-diagram (`64 KiB` source, `300` physical lines, `1 KiB` per line, `256 KiB` output, `500ms` timeout, `defer recover()`) and per-document (`128` scanned `mermaid` blocks, `32` evaluated blocks entering cache/upstream layout—whether success or failure, hit or miss—and `2s` cumulative `docTimeout`) limits bound CPU and memory on pathological inputs.
    *   The bounded session cache (`64` entries, `4 MiB` total bytes, incremental LRU eviction) gives `O(1)` per-block lookup on TUI resizes and dark↔light polarity flips without re-running `mermaid-ascii` layout (Goldmark fence extraction still runs per render).
*   **Backward Compatibility, Rollout & Rollback:**
    *   `--mermaid` defaults to `true`, so CLI, external pager, piped (`notty`), and TUI users receive rendered diagrams by default. Scripts or users requiring untouched raw ` ```mermaid ` code blocks can opt out via `--mermaid=false`, `mermaid: false` in `glow.yml`, or `GLOW_MERMAID=false`.
    *   `--images` behavior is unchanged for PNG/JPEG/GIF/SVG Markdown images.
    *   Existing TUI `left`/`h` stash-return navigation is unchanged at column 0, and `esc`/`delete` always return to the stash immediately.
    *   Disabling Mermaid rendering requires only changing the default to `mermaid: false` or removing the `internal/mermaid` call sites; a full rollback also reverts the `ui/` horizontal-scroll changes without any config-file migration.

--------------------------------------------------------------------------------

## Risks & Mitigations

| Risk / Limit | Impact | Mitigation |
| :--- | :--- | :--- |
| **Upstream `cmd` package safety (`AlexanderGrooff/mermaid-ascii`)** | Importing a `cmd` package could introduce `os.Exit`, `logrus.Fatal` (uncatchable by `recover()`), per-call or global `logrus.SetOutput` (affecting external `charm.land/glow/v3/ui` callers), mutable cross-call package globals, `init()` side effects, or large transitive dependencies. | **Phase 0 pre-flight gate** audits the pinned release source (including sequential mixed-mode and post-panic global-state cleanliness), checks for a non-`cmd` package or injectable logger, and verifies transitive `go.mod` and binary-size delta (`<= 3 MiB`) before Phase 1 coding begins. If blocking defects are found, pivot to an alternate library or narrow in-house renderer before Phase 1. |
| **Non-preemptible Go worker on timeout** | Assuming `cmd.RenderDiagram` provides no `context.Context` cancellation (to be verified in Phase 0), an infinite-looping input holds the 1-slot semaphore until it returns, disabling Mermaid rendering for the rest of the session. | Pre-parse quotas (`64 KiB`, `300` physical lines, `1 KiB`/line) bound input size before invoking the upstream parser. Timed semaphore acquisition with double-checked cache lookup serializes overlapping renders without duplicate work or extra goroutines. A worker-owned monotonic lease triggers immediate non-blocking fail-soft once a worker exceeds the full `diagramTimeout` (ignoring any truncated `remainingDocBudget`, the time left in the `2s` `docTimeout`). Because `upstreamInFlight` is set only while holding `upstreamSem` right before spawning the worker and cleared only by that worker's `defer` before releasing `upstreamSem`, timed-out callers never mutate lease state, avoiding caller/worker latch races. A capacity-1 buffered result channel prevents worker deadlock on timeout, and transient `errTimeout` is never negative-cached. |
| **Multi-diagram document DoS & 2D grid memory amplification** | A document with hundreds of diagrams (repeated cached blocks, unsupported blocks, or syntax-broken blocks) or long labels producing huge sparse ASCII grids could stall rendering, thrash caches/logs, or exhaust memory before `maxOutputBytes` is checked. | Document-level budgets cap scanned blocks at `maxScannedBlocksPerDoc = 128`, evaluated blocks (success or failure, hit or miss) at `maxDiagramsPerDoc = 32` (capping unstyled output at `8 MiB`), and total time at `docTimeout = 2s`; hitting any cap emits one warning and breaks out of the loop immediately. Per-diagram `maxLineBytes = 1 KiB`, `maxOutputBytes = 256 KiB`, the bounded LRU cache (`64` entries / `4 MiB`), and Phase 0's `<= 32 MiB` peak-heap audit further bound memory. |
| **CLI wide-diagram terminal wrapping** | Direct CLI stdout (`glow doc.md`) has no horizontal viewport; diagrams wider than the terminal wrap at the terminal emulator edge. | Documented as an explicit v1 Non-Goal; TUI pager (`glow -t doc.md`) and `-p` (`less -S`) provide horizontal panning for wide diagrams. |
| **Protected Kitty placeholders & OSC 66 headings during TUI horizontal pan** | Slicing column 0 on a Kitty `U+10EEEE` image placeholder or `\x1b]66;` scaled heading corrupts rendering. | `pagerModel.View()` performs view-time visible-window slicing, slicing only non-protected lines and emitting protected lines verbatim at column 0 (bypassing the viewport's internal `ansi.Cut` from `github.com/charmbracelet/x/ansi`), allowing diagrams to pan horizontally even when headings or logos share the viewport. |
| **Narrow-width sentinel wrapping** | `glamour/v2`'s `lipgloss.Wrap` hard-breaks unbroken tokens exceeding inner block width (after Glamour's document margin and container indent). | Compact single-line sentinel, per-block effective-width pre-check, and `mermaid.Render` automatically re-running `renderFn(originalMd)` on a fresh renderer if any sentinel is missing, preventing sentinel tokens from leaking into output. |
| **Piped stdin on light terminals (`cat doc.md \| glow -`)** | `lipgloss.HasDarkBackground(os.Stdin, os.Stdout)` requires both stdin and stdout to be TTYs; piped stdin defaults `auto` to `dark`. | Documented behavior matching Glow's TTY-detection constraint; users can pass `-s light` explicitly. |

--------------------------------------------------------------------------------

## Additional Resources

*   [concepts_brief.md](../../concepts_brief.md) — Upstream concept brief and multi-lens ideation synthesis
*   [README.md](../../README.md), [ui/README.md](../../ui/README.md), [utils/README.md](../../utils/README.md) — Package documentation and interface contracts for Glow (`main`, `ui`, `utils`)

## Future Improvements

*   **Direct Pure-Go PNG Diagram Backend (v2):** Deferred — a prototype PNG/Sixel mode was evaluated and reverted because Glamour's default `--image-max-rows=20` nearest-neighbor scaling degraded diagram legibility compared to styled Unicode box drawing. May be revisited in v2 with dedicated viewport scaling if requested.
*   **Upstream `glamour/v2` Fenced-Code-Block Hook:** Contribute a generic fenced-code-block renderer option (and per-block wrap opt-out) to `charm.land/glamour/v2` to remove the second Goldmark AST parse and sentinel splicing layer.
*   **Expanded Diagram Types:** Evaluate adding `stateDiagram-v2`, `classDiagram`, and `erDiagram` behind the same quota and fail-soft framework after Phase 1 and Phase 2 stabilize.
*   **Quota Calibration:** Tune `maxBytes`, `maxLines`, `maxLineBytes`, and `diagramTimeout` if real-world usage surfaces legitimate diagrams rejected by the v1 defaults.

--------------------------------------------------------------------------------

## Detailed Implementation Plan

All new and modified Go files must satisfy `.golangci.yml` v2 rules (`exhaustive` switches on `Theme`, `wrapcheck` wrapping of external errors via `fmt.Errorf("...: %w", err)`, `godot` periods on exported comments, `goconst`, `unparam`, `revive`, and `unused`).

### Target Scope & File Boundary

| Phase | File Path | Action | Scope |
| :--- | :--- | :--- | :--- |
| 0 | `docs/designs/mermaid_rendering.md` | Modify | Record Phase 0 audit results, pinned baseline (`1.6.2` / `e7a2d2f81cdb`), and narrowed internal copy decision in `Open Questions` |
| 0 | `internal/mermaid/engine/...` | Create | Narrowed, MIT-attributed internal copy of `pkg/{diagram,graph,sequence,render}` with canvas/step bounds and unit tests (zero new deps, zero `logrus`) |
| 0, 1 | `go.mod`, `go.sum` | Modify | Revert `mermaid-ascii` (Phase 0); `go mod tidy` to promote `github.com/yuin/goldmark` to direct (Phase 1) |
| 1 | `internal/mermaid/types.go` | Create | `Theme`, `Options`, sentinel errors |
| 1 | `internal/mermaid/extract.go` | Create | Goldmark AST fenced-block extraction & single-line closing-fence verification |
| 1, 2 | `internal/mermaid/adapter.go` | Create / Modify | Upstream adapter, semaphore/lease guard, quotas, Phase 1 & Phase 2 header gate |
| 1 | `internal/mermaid/theme.go` | Create | `ThemeFromPolarity`, control-rune sanitization, and ANSI-256 / 7-bit ASCII styling |
| 1 | `internal/mermaid/cache.go` | Create | Bounded thread-safe LRU layout cache (`container/list`) and `loggedHashes` set |
| 1 | `internal/mermaid/pipeline.go` | Create | Exported `Render` orchestration and unexported `preprocess` / `splice` |
| 1, 2 | `internal/mermaid/mermaid_test.go` | Create / Modify | Unit, race, and benchmark tests (Phase 1 flowcharts; Phase 2 sequence diagrams) |
| 1 | `utils/utils.go`, `utils/utils_test.go` | Modify / Create | `AutoStyle`, stateless `ResolveStyle`, `styleConfigFor` cleanup, and tests |
| 1 | `main.go`, `config_cmd.go` | Modify | `--mermaid` flag/config, lazy CLI probe, `--tui` short-circuit, signature cleanup |
| 1, 2 | `glow_test.go` | Modify | CLI integration tests (Phase 1 flowcharts; Phase 2 sequence diagrams) |
| 1 | `ui/config.go`, `ui/ui.go`, `ui/pager.go` | Modify | `Config.Mermaid`, unified `renderSeq`, view-time horizontal pan, sticky `-l`, `helpView` |
| 1 | `ui/pager_test.go`, `ui/ui_test.go` | Modify | TUI rendering, horizontal scroll, protected lines, polarity re-render, `-race` tests |
| 2 | `README.md`, `ui/README.md`, `utils/README.md`, `internal/mermaid/README.md` | Modify / Create | User docs and package contract READMEs |

### Phase 0: Upstream Dependency Verification & Pinning

**Goal:** Audit and pin `github.com/AlexanderGrooff/mermaid-ascii` before writing production code.

#### 1. `go.mod`, `go.sum`, and `docs/designs/mermaid_rendering.md` (Modify)

*   **Type / Scope:** Go Module Manifest & Design Gate Resolution
*   **Proposed Changes:**
    *   Fetch and pin the latest tagged release via `go get github.com/AlexanderGrooff/mermaid-ascii@<pinned-tag>` **without** running `go mod tidy` (since no `.go` file imports it yet; `go mod tidy` runs in Phase 1 once `internal/mermaid` exists).
    *   Audit the pinned module source in `GOMODCACHE` against five pass/fail gates:
        1. Confirm the upstream module is MIT-licensed.
        2. Document exact `cmd.RenderDiagram` and `pkg/diagram.Config` signatures (including `UseAscii`) and whether `context.Context` cancellation is supported.
        3. Verify `flowchart`/`graph` (`TD`/`TB`/`BT`/`LR`/`RL`) and `sequenceDiagram` support, and determine whether `adapter.go` must strip Mermaid YAML frontmatter or `%%{...}%%` directives before calling `RenderDiagram`.
        4. Audit upstream safety, memory, and logger surface:
            *   Confirm zero reachable `os.Exit`, `logrus.Fatal`, or per-call `logrus.SetOutput` calls, no `init()` side effects performing I/O, flag registration, or process-global logger/stdout mutation, and that `cmd.RenderDiagram` avoids or resets all mutable package-level globals across sequential mixed-mode calls (`UseAscii` true/false, `TD`/`LR`/`sequenceDiagram`) and after a recovered panic.
            *   Measure peak heap allocation on worst-case quota-boundary fixtures (`64 KiB`, `300` lines, `1 KiB`/line) against an explicit `<= 32 MiB` per-diagram ceiling (tightening pre-parse quotas or adding node/participant limits if exceeded).
            *   Check whether a non-`cmd` package or injectable logger is exposed so external `charm.land/glow/v3/ui` callers avoid process-global `logrus` mutation (if global `logrus.SetOutput(io.Discard)` is unavoidable, decide explicitly whether to accept and document it or pivot to an alternate library).
        5. Verify `CGO_ENABLED=0` builds cleanly with a binary-size delta `<= 3 MiB` (measured via a scratch build in a temporary directory outside the repo).
    *   Record the pinned version tag and audit results by resolving `Open Questions` in `docs/designs/mermaid_rendering.md`.

#### Phase 0 Checkpoint

*   `CGO_ENABLED=0 go build ./... && go test ./...` passes, the exact version tag is pinned in `go.mod`, and `Open Questions` is resolved in this document.

### Phase 1: Core Pipeline (`flowchart`/`graph`), CLI/TUI Integration & Horizontal Scrolling

**Goal:** Ship end-to-end pure-Go `flowchart`/`graph` (`TD`, `TB`, `BT`, `LR`, `RL`) rendering across CLI and TUI, `--mermaid` configuration, stateless style polarity resolution, race-free TUI polarity re-renders, and view-time TUI horizontal scrolling with sticky line numbers.

#### 2. `internal/mermaid/types.go` (Create)

*   **Type / Scope:** Package Contracts & Sentinel Errors
*   **Proposed Changes:**
    *   Define `Theme` enum (`ThemeDark`, `ThemeLight`, `ThemeASCII`) with `String() string` returning `"dark"`, `"light"`, `"ascii"`, or `"unknown"` for any invalid value (`"notty"` and `"ascii"` styles both map to `ThemeASCII`).
    *   Define minimal `Options` struct (`Theme Theme`, `WrapWidth int`). Quota and timeout defaults live as unexported package variables in `adapter.go` and `pipeline.go` (overridable directly in `package mermaid` unit tests).
    *   Define unexported sentinel errors (`errUnsupportedDiagram`, `errQuotaExceeded`, `errTimeout`, `errBackendPanic`) since `mermaid.Render` always fails soft and unit tests live in `package mermaid`.

#### 3. `internal/mermaid/extract.go` (Create)

*   **Type / Scope:** Goldmark AST Fenced-Block Extractor
*   **Proposed Changes:**
    *   Define `blockSpan` struct (`Index int`, `StartLine int`, `EndLine int`, `OpenPrefix string`, `ContinuationPrefix string`, `BlockquoteDepth int`, `Source string`).
    *   Implement `extractMermaidBlocks(md string) []blockSpan` (expecting LF-normalized (`\n`) input from `preprocess`):
        *   Split lines without a phantom trailing empty element after a final `\n` (recording `hasTrailingNewline := strings.HasSuffix(md, "\n")` and stripping that single trailing `\n` before building the line slice and line-start byte-offset index, so `preprocess` restores the original EOF newline state on rejoin).
        *   Parse with `goldmark.New(goldmark.WithExtensions(extension.GFM, extension.DefinitionList))` (matching `glamour/v2`) and walk `*ast.FencedCodeBlock`.
        *   Require `node.Info != nil` and match `strings.EqualFold(fields[0], "mermaid")` using `strings.Fields(string(node.Info.Segment.Value(src)))` (handles spaces, tabs, and trailing metadata).
        *   Derive `StartLine` from `node.Info.Segment.Start`, and extract the opening fence rune (`` ` `` or `~`), opening fence length, and `OpenPrefix` (text before the opening fence).
        *   Validate `OpenPrefix` up front against the supported container grammar: zero or more blockquote markers (each with `0–3` optional leading spaces, `>`, and an optional single trailing space), optionally followed (when `*ast.FencedCodeBlock` has an `*ast.ListItem` ancestor in Goldmark's AST) by either a single list marker/indent (such as `- ` or `10. `) or `>= 4`-column/tab list-continuation indentation, plus `0–3` fence-local spaces. Fail soft immediately (skip block) on unsupported interleaved containers where `>` appears after a list marker (e.g., `- > ```mermaid`, even at EOF).
        *   Record `BlockquoteDepth` and `ContinuationPrefix`, replacing any list marker with spaces and expanding tabs via CommonMark 4-column tab stops so blank-line padding and width calculation via `github.com/charmbracelet/x/ansi` (`xansi.StringWidth`) are accurate.
        *   Compute the **single** candidate closing-fence line index `scanStart` as `lineIndex(lastSeg.Stop-1) + 1` when `node.Lines().Len() > 0` (Goldmark appends all content lines to `node.Lines()` and `seg.Stop` points to byte 0 of the following line), or `StartLine + 1` for empty fences. Do **not** run a multi-line forward scan loop.
        *   Inspect only `scanStart`:
            *   If `scanStart >= len(lines)`, set `EndLine = len(lines) - 1` (unclosed fence at EOF, handling both LF-terminated and non-LF-terminated files consistently).
            *   Otherwise check whether `lines[scanStart]` matches the expected container continuation prefix (`BlockquoteDepth` blockquote markers, each allowing `0–3` optional leading spaces, `>`, and an optional single trailing space, plus list-item continuation indentation including `>= 4`-column offsets/tabs when inside `*ast.ListItem`):
                *   If the expected container continuation prefix matches and the remainder matches `0–3` fence-local spaces + `>= openFenceLen` of `openFenceRune` + trailing spaces/tabs only, set `EndLine = scanStart`.
                *   If the expected container continuation prefix matches but the remainder is not a valid closing fence, skip replacing the block (fail soft to raw fenced code).
                *   If the expected container continuation prefix does **not** match (the line exited the blockquote or `*ast.ListItem`), first check whether `lines[scanStart]` still looks like a closing fence after arbitrary leading `>`/spaces/tabs (an orphan closing fence from an unsupported container) and if so skip the block (fail soft); otherwise set `EndLine = scanStart - 1` (unclosed fence terminated before `scanStart`).
        *   Assemble `Source` by concatenating `seg.Value(src)` over `node.Lines()` (so outer blockquote/list markers are stripped).

#### 4. `internal/mermaid/adapter.go` (Create)

*   **Type / Scope:** Upstream Adapter, Header Gate, Quotas & Semaphore Guard
*   **Proposed Changes:**
    *   Define unexported package-level quota/timeout vars (`maxBytes = 65536`, `maxLines = 300`, `maxLineBytes = 1024`, `maxOutputBytes = 262144`, `diagramTimeout = 500 * time.Millisecond`) and unexported `renderDiagramFn` (defaulting to `renderWithUpstream`, overridable in unit tests).
    *   In `renderWithUpstream(src string, useASCII bool) (string, error)`: call the narrowed internal engine (`cfg := diagram.DefaultConfig()`, `cfg.UseASCII = useASCII`, `render.Diagram(src, cfg)`) with zero `logrus` mutation, mapping `diagram.ErrQuotaExceeded` cleanly and wrapping errors with `fmt.Errorf` (`wrapcheck`).
    *   Maintain package-level `upstreamSem = make(chan struct{}, 1)` plus a worker-owned monotonic lease (`upstreamMu sync.Mutex`, `upstreamInFlight bool`, `upstreamStartedAt time.Time`). In `renderGuarded(cleanedSrc string, useASCII bool, timeout time.Duration, cache *Cache, key cacheKey) (unstyled string, cacheHit bool, errKind string, err error)`:
        *   If `timeout <= 0`, return `"", false, "timeout", errTimeout` immediately before touching `upstreamSem`. Compute `deadline := time.Now().Add(timeout)`.
        *   Under `upstreamMu`, if `upstreamInFlight && time.Since(upstreamStartedAt) >= diagramTimeout` (always checking the full per-diagram timeout, never a truncated `remainingDocBudget`), return `"", false, "timeout", errTimeout` immediately (zero goroutines spawned).
        *   Wait on `upstreamSem` with an acquisition timer (`timeout`) before spawning any worker goroutine; if the timer fires before acquiring the slot, return `"", false, "timeout", errTimeout`.
        *   Upon acquiring `upstreamSem`, perform a **double-checked cache lookup** (`if entry, ok := cache.get(key); ok`) before spawning a worker: on hit, release `<-upstreamSem` immediately and return the cached outcome with `cacheHit = true` (coalescing overlapping TUI startup/resize cold-cache renders without duplicating upstream layout).
        *   On miss, check `remaining := time.Until(deadline)`; if `remaining <= 0`, release `<-upstreamSem` and return `"", false, "timeout", errTimeout` without setting `upstreamInFlight` or spawning a worker.
        *   Otherwise, under `upstreamMu` set `upstreamInFlight = true` and `upstreamStartedAt = time.Now()`. Allocate a **capacity-1 buffered** result channel (`resCh := make(chan renderResult, 1)`), snapshot `fn := renderDiagramFn` on the caller goroutine, and spawn one worker goroutine:
            *   The worker runs `fn(cleanedSrc, useASCII)` (on error: `errKind = "render_failed"`), enforces `len(out) <= maxOutputBytes` (on breach: `errKind = "quota"`, `err = errQuotaExceeded`), runs `sanitizeOutput(out)`, and treats `strings.TrimSpace(unstyled) == ""` as deterministic failure (`errKind = "render_failed"`).
            *   Its `defer` executes five ordered steps: (1) recover panics into `res = renderResult{errKind: "panic", err: errBackendPanic}`, (2) store deterministic outcomes in `cache.put` (enforcing strict lock order `upstreamSem` → `cache.mu`, never holding `upstreamMu` across `cache.mu`), (3) acquire `upstreamMu` to clear `upstreamInFlight = false`, (4) release `<-upstreamSem`, and (5) send `res` onto `resCh` (guaranteeing zero deadlock on caller timeout, immediate semaphore availability on return, and prompt `errBackendPanic` delivery).
        *   Select on `<-resCh` vs. `remaining`; timed-out callers return `"", false, "timeout", errTimeout` **without** mutating global lease state or negative-caching (eliminating any caller/worker permanent-poisoning race; the lease resets when the worker finishes).
    *   Implement `checkQuotas(src string) error` (run *before* `detectDiagramType`): enforce `len(src) <= maxBytes`; trim a single trailing `\n` (`strings.TrimSuffix(src, "\n")`, with empty string counting as `0` lines) before enforcing total physical line count `<= maxLines` and max per-line byte length `<= maxLineBytes`, returning `errQuotaExceeded` on breach.
    *   Implement `detectDiagramType(src string) (diagramType string, cleanedSrc string, err error)`:
        *   Skip optional leading Mermaid YAML frontmatter (`--- ... ---`), blank lines, `%%` comment lines, and `%%{...}%%` directive blocks (returning `errUnsupportedDiagram` if frontmatter or `%%{` is unclosed); strip skipped preamble from `cleanedSrc` if Phase 0 shows upstream requires it.
        *   Strip any inline `%%...` comment on the header line, take the prefix before the first `;` (`strings.Cut(line, ";")`), and split with `strings.Fields`.
        *   Match `tokens[0]` case-insensitively against only the supported v1 keywords (`flowchart`, `graph`, `sequenceDiagram`), normalizing to canonical spelling (even when `len(tokens) > 2`); classify any other header token (or empty header) as `"unsupported"` so raw document text is never logged.
        *   In Phase 1, accept `flowchart` or `graph` with `len(tokens)` of `1` or `2` (matching optional direction `TD`, `TB`, `BT`, `LR`, `RL` case-insensitively via `strings.ToUpper`); reject extra tokens, invalid directions, `sequenceDiagram` (until Phase 2), and all `"unsupported"` headers with `errUnsupportedDiagram`.

#### 5. `internal/mermaid/theme.go` (Create)

*   **Type / Scope:** Control-Rune Sanitization & Pure ANSI/ASCII Styling
*   **Proposed Changes:**
    *   Implement `ThemeFromPolarity(style string, styleIsDark bool) Theme` (pure; zero filesystem or `glamour/v2/ansi` imports): `"notty"` and `"ascii"` → `ThemeASCII`; otherwise `ThemeDark` if `styleIsDark` else `ThemeLight`.
    *   Implement `sanitizeOutput(raw string) string`: strip upstream ANSI escapes via `xansi.Strip(raw)`, then sanitize bare C0/C1 control runes mirroring `utils/textsize.go:323-328` (keep `\n`, replace `\t` with space, drop all runes `< 0x20` and `0x7f..0x9f`).
    *   Implement `styleDiagram(unstyled string, theme Theme) string` with an `exhaustive` switch on `Theme`:
        *   For `ThemeASCII`, return `unstyled` unchanged (already stripped of ANSI escapes by `sanitizeOutput` and rendered with 7-bit ASCII box-drawing and connector glyphs while preserving UTF-8 labels).
        *   For `ThemeDark` and `ThemeLight`, classify border runes via Unicode Box Drawing (`U+2500..U+257F`) plus geometric arrows (`U+25B2..U+25C4`), batch contiguous border and label runs (leaving pure spaces unstyled), and apply ANSI-256 muted border and contrasting text colors via `charm.land/lipgloss/v2` (dark: border `"244"`, text `"252"`; light: border `"242"`, text `"235"`).

#### 6. `internal/mermaid/cache.go` (Create)

*   **Type / Scope:** Bounded Thread-Safe LRU Layout Cache & Log Deduplication
*   **Proposed Changes:**
    *   Define `Cache` struct holding `mu sync.Mutex`, `maxEntries int` (default `64`), `maxBytes int` (default `4 << 20`), `totalBytes int`, `entries map[cacheKey]*list.Element`, `order *list.List` (stdlib `container/list` for incremental LRU eviction), and a separate bounded `loggedHashes map[[32]byte]struct{}` (max `256` entries so positive layouts cannot evict failure-logging records).
    *   Define unexported `cacheKey{sourceHash [32]byte, useASCII bool}` and `cacheEntry{key cacheKey, unstyled string, errKind string, err error}`.
    *   Export only parameterless `NewCache() *Cache` (initializing fixed internal defaults `64` entries / `4 MiB`, overridable directly on struct fields in `package mermaid` unit tests); keep `get`, `put`, and `markLogged` unexported (`revive` compliant) and nil-safe (`get` returns miss, `put` is no-op, `markLogged` returns `true` on `nil` receiver).
    *   In `get`: move hit element to front of `order` (LRU) and return entry.
    *   In `put`: skip insertion if `len(entry.unstyled) > c.maxBytes || c.maxEntries <= 0`; on existing key, update in place (adjusting `totalBytes` and moving to front) and evict oldest elements from `order.Back()` (stopping before the newly updated front element) while `c.totalBytes > c.maxBytes`; before inserting a new key, evict oldest elements from `order.Back()` while `len(c.entries) >= c.maxEntries || c.totalBytes+len(entry.unstyled) > c.maxBytes`.
    *   In `markLogged`: if `hash` is already present, return `false`; if `len(c.loggedHashes) >= 256`, clear `c.loggedHashes` before inserting, then insert and return `true`.

#### 7. `internal/mermaid/pipeline.go` (Create)

*   **Type / Scope:** Single-Entry `Render` Orchestrator, Preprocess & Fail-Soft Sentinel Splicer
*   **Proposed Changes:**
    *   Define unexported `maxScannedBlocksPerDoc = 128`, `maxDiagramsPerDoc = 32`, and `docTimeout = 2 * time.Second`, and unexported `splicePlan` (`theme Theme`, `blocks []splicedBlock` where `splicedBlock{sentinel, rendered string}`).
    *   Export `Render(md string, opts Options, cache *Cache, renderFn func(string) (string, error)) (string, error)`:
        *   Call `preprocessed, plan := preprocess(md, opts, cache)`.
        *   Call `rendered, err := renderFn(preprocessed)`; if `err != nil`, return `"", fmt.Errorf("mermaid render: %w", err)` (satisfying `wrapcheck`).
        *   If `plan == nil`, return `rendered, nil`.
        *   Call `spliced, ok := splice(rendered, plan)`; if `ok`, return `spliced, nil`.
        *   On `!ok`, fall back to `out, err := renderFn(md)` (the unmodified original Markdown), returning `"", fmt.Errorf("mermaid render: %w", err)` on error, so sentinel tokens do not leak and callers do not duplicate fallback logic.
    *   Implement unexported `preprocess(md string, opts Options, cache *Cache) (string, *splicePlan)`:
        *   Fast-path pre-scan: run a zero-allocation ASCII case-insensitive substring check (`containsASCIIFold(md, "mermaid")`) before LF-normalizing, splitting lines, or invoking Goldmark; if absent, return `(md, nil)` immediately.
        *   Normalize `\r\n` to `\n` once upfront; return `(md, nil)` if `extractMermaidBlocks(md)` is empty.
        *   Generate a 6-hex-char `crypto/rand` nonce verified absent from `md`; for each substituted block, form `GM<6hex><idx>E` using the dense `len(plan.blocks)` index (`0..31`, strictly `10–11` chars).
        *   Track three document-level budgets across the block loop: scanned blocks (`<= maxScannedBlocksPerDoc = 128`, checked before `checkQuotas`/`detectDiagramType`/hashing), evaluated blocks entering cache/upstream layout (`<= maxDiagramsPerDoc = 32`, counting both success and failure, cache hit and miss), and cumulative elapsed time (`<= docTimeout = 2s`). As soon as any of the three document limits is reached, emit a **single** document-level `Warn` (`stage="quota"`, `err_kind="quota"` for scan/eval caps or `"timeout"` for `docTimeout`, `diagram_type="unknown"`) and immediately `break` out of the loop—leaving all remaining blocks untouched without hashing, negative-caching, or per-block logging.
        *   Define helper `logDedupHash(src string) [32]byte` hashing `src[:min(len(src), maxBytes)]` together with `len(src)` (bounding per-resize CPU work for oversized rejected fences to `O(maxBytes)`).
        *   For each block:
            *   Compute `effectiveWidth := opts.WrapWidth - 4 - xansi.StringWidth(block.ContinuationPrefix)` (where `4` deducts Glamour's default 2-column left + 2-column right document margin; custom stylesheets with wider margins remain safe via `splice`'s `!ok` fallback). If `opts.WrapWidth > 0 && effectiveWidth < len(sentinel)` (using the candidate sentinel for `len(plan.blocks)`), leave block untouched (fail soft) and log once via `cache.markLogged(logDedupHash(block.Source))` with `stage="quota"`, `err_kind="quota"`, `diagram_type="unknown"`.
            *   Run `checkQuotas(block.Source)` (on failure: `stage="quota"`, `err_kind="quota"`, `diagram_type="unknown"`) → `detectDiagramType(block.Source)` (on failure: `stage="gate"`, `err_kind="unsupported"`, returned `diagramType`); increment the document evaluated-block counter here before calling `cache.get(cacheKey{sourceHash: sha256(block.Source), useASCII: useASCII})`.
            *   On cache miss: compute `remainingDocBudget := docTimeout - time.Since(docStart)` and call `renderGuarded(cleanedSrc, useASCII, min(diagramTimeout, remainingDocBudget), cache, key)` (which double-checks `cache` inside `upstreamSem` and handles `maxOutputBytes`, `sanitizeOutput`, empty-output check, and deterministic `cache.put`).
            *   For any failure returned by `cache.get` or `renderGuarded`, derive `stage = "quota"` when `errKind == "quota"` (output-size limit breach) and `stage = "render"` for all other failures (`"timeout"`, `"panic"`, `"render_failed"`).
            *   On success: style via `styleDiagram(unstyled, opts.Theme)`, record replacement (`OpenPrefix + sentinel`, padded with `ContinuationPrefix` blank lines when adjacent lines are non-blank), append to `plan.blocks`, and emit `log.Debug` (`stage="render"`, `diagram_index`, `diagram_type`, `theme`, `cache_hit`, `duration_ms`).
            *   On fail-soft: leave original fence lines untouched and log once via `cache.markLogged(logDedupHash(block.Source))` (`log.Debug` for `errUnsupportedDiagram`, `log.Warn` for all other errors) using closed sets `stage` (`"gate"`, `"quota"`, `"render"`, `"splice"`), `err_kind` (`"unsupported"`, `"quota"`, `"timeout"`, `"panic"`, `"render_failed"`, `"sentinel_missing"`), and allowlisted `diagram_type` (`flowchart`, `graph`, `sequenceDiagram`, `"unsupported"`, or `"unknown"`), never raw diagram source or upstream error text.
        *   Apply line replacements in reverse line order and rejoin lines preserving `hasTrailingNewline`.
    *   Implement unexported `splice(rendered string, plan *splicePlan) (string, bool)`:
        *   Return `(rendered, true)` if `plan == nil || len(plan.blocks) == 0`.
        *   Verify every sentinel in `plan.blocks` matches a line in `rendered` and that the trailing `suffix` after the sentinel contains no printable text (`strings.TrimSpace(xansi.Strip(suffix)) == ""`); if any sentinel is missing, split, or shares a line with printable trailing text, log `Warn` (`stage="splice"`, `err_kind="sentinel_missing"`) and return `("", false)`.
        *   For each matched line: capture the `prefix` before the sentinel, discard the sentinel and its trailing Glamour SGR/padding (already verified to contain no printable text), trim trailing `\n` from `block.rendered`, and split into `diagramLines`. Compute `reset := ""`; set `reset = "\x1b[0m"` **only** when `plan.theme != ThemeASCII && strings.ContainsRune(prefix, '\x1b')`. Emit line 0 as `prefix + reset + diagramLines[0]`, and emit lines `1..N-1` as `contPrefix + reset + diagramLines[i]`, where `contPrefix` walks `prefix` keeping ANSI escape sequences, `' '`, `'│'`, `'|'`, and `'>'` verbatim while replacing every other printable grapheme cluster with spaces matching `xansi.StringWidth`.

#### 8. `internal/mermaid/mermaid_test.go` (Create)

*   **Type / Scope:** Unit, Concurrency & Benchmark Tests
*   **Proposed Changes:**
    *   Cover Goldmark extraction and fast-path pre-scan: `containsASCIIFold` fast path (non-Mermaid documents skip Goldmark, mixed-case `MeRmAiD` enters AST parse), backtick fences, `~~~mermaid`, tab info strings, uppercase `Mermaid`, empty fences, unclosed EOF fences (both LF-terminated and non-LF-terminated), unclosed blockquote-exiting fences, unclosed list-item fences terminated by a following list item (`- next item`) or dedented paragraph, CRLF, list-first-line fences (`- ```mermaid` closed by `   ``` `), tab-indented list markers (`-\t` 4-column CommonMark tab-stop expansion), `>= 4`-column ordered/nested list indents (`10. `), unsupported mixed container fail-soft (` - > ``` ` both closed and unclosed at EOF), blockquote whitespace variance (` > ``` ` closed by ` >``` `), 0–3 space fence indents, 4-backtick meta-fences, and adjacent paragraphs / `---` lines without blank lines.
    *   Cover Phase 1 `flowchart`/`graph` (`TD`, `TB`, `BT`, `LR`, `RL`, lowercase direction matching), header edge cases (`graph; A-->B`, `flowchart TD %% comment`, YAML frontmatter, `%%{init:...}%%`, invalid `flowchart XX`, extra tokens), per-block narrow-width guard, `splice` missing-sentinel and printable-trailing-suffix fallback through `Render` invoking `renderFn(originalMd)`, list-marker continuation alignment, Unicode (`│`) and ASCII (`|`) blockquote prefix preservation, bare C0/C1 control-rune stripping (`\r`, lone `\x1b`, `\x07`), empty/whitespace sanitized output failing soft as `render_failed`, `ThemeDark`/`ThemeLight`/`ThemeASCII` (zero `\x1b` escapes and 7-bit ASCII box/connector glyphs while preserving UTF-8 labels such as `Café` / `日本語`, including blockquoted diagrams), and `ThemeFromPolarity` / `Theme.String()`.
    *   Override `renderDiagramFn` (restoring in `t.Cleanup`, unblocking fake workers via a closed channel, and acquiring/releasing `upstreamSem` before returning so worker `defer` cleanup completes before the next test starts) to cover fault injection, quotas, concurrency, and logging:
        *   **Errors & quotas:** syntax errors, unsupported types (`gantt`, `erDiagram`, `sequenceDiagram` in Phase 1), byte/physical-line/line-length/output limits, `maxScannedBlocksPerDoc = 128` and `maxDiagramsPerDoc = 32` (both repeated cached blocks and syntax-failing blocks) breaking with one warning, and `docTimeout` breaking with one warning.
        *   **Concurrency & lease safety:** timed semaphore serialization, double-checked cache lookup coalescing concurrent cold-cache renders into a single `renderDiagramFn` call, post-acquire expired-deadline check releasing `upstreamSem` without spawning a worker, worker-owned monotonic lease hang fast-fail and reset (plus truncated `remainingDocBudget` not tripping hang), `timeout <= 0` fast-fail, buffered `resCh` non-deadlock on timeout, no negative caching of `errTimeout`, and panic recovery (`errBackendPanic` delivered immediately without waiting for timeout).
        *   **Structured logging:** capture `charmbracelet/log` output to assert closed `stage`/`err_kind`/`diagram_type` (`"unsupported"` for unrecognized headers, `stage="quota"`/`err_kind="timeout"`/`diagram_type="unknown"` for `docTimeout`), `loggedHashes` deduplication + 256-entry overflow reset, and zero raw source leakage.
    *   Verify cache `maxEntries`/`maxBytes` LRU incremental eviction, single oversized entry skip, duplicate-key byte accounting, dark↔light layout cache hit, `go test -race`, and add `BenchmarkRenderFlowchart` (5–40 nodes, calling `mermaid.Render` with a pass-through stub `renderFn` to measure extraction, upstream layout, sanitization/styling, and splicing without Glamour overhead) validating the mean latency `<10ms/op` target.

#### 9. `utils/utils.go` and `utils/utils_test.go` (Modify / Create)

*   **Type / Scope:** Stateless Style Resolution Helper & Unit Tests
*   **Proposed Changes:**
    *   Export `const AutoStyle = "auto"` (shared by `utils`, `main`, and `ui`, satisfying `goconst`).
    *   Add stateless `ResolveStyle(style string, terminalIsDark bool) (effectiveStyle string, styleIsDark bool)` (using `charm.land/glamour/v2/styles` as `styles`):
        *   If `style == AutoStyle`: return `styles.DarkStyle, true` when `terminalIsDark`, else `styles.LightStyle, false`.
        *   Handle all `styles.DefaultStyles` built-ins with zero disk I/O (`"light"` → `false`; `"dark"`, `"dracula"`, `"tokyo-night"`, `"pink"`, `"notty"`, `"ascii"` → `true`), returning `style` unchanged as `effectiveStyle`.
        *   For custom JSON paths: reuse `utils/utils.go`'s existing `ExpandPath` (`expanded := ExpandPath(style)`) and return `expanded` as `effectiveStyle` (so `~/style.json` works in `utils.GlamourStyle`); load via the existing `styleConfigFromFile(expanded)` (returning `charm.land/glamour/v2/ansi.StyleConfig`, with no global file cache), inspect `Document.Color` (foreground text color, or `Document.BackgroundColor` if `Color == nil`), parse with `lipgloss.Color`, reject `lipgloss.NoColor{}` (defaulting to `true`), and set `styleIsDark = (0.2126*r + 0.7152*g + 0.0722*b) >= 0.5` from normalized `c.RGBA()` (light foreground text implies a dark theme; invert to `< 0.5` when inspecting `BackgroundColor`; default to `true` if both fields are `nil` or the file is unreadable).
    *   In `styleConfigFor` (`utils/utils.go:104-117`, the unexported helper called by `utils.GlamourStyle`): replace `lipgloss.HasDarkBackground(os.Stdin, os.Stdout)` in the `isCode == true` `case AutoStyle:` branch (`utils/utils.go:105-110`) with deterministic `style = styles.DarkStyle` (matching `!isCode` at `utils/utils.go:93-95`), making `styleConfigFor` free of live `os.Stdin` queries for all callers; also add `styles.AsciiStyle` to the `isCode` built-in switch (`utils/utils.go:113-114`) so `-s ascii` works on code files.
    *   Create `utils/utils_test.go` covering `ResolveStyle` across `AutoStyle` (`true`/`false`), all built-in styles (including `"notty"`/`"ascii"` with no disk I/O), `~/...` `ExpandPath` return value, `#RRGGBB`, ANSI 256 indices (`"252"`, `"234"`), `BackgroundColor` fallback, `lipgloss.NoColor`, missing files, and `styleConfigFor("ascii", true)`.

#### 10. `go.mod`, `go.sum`, `main.go`, `config_cmd.go`, and `glow_test.go` (Modify)

*   **Type / Scope:** Dependency Tidy, CLI Flag, Config Defaults, Lazy Probe, `--tui` Short-Circuit & Integration Tests
*   **Proposed Changes:**
    *   Run `go mod tidy` after `internal/mermaid` exists so `github.com/yuin/goldmark` is promoted to direct and `mermaid-ascii` stays pinned in `go.mod` / `go.sum`.
    *   In `main.go`:
        *   Add `mermaidEnabled bool`, `--mermaid` bool flag (default `true`, `"render mermaid diagrams as Unicode/ASCII text"`), `viper.BindPFlag("mermaid", ...)`, `viper.SetDefault("mermaid", true)`, and `mermaidEnabled = viper.GetBool("mermaid")` in `validateOptions`.
        *   Add `hasDarkBackgroundCLI` (`sync.OnceValue`) checking `term.IsTerminal` on both `os.Stdin` and `os.Stdout` and `TERM != "" && TERM != "dumb"` before calling `lipgloss.HasDarkBackground(os.Stdin, os.Stdout)` (defaulting to `true`). Call `hasDarkBackgroundCLI()` *only* when `style == utils.AutoStyle` (using `utils.AutoStyle` across `main.go` to satisfy `goconst`).
        *   Add `var runTUIFunc = runTUI` test seam.
        *   Remove the unused `cmd *cobra.Command` parameter from `executeCLI(src *source, w io.Writer) error` and `executeArg(arg string, w io.Writer) error`, and rename `cmd` to `_` in `execute(_ *cobra.Command, args []string) error` (`main.go:236`) to satisfy `unparam`/`revive`.
        *   In `executeCLI`:
            *   Compute `isCode := !utils.IsMarkdownFile(src.URL)` *before* stripping frontmatter (`main.go:293`), and evaluate `if tui` before Glamour setup.
            *   In the `if tui` branch, pass unmodified `string(b)` to `runTUIFunc`, applying `utils.WrapCodeBlock(string(b), filepath.Ext(src.URL))` only when `isCode && isURL(src.URL)` (where `path` is cleared to `""` so `runTUI` cannot infer code language from filename; local code files are wrapped inside `ui/pager.go`).
            *   In the CLI path, apply `utils.RemoveFrontmatter(b)` only when `!isCode` (preserving leading `---` YAML documents).
            *   Because `validateOptions` already resolves `pager` and `tui` from Viper (flags + env + `glow.yml`), update `useImages` and `case pager:` to check those booleans (`!pager && !tui`, `pager`) rather than redundant `cmd.Flags().Changed(...)` calls.
        *   Resolve `effectiveStyle, styleIsDark := utils.ResolveStyle(style, terminalIsDark)` and pass `effectiveStyle` to `utils.GlamourStyle(effectiveStyle, isCode)`. Compute `wrapWidth := int(width) //nolint:gosec` once and reuse it for both `glamour.WithWordWrap(wrapWidth)` and `mermaid.Options{WrapWidth: wrapWidth}`. Build `renderFn := func(md string) (string, error)` constructing a fresh `glamour.NewTermRenderer(options...)` and calling `r.Render(md)`; when `mermaidEnabled && !isCode`, call `out, err = mermaid.Render(content, mermaid.Options{Theme: mermaid.ThemeFromPolarity(effectiveStyle, styleIsDark), WrapWidth: wrapWidth}, nil, renderFn)`, else call `out, err = renderFn(content)`, before `utils.ApplyTextSizing`.
        *   In `runTUI`: set `cfg.Mermaid = viper.GetBool("mermaid")`.
    *   In `config_cmd.go`: append `# render mermaid diagrams as Unicode/ASCII text` and `mermaid: true` to `defaultConfig`.
    *   In `glow_test.go`: save/restore `main.go` package globals via `t.Cleanup` (without `t.Parallel()`) and test `executeCLI` across `--mermaid=true` (`dark`, `light`, `notty` zero-ANSI 7-bit ASCII), `--mermaid=false`, `--images=false` independence, fail-soft fallback, sentinel-split re-render fallback, and `--tui` short-circuit (via `runTUIFunc` stub) including remote code URL wrapping.

#### 11. `ui/config.go`, `ui/ui.go`, `ui/pager.go`, `ui/pager_test.go`, and `ui/ui_test.go` (Modify)

*   **Type / Scope:** TUI Config, Unified `renderSeq`, View-Time Horizontal Scroll, Sticky Line Numbers & Tests
*   **Proposed Changes:**
    *   In `ui/config.go`: add `Mermaid bool` (`env:"GLOW_MERMAID" envDefault:"true"`).
    *   In `ui/ui.go`:
        *   Add `isDark bool` (default `true`) to `commonModel`.
        *   In `newModel` (`ui/ui.go:198`): store raw `body` in `m.pager.currentDocument.Body` (do not strip frontmatter on load so `.yaml` code files remain intact and `c` copies unmodified Markdown including frontmatter).
        *   In `model.Init()` (`ui/ui.go:218`): strip frontmatter conditionally when `utils.IsMarkdownFile(m.pager.currentDocument.Note)` (matching `renderCurrentDocument()`) and pass `m.common.isDark` and `m.pager.renderSeq` (`0`) into `renderWithGlamour(m.pager, body, m.common.isDark, m.pager.renderSeq)`. Do **not** increment `renderSeq` in value-receiver `model.Init()` (mutations on a value receiver do not persist to the live `model`, which would cause the initial `contentRenderedMsg` to arrive with `renderSeq == 1` while `m.pager.renderSeq` remains `0` and be dropped).
        *   In `case tea.BackgroundColorMsg`: update `m.common.isDark`, `m.common.styles`, and `m.stash.stylePaginators`; if `m.common.cfg.GlamourStyle == utils.AutoStyle` and `isDark` changed while `m.pager.hasDocument()`, dispatch `m.pager.renderCurrentDocument()`.
        *   In `case tea.WindowSizeMsg`: after updating `m.pager.setSize(msg.Width, msg.Height)`, if `m.state == stateShowStash && m.stash.viewState == stashStateLoadingDocument && m.pager.hasDocument()`, dispatch `m.pager.renderCurrentDocument()` so a resize during document load (including 0-byte files) does not stall on `"Loading document..."`.
        *   Route `fetchedMarkdownMsg` (Glow's internal message emitted when a document finishes loading) and `uv.KittyGraphicsEvent` through `m.pager.renderCurrentDocument()` (after `m.pager.setDocument(*msg)` in `fetchedMarkdownMsg`).
        *   Guard `case contentRenderedMsg: m.state = stateShowDocument` with `if msg.width == m.pager.viewport.Width() && msg.renderSeq == m.pager.renderSeq`.
        *   In `case tea.KeyPressMsg`: split `"left", "h"` from `"delete"`; in `stateShowDocument`, unload on `"left"`/`"h"` only when `m.pager.xOffset == 0`, otherwise forward to `m.pager.update(msg)`. Keep `"esc"` and `"delete"` unloading unconditionally.
    *   In `ui/pager.go`:
        *   Define `const horizontalScrollStep = 6`.
        *   Unify `remoteImagesPass` into a single monotonic `renderSeq int` on `pagerModel` (removing `remoteImagesPass` so pass 1 `contentRenderedMsg.renderSeq` and pass 2 `remoteImagesLoadedMsg.token` share one generation counter; update `ui/ui_test.go:427,436`). Add `mermaidCache *mermaid.Cache`, `xOffset int`, `rawLines []string`, `protectedLines map[int]bool`, and `maxNonProtectedWidth int` to `pagerModel`. Initialize `mermaidCache: mermaid.NewCache()` and `vp.SetHorizontalStep(0)` in `newPagerModel` (keeping `viewport.XOffset` fixed at `0`).
        *   Add `renderSeq int` to `contentRenderedMsg` and `func (m pagerModel) hasDocument() bool` (`m.currentDocument.localPath != "" || m.currentDocument.Body != ""`). Implement `func (m *pagerModel) startRender(md string) tea.Cmd` incrementing `m.renderSeq++`, clearing `m.remoteImagesLoading = false` and `m.pendingContent = ""`, snapshotting `isDark := m.common.isDark`, and invoking `renderWithGlamour(*m, md, isDark, m.renderSeq)`, plus shared helper `func (m *pagerModel) renderCurrentDocument() tea.Cmd` that strips frontmatter via `utils.RemoveFrontmatter` *only* when `utils.IsMarkdownFile(m.currentDocument.Note)` (preserving YAML code files and keeping `m.currentDocument.Body` immutable for `c` copy) and calls `m.startRender(body)`.
        *   In `case tea.WindowSizeMsg`: evaluate the mutating call before returning (`cmd := m.renderCurrentDocument(); return m, cmd`) so Go does not evaluate value-receiver `m` before `m.renderCurrentDocument()` mutates `m.renderSeq` / `m.remoteImagesLoading` / `m.pendingContent`.
        *   In `case contentRenderedMsg`: drop when `msg.width != m.viewport.Width() || msg.renderSeq != m.renderSeq`; when `msg.remoteImagesPending`, set `m.remoteImagesLoading = true` and keep batching `m.remoteSpinner.Tick` alongside `loadRemoteImagesCmd(m, msg.body, m.renderSeq, m.common.isDark)`. In `case remoteImagesLoadedMsg`: drop when `!m.remoteImagesLoading || msg.token != m.renderSeq`.
        *   In `showContent` (which batches unseen Kitty graphics sequences into `raw` for `tea.Raw`): when `raw.Len() == 0`, clear `m.pendingContent = ""` before calling `m.setContent(content)` so a delayed `tea.RawMsg` from an earlier pass cannot overwrite newer content.
        *   Use exact lint-clean signatures (avoiding unused parameters under `unparam`/`revive`):
            *   `renderWithGlamour(m pagerModel, md string, isDark bool, renderSeq int) tea.Cmd` (updating `ui/ui.go:218`, and updating `ui/ui_test.go:773` to pass `m.renderSeq`—i.e., `renderWithGlamour(m, body, true, m.renderSeq)`—so post-resize `ui/ui_test.go:808` is not dropped as stale)
            *   `renderContent(m pagerModel, md string, remote, pending, isDark bool, renderSeq int) tea.Cmd`
            *   `loadRemoteImagesCmd(m pagerModel, md string, token int, isDark bool) tea.Cmd`
            *   `glamourRender(m pagerModel, markdown string, loadRemoteImages, isDark bool) (string, []string, error)` (updating `ui/pager_test.go:25` and `ui/ui_test.go:312,322,713`)
        *   In `glamourRender`:
            *   Resolve `effectiveStyle, styleIsDark := utils.ResolveStyle(m.common.cfg.GlamourStyle, isDark)` and pass `effectiveStyle` to `utils.GlamourStyle(effectiveStyle, isCode)`.
            *   Remove the existing `lineNumberWidth` (`4`) subtraction inside `if images && !isCode`, and perform a single `if !isCode && m.common.cfg.ShowLineNumbers && width > 0 { width = max(0, width-lineNumberWidth) }` *after* the `if images && !isCode` `width == 0` fallback (which sizes images to `m.viewport.Width()` when wrap width is unset) by updating `options[1]` (`glamour.WithWordWrap(width)`). Code files (`isCode`) intentionally keep `width = 0` (no word-wrapping).
            *   Remove `trunc` (the existing `lipgloss.MaxWidth` helper that hard-truncates lines) and baked-in line numbers.
            *   Build a `renderFn := func(md string) (string, error)` closure that constructs a fresh `glamour.NewTermRenderer(options...)` per call, runs `r.Render(md)`, and stores `graphics = r.GraphicsCommands()` from the executed render (so a rare `!ok` fallback never appends duplicate entries to `r.GraphicsCommands()`).
            *   When `m.common.cfg.Mermaid && !isCode`, call `out, err = mermaid.Render(markdown, mermaid.Options{Theme: mermaid.ThemeFromPolarity(effectiveStyle, styleIsDark), WrapWidth: width}, m.mermaidCache, renderFn)` on the local `markdown` copy (never mutating `m.currentDocument.Body`), else call `out, err = renderFn(markdown)`. Preserve the existing post-processing branch (`ui/pager.go:712-716`): `if isCode { out = strings.TrimSpace(out) } else { out = utils.ApplyTextSizing(out) }`.
        *   Implement `hasLineNumbers() bool` (`!utils.IsMarkdownFile(m.currentDocument.Note) || m.common.cfg.ShowLineNumbers`, where `Note` holds the document filename) and `contentWidth() int` (`gutter := 0; if m.hasLineNumbers() { gutter = lineNumberWidth }; return max(0, m.viewport.Width()-gutter)`) plus `clampXOffset()` (`m.xOffset = max(0, min(m.xOffset, max(0, m.maxNonProtectedWidth-m.contentWidth())))`).
        *   In `setContent(s string)`: normalize `\r\n` to `\n`, split `m.rawLines`, and normalize empty content (`s == ""` or `len(m.rawLines) == 1 && xansi.StringWidth(m.rawLines[0]) == 0 && !isProtectedLine(m.rawLines[0])`, where `isProtectedLine` checks `kitty.Placeholder` from `github.com/charmbracelet/x/ansi/kitty` or `\x1b]66;`) to `m.rawLines = nil` so `m.rawLines` matches `viewport.SetContentLines` without erasing single-line OSC 66 content. Call `m.viewport.SetContentLines(m.rawLines)` **once** (preserving `m.viewport.GetContent()` for existing tests and keeping `viewport`'s vertical scroll/mouse handling), record indices where `isProtectedLine(line)` is true in `m.protectedLines`, compute `m.maxNonProtectedWidth` over non-protected lines via `xansi.StringWidth`, and call `m.clampXOffset()`.
        *   In `pagerModel.update`: handle `"right"`, `"l"` (`m.xOffset += horizontalScrollStep`, `m.clampXOffset()`) and `"left"`, `"h"` (`m.xOffset = max(0, m.xOffset-horizontalScrollStep)`, `m.clampXOffset()`) in `O(1)`; call `m.clampXOffset()` in `setSize`.
        *   In `pagerModel.View()`:
            *   When `m.viewport.Width() > 0 && m.viewport.Height() > 0`, render only the visible window `start := max(0, min(m.viewport.YOffset(), len(m.rawLines)))`, `end := min(start+m.viewport.Height(), len(m.rawLines))` (work proportional to viewport height rather than total document lines, `O(viewport height × line width)`).
            *   For each visible row `i`, prepend `m.common.styles.lineNumberStyle(fmt.Sprintf("%*d", lineNumberWidth, i+1))` when `m.hasLineNumbers()`, emit `m.rawLines[i]` verbatim when `m.protectedLines[i]` (never routed through `viewport.visibleLines()`'s `ansi.Cut`), else emit `xansi.Cut(m.rawLines[i], m.xOffset, m.xOffset+m.contentWidth())`; pad remaining rows up to `m.viewport.Height()` with empty lines.
            *   Before sizing (`Width() <= 0 || Height() <= 0`), emit `""` so `pagerModel.View()`'s existing pre-resize newline gap-fill at `ui/pager.go:429` (which pads blank lines so the status bar stays anchored at the bottom) handles it identically.
        *   In `unload()`: call `m.unwatchFile()` **before** clearing `m.currentDocument = markdown{}` (so `m.localDir()` removes the active `fsnotify` watch cleanly); clear `m.pendingContent = ""`, increment `m.renderSeq++`, reset `m.remoteImagesLoading = false`, `m.xOffset = 0`, `m.rawLines = nil`, `m.protectedLines = nil`, `m.maxNonProtectedWidth = 0`, and call `m.viewport.SetContent("")`. In `setDocument()` on file switch, reset `m.xOffset = 0`, `m.rawLines = nil`, `m.protectedLines = nil`, `m.maxNonProtectedWidth = 0`, and `m.viewport.SetYOffset(0)` (keeping session-scoped `m.mermaidCache` intact).
        *   In `helpView()`: `ui/pager.go`'s existing two-column layout hardcodes 6 rows while `col1` already has 7 entries (dropping `col1[6] = "q       quit"`); add `\n` after `col1[5]` and append a 7th row displaying `h/l ←/→  pan left/right` alongside `col1[6]`.
    *   In `ui/pager_test.go` and `ui/ui_test.go`:
        *   `utils.TextSizingEnabled()` caches permanently via `sync.OnceValue` (`TestGlamourRenderTextSizing` locks it to `true` for the `ui` test binary); use fixtures without H1–H3 headings where testing non-OSC-66 rendering, and add explicit tests for OSC-66-heading + wide-diagram co-existence.
        *   Add tests (inspecting `m.View()` for horizontal slicing and gutter output):
            *   **Polarity & render lifecycle:** dark/light/`BackgroundColorMsg` re-render (including YAML code-file frontmatter preservation on direct open and polarity change), unified `renderSeq` staleness drop, `WindowSizeMsg` during `stashStateLoadingDocument` (including 0-byte files), `WindowSizeMsg` frontmatter stripping, and `unload()` invalidation (`fsnotify` unwatch order and `pendingContent` clearing).
            *   **Horizontal pan & protected lines:** empty-document zero line numbers, single-line OSC 66 preservation in `setContent`, wide diagram horizontal pan (all 140 columns reachable with `-l`, `left`/`h` stays in document while `xOffset > 0`, unloads at `xOffset == 0`, `esc` resets `xOffset`), and protected Kitty/OSC 66 lines remaining anchored at column 0 while diagrams pan beneath them.
            *   **Immutability, cache & concurrency:** `c` copy immutability, session cache reuse across resizes/re-opens, and `go test -race`.

#### Phase 1 Checkpoint

*   `CGO_ENABLED=0 go build ./... && go test -race ./... && golangci-lint run && go test -bench=BenchmarkRenderFlowchart ./internal/mermaid/...` passes with >= 85% coverage in `internal/mermaid`.

### Phase 2: `sequenceDiagram` Enablement & Final Documentation

**Goal:** Enable `sequenceDiagram` in `internal/mermaid`, expand CLI/unit test coverage, and update user docs and package contract READMEs.

#### 12. `internal/mermaid/adapter.go`, `internal/mermaid/mermaid_test.go`, and `glow_test.go` (Modify)

*   **Type / Scope:** Phase 2 Diagram Enablement & Tests
*   **Proposed Changes:**
    *   Accept `sequenceDiagram` (`len(tokens) == 1`) in `detectDiagramType` in `internal/mermaid/adapter.go`.
    *   Expand `internal/mermaid/mermaid_test.go` and `glow_test.go` with `sequenceDiagram` fixtures (participants, aliases, solid/dotted arrows, self-messages, `loop`/`alt`/`opt`, `autonumber`, dark/light/`notty` 7-bit ASCII, extra-token rejection, and quota/fail-soft tests).

#### 13. `README.md`, `ui/README.md`, `utils/README.md`, and `internal/mermaid/README.md` (Modify / Create)

*   **Type / Scope:** User Documentation & Package Interface Contracts
*   **Proposed Changes:**
    *   `README.md` (Modify): add `### Mermaid Diagrams` under `## The CLI` documenting v1 supported diagram types, `--mermaid`, `mermaid` in `glow.yml` (updating the example config at `README.md:226-249`), and `GLOW_MERMAID`; update `## Local Interface & Invariants` and `## Global Invariants` (including restricting `utils.RemoveFrontmatter` to Markdown files so `.yaml` code files and `c` copy preserve raw source), `## Subdirectories & System Boundaries` (linking `./internal/mermaid/README.md`), and `## Global Side Effects` (noting zero `logrus` global mutation with `internal/mermaid/engine/`).
    *   `ui/README.md` (Modify): update `Config.Mermaid`, conditional Markdown-only `RemoveFrontmatter` (keeping `currentDocument.Body` raw on load), view-time horizontal scroll (`left`/`h`, sticky line-number gutter, protected Kitty/OSC 66 column-0 anchoring), race-free `BackgroundColorMsg` / unified `renderSeq` lifecycle, and session-scoped `mermaidCache`.
    *   `utils/README.md` (Modify): document `AutoStyle` and `ResolveStyle`, and update the `style == "auto"` invariant and `HasDarkBackground` side-effect notes (reflecting removal of `lipgloss.HasDarkBackground` from `styleConfigFor`).
    *   `internal/mermaid/README.md` (Create): author the package contract README (Overview, Interface, Invariants, Side Effects, Verification) for `internal/mermaid`.

#### Phase 2 Checkpoint

*   `CGO_ENABLED=0 go build ./... && go test -race ./... && golangci-lint run` passes with >= 85% coverage in `internal/mermaid`.

### Verification Plan

*   **Compilation/Build:** `CGO_ENABLED=0 go build ./...`
*   **Unit & Concurrency Tests:** `go test -race ./...`
*   **Benchmarks:** `go test -bench=BenchmarkRenderFlowchart ./internal/mermaid/...` (validating mean latency `<10ms/op` for 5–40 node diagrams calling `mermaid.Render` with a pass-through stub `renderFn`)
*   **Static Analysis & Linting:** `golangci-lint run` (enforcing `.golangci.yml` v2)
*   **Test Coverage Requirement:** `go test -coverprofile=coverage.out ./internal/mermaid/...` targeting >= 85% statement coverage across extraction, gating, quotas, caching, theme styling, and splicing.
*   **E2E/Integration (Manual Smoke Checks):**
    1. `glow README.md` in dark and light terminals (`--style=auto`) verifying prose and diagram polarity match.
    2. `glow doc.md | cat` verifying monochrome 7-bit ASCII box/connector glyphs with zero ANSI codes (and UTF-8 labels intact).
    3. `glow --mermaid=false doc.md` verifying untouched fenced `mermaid` code block while `--images` stays independent.
    4. `glow -t -l wide_flowchart.md` in TUI verifying all 140 columns reachable via `right`/`l`, sticky line numbers, context-aware `left`/`h`, `esc` returning to the stash, and `c` copy of raw Markdown.
    5. A README containing an OSC 66 section heading and/or Kitty image logo alongside a wide Mermaid diagram verifying protected lines stay anchored at column 0 while the wide diagram pans horizontally beneath them.

--------------------------------------------------------------------------------

*Drafted with EGM*
