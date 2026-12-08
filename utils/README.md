# utils

## Overview

The `utils` package provides shared terminal capability detection, markdown preprocessing, Glamour stylesheet loading, Kitty graphics / Sixel protocol detection, and Kitty OSC 66 text-sizing post-processing used by both the CLI (`main`) and the interactive TUI (`ui`).

## Interface

- `RemoveFrontmatter(content []byte) []byte` — strips leading YAML frontmatter delimited by `---` lines starting at byte offset 0 `[utils.go:RemoveFrontmatter]`.
- `ExpandPath(path string) string` — expands leading `~` via `homedir.Expand` and environment variables via `os.ExpandEnv` `[utils.go:ExpandPath]`.
- `WrapCodeBlock(s, language string) string` — wraps `s` in a fenced markdown code block tagged with `language` `[utils.go:WrapCodeBlock]`.
- `IsMarkdownFile(filename string) bool` — reports whether `filename` has no extension or matches a case-insensitive markdown extension (`.md`, `.mdown`, `.mkdn`, `.mkd`, `.markdown`) `[utils.go:IsMarkdownFile]`.
- `AutoStyle` — exported constant `"auto"` selecting automatic dark/light stylesheet resolution `[utils.go:AutoStyle]`.
- `ResolveStyle(style string, terminalIsDark bool) (effectiveStyle string, styleIsDark bool)` — deterministically expands `~`/env paths and resolves `"auto"` or built-in/custom JSON stylesheets to an effective Glamour style name/path and boolean dark polarity without querying any TTY `[utils.go:ResolveStyle]`.
- `GlamourStyle(style string, isCode bool) glamour.TermRendererOption` — resolves a built-in (including `styles.AsciiStyle` via `styles.DefaultStyles`) or JSON-file Glamour style, zeroes code-block margins when `isCode` is true, and attaches heading size markers when `!isCode && TextSizingEnabled()` `[utils.go:GlamourStyle]`.
- `SupportsHyperlinks(env []string) bool` — reports whether a `KEY=VALUE` environment slice indicates OSC 8 hyperlink support `[utils.go:SupportsHyperlinks]`.
- `ImageProtocolEnv`, `ImageProtocolAuto`, `ImageProtocolKitty`, `ImageProtocolSixel`, `ImageProtocolNone` — exported constants (`"GLOW_IMAGE_PROTOCOL"`, `"auto"`, `"kitty"`, `"sixel"`, `"none"`) governing terminal image protocol selection `[graphics.go:ImageProtocolEnv]`.
- `DetectImageProtocol() ansi.ImageProtocol` — detects terminal image protocol from `GLOW_IMAGE_PROTOCOL`, known terminal environment variables, or a live Kitty + DA1 terminal query `[graphics.go:DetectImageProtocol]`.
- `GraphicsQuery() string` — returns the Kitty 1x1 direct RGB graphics query (`i=31`) concatenated with the Primary Device Attributes (`DA1`) request `[graphics.go:GraphicsQuery]`.
- `KittyGraphicsOK(optionsID int, payload []byte) bool` — reports whether a Kitty graphics response matches query ID `31` with payload prefix `"OK"` `[graphics.go:KittyGraphicsOK]`.
- `FileBaseURL(path string) string` — returns a trailing-slash `file://` URL for the directory containing `path` `[graphics.go:FileBaseURL]`.
- `TextSizingEnabled() bool` — reports whether Kitty OSC 66 text sizing is enabled, auto-detecting at most once per process via `sync.OnceValue` `[textsize.go:TextSizingEnabled]`.
- `AddHeadingSizeMarkers(cfg *ansi.StyleConfig)` — mutates `cfg.H1`, `cfg.H2`, and `cfg.H3` in place to wrap headings without `BackgroundColor` in private OSC 6666 markers and clear leading `#` prefixes `[textsize.go:AddHeadingSizeMarkers]`.
- `ApplyTextSizing(s string) string` — converts OSC 6666 heading markers into Kitty OSC 66 text-sizing sequences (levels 1–3) while leaving ANSI escape sequences unscaled `[textsize.go:ApplyTextSizing]`.

## Invariants

- YAML frontmatter is stripped only when `yamlPattern` matches at least twice and the first match starts at byte offset 0 `[utils.go:RemoveFrontmatter]`, `[utils.go:detectFrontmatter]`.
- Files with no extension (`filepath.Ext == ""`) are always classified as markdown; otherwise extensions are matched case-insensitively against `.md`, `.mdown`, `.mkdn`, `.mkd`, and `.markdown` `[utils.go:IsMarkdownFile]`, `[utils.go:markdownExtensions]`.
- `styleConfigFor` is stateless with respect to terminal probing (`style == AutoStyle` resolves deterministically to `styles.DarkStyle` for both Markdown and code files); when `isCode` is true, `styles.TokyoNightStyle` maps to `styles.DraculaStyle` and built-in styles have `CodeBlock.Margin` set to `0` `[utils.go:styleConfigFor]`.
- `SupportsHyperlinks` explicitly rejects `TERM_PROGRAM=Apple_Terminal` before evaluating positive matches and inspects only the caller-provided `env` slice `[utils.go:SupportsHyperlinks]`.
- `DetectImageProtocol` honors explicit `GLOW_IMAGE_PROTOCOL` overrides (`kitty`, `sixel`, `none`) before TTY checks; otherwise a non-TTY `os.Stdout` yields `ImageProtocolNone` and a non-TTY `os.Stdin` skips live probing `[graphics.go:DetectImageProtocol]`.
- The Kitty graphics query ID is fixed at `kittyQueryID = 31`, and Kitty takes precedence over Sixel when both capabilities appear in query responses `[graphics.go:kittyQueryID]`, `[graphics.go:KittyGraphicsOK]`, `[graphics.go:parseQueryResponse]`.
- Live terminal queries terminate as soon as a DA1 response (`ESC [ ? ... c`) arrives or return empty after `queryTimeout` (150ms) `[graphics.go:queryTimeout]`, `[graphics.go:queryTerminal]`, `[graphics.go:hasDA1Response]`.
- `FileBaseURL` always produces a `file://` URL ending in `/`; Windows drive paths (`[a-zA-Z]:[/\]`) bypass `filepath.Abs` and are prefixed with `/` `[graphics.go:FileBaseURL]`, `[graphics.go:isWindowsDrivePath]`.
- `TextSizingEnabled` caches `detectTextSizing` via `sync.OnceValue` so probing runs at most once per process; `GLOW_TEXT_SIZING` boolean overrides (`0`/`false`/`off`/`no` and `1`/`true`/`on`/`yes`) short-circuit TTY and terminal probing `[textsize.go:textSizingEnabled]`, `[textsize.go:TextSizingEnabled]`, `[textsize.go:detectTextSizing]`.
- `probeTextSizing` reports `(after-before == 2, true)` when both CPR responses (`\x1b[<row>;<col>R`) arrive within 800ms, `(false, true)` if only the first arrives, and `(false, false)` on setup/write/first-read failure so `detectTextSizing` can fall back to Kitty environment checks `[textsize.go:probeTextSizing]`, `[textsize.go:detectTextSizing]`.
- `AddHeadingSizeMarkers` marks only `H1`, `H2`, and `H3` blocks where `BackgroundColor == nil`; `ApplyTextSizing` scales levels 1 (`s=3`, 3 rows), 2 (`s=2`, 2 rows), and 3 (`s=2:n=3:d=4:w=<w>`, 2 rows) and drops other single-digit marker levels `[textsize.go:AddHeadingSizeMarkers]`, `[textsize.go:ApplyTextSizing]`, `[textsize.go:headingRows]`, `[textsize.go:writeSizedSpan]`.
- `sizedChunk` strips control runes (`< 0x20` and `0x7f`–`0x9f`); `osc66Chunks` splits on grapheme cluster boundaries keeping multi-cluster payloads `<= osc66MaxPayload` (4000 bytes), and `osc66TightChunks` batches graphemes up to display width 4 with `w = (width*3+3)/4` `[textsize.go:sizedChunk]`, `[textsize.go:osc66Chunks]`, `[textsize.go:osc66TightChunks]`, `[textsize.go:osc66MaxPayload]`.
- `writeSizedLine` preserves ANSI escape sequences, continuation-line leading whitespace, and trailing whitespace unscaled outside OSC 66 payloads `[textsize.go:writeSizedLine]`, `[textsize.go:scanEscape]`.

## Side Effects

- Reads user home directory and process environment variables via `homedir.Expand` and `os.ExpandEnv` `[utils.go:ExpandPath]`.
- Reads JSON stylesheet files from disk via `os.ReadFile` when `style` is not a built-in style name `[utils.go:styleConfigFromFile]`, `[utils.go:ResolveStyle]`, `[utils.go:GlamourStyle]`.
- Reads environment variables (`GLOW_IMAGE_PROTOCOL`, `KITTY_WINDOW_ID`, `TERM`, `GHOSTTY_RESOURCES_DIR`, `TERM_PROGRAM`) `[graphics.go:DetectImageProtocol]`, `[graphics.go:protocolFromEnvironment]`.
- Checks TTY state on `os.Stdout`/`os.Stdin`, temporarily places `os.Stdin` into raw mode via `term.MakeRaw` (restored via `defer term.Restore`), writes Kitty + DA1 escape sequences to `os.Stdout`, and spawns a goroutine reading `os.Stdin` `[graphics.go:DetectImageProtocol]`, `[graphics.go:queryTerminal]`.
- Queries the process working directory via `filepath.Abs` for relative non-Windows-drive paths `[graphics.go:FileBaseURL]`.
- Mutates package-level `sync.OnceValue` cache (`textSizingEnabled`) on first call `[textsize.go:textSizingEnabled]`, `[textsize.go:TextSizingEnabled]`.
- Reads environment variables (`GLOW_TEXT_SIZING`, `TERM`, `KITTY_WINDOW_ID`, `TERM_PROGRAM`) and checks `os.Stdout` TTY status `[textsize.go:detectTextSizing]`.
- Opens `/dev/tty` (`O_RDWR`), puts it into raw mode via `term.MakeRaw` (restored via `defer term.Restore`), writes CPR + OSC 66 probe sequences to `/dev/tty`, starts an 800ms cancellation timer, and reads responses via `cancelreader` `[textsize.go:probeTextSizing]`.
- Mutates caller-provided `*ansi.StyleConfig` (`H1`, `H2`, `H3` `Prefix`/`Suffix`) in place `[textsize.go:AddHeadingSizeMarkers]`.
- Configures `*glamour.TermRenderer` via `glamour.WithStyles` and invokes `TextSizingEnabled()` (which may trigger `/dev/tty` probing and cache mutation) when `!isCode` `[utils.go:GlamourStyle]`.

## Verification

- Run: `go test ./...`
