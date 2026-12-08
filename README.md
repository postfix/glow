# Glow

Render markdown on the CLI, with _pizzazz_!

<p align="center">
    <img src="https://stuff.charm.sh/glow/glow-banner-github.gif" alt="Glow Logo">
    <a href="https://github.com/charmbracelet/glow/releases"><img src="https://img.shields.io/github/release/charmbracelet/glow.svg" alt="Latest Release"></a>
    <a href="https://pkg.go.dev/github.com/charmbracelet/glow?tab=doc"><img src="https://godoc.org/github.com/golang/gddo?status.svg" alt="GoDoc"></a>
    <a href="https://github.com/charmbracelet/glow/actions"><img src="https://github.com/charmbracelet/glow/workflows/build/badge.svg" alt="Build Status"></a>
    <a href="https://goreportcard.com/report/github.com/charmbracelet/glow"><img src="https://goreportcard.com/badge/charmbracelet/glow" alt="Go ReportCard"></a>
</p>

<p align="center">
    <img src="https://github.com/user-attachments/assets/c2246366-f84b-4847-b431-32a61ca07b74" width="800" alt="Glow UI Demo">
</p>

## What is it?

Glow is a terminal based markdown reader designed from the ground up to bring
out the beauty—and power—of the CLI.

Use it to discover markdown files, read documentation directly on the command
line. Glow will find local markdown files in subdirectories or a local
Git repository.

## Installation

### Package Manager

```bash
# macOS or Linux
brew install glow
```

```bash
# macOS (with MacPorts)
sudo port install glow
```

```bash
# Arch Linux (btw)
pacman -S glow
```

```bash
# Void Linux
xbps-install -S glow
```

```bash
# Nix shell
nix-shell -p glow --command glow
```

```bash
# FreeBSD
pkg install glow
```

```bash
# Solus
eopkg install glow
```

```bash
# Windows (with Chocolatey, Scoop, or Winget)
choco install glow
scoop install glow
winget install charmbracelet.glow
```

```bash
# Android (with termux)
pkg install glow
```

```bash
# Ubuntu (Snapcraft)
sudo snap install glow
```

```bash
# Debian/Ubuntu
sudo mkdir -p /etc/apt/keyrings
curl -fsSL https://repo.charm.sh/apt/gpg.key | sudo gpg --dearmor -o /etc/apt/keyrings/charm.gpg
echo "deb [signed-by=/etc/apt/keyrings/charm.gpg] https://repo.charm.sh/apt/ * *" | sudo tee /etc/apt/sources.list.d/charm.list
sudo apt update && sudo apt install glow
```

```bash
# Fedora/RHEL
echo '[charm]
name=Charm
baseurl=https://repo.charm.sh/yum/
enabled=1
gpgcheck=1
gpgkey=https://repo.charm.sh/yum/gpg.key' | sudo tee /etc/yum.repos.d/charm.repo
sudo yum install glow
```

Or download a binary from the [releases][releases] page. MacOS, Linux, Windows,
FreeBSD and OpenBSD binaries are available, as well as Debian, RPM, and Alpine
packages. ARM builds are also available for macOS, Linux, FreeBSD and OpenBSD.

### Go

Or just install it with `go`:

```bash
go install charm.land/glow/v3@latest
```

### Build (requires Go 1.21+)

```bash
git clone https://github.com/charmbracelet/glow.git
cd glow
go build
```

[releases]: https://github.com/charmbracelet/glow/releases

## The TUI

Simply run `glow` without arguments to start the textual user interface and
browse local. Glow will find local markdown files in the
current directory and below or, if you’re in a Git repository, Glow will search
the repo.

Markdown files can be read with Glow's high-performance pager. Most of the
keystrokes you know from `less` are the same, but you can press `?` to list
the hotkeys.

## The CLI

In addition to a TUI, Glow has a CLI for working with Markdown. To format a
document use a markdown source as the primary argument:

```bash
# Read from file
glow README.md

# Read from stdin
echo "[Glow](https://github.com/charmbracelet/glow)" | glow -

# Fetch README from GitHub / GitLab
glow github.com/charmbracelet/glow

# Fetch markdown from HTTP
glow https://host.tld/file.md
```

### Word Wrapping

The `-w` flag lets you set a maximum width at which the output will be wrapped:

```bash
glow -w 60
```

### Paging

CLI output can be displayed in your preferred pager with the `-p` flag. This defaults
to the ANSI-aware `less -r` if `$PAGER` is not explicitly set.

### Images

If your terminal supports the kitty graphics protocol (e.g. kitty, Ghostty,
WezTerm) or sixel, images in the document are rendered right in the terminal:

```bash
glow README.md
```

Support is detected automatically, both in the CLI and in the TUI pager, where
images scroll with the text. Images can be turned off with the `--images=false`
flag, or forced with the `GLOW_IMAGE_PROTOCOL` environment variable (`auto`,
`kitty`, `sixel`, or `none`).

Large images are automatically downscaled to what the terminal can actually
display before being transmitted, so even huge photos render quickly. Their
size can also be limited with `--image-max-rows` (default 20 terminal rows, 0
for no limit), or the `imageMaxRows` config key.

Images referenced by an `http(s)` URL are not loaded by default: fetching them
would reveal your IP address to the image's host, much like a tracking pixel
would. Instead, the URL is rendered as a link followed by a note saying the
image wasn't loaded. Set `loadRemoteImages: true` in your config (or
`GLOW_LOAD_REMOTE_IMAGES=true`) to fetch and render them. In the TUI the
document's text appears right away, and a spinner in the status bar spins while
the remote images are being fetched.

### Mermaid Diagrams

Glow renders fenced `flowchart`, `graph` (`TD`/`TB`/`BT`/`LR`/`RL`), and
`sequenceDiagram` blocks offline in pure Go as styled Unicode box-art (or
7-bit ASCII when `-s ascii` / `-s notty` is used). Oversized, unsupported, or
malformed diagrams fail soft back to the original fenced Markdown block. Pass
`--mermaid=false` (or set `mermaid: false` / `GLOW_MERMAID=false`) to keep raw
```` ```mermaid ```` blocks untouched. In the TUI pager, wide diagrams can be
panned horizontally with `right`/`l` and `left`/`h` (`esc`/`delete` return to
the stash immediately).

### Styles

You can choose a style with the `-s` flag. When no flag is provided `glow` tries
to detect your terminal's current background color and automatically picks
either the `dark` or the `light` style for you.

```bash
glow -s [dark|light]
```

Alternatively you can also supply a custom JSON stylesheet:

```bash
glow -s mystyle.json
```

For additional usage details see:

```bash
glow --help
```

Check out the [Glamour Style Section](https://github.com/charmbracelet/glamour/blob/master/styles/gallery/README.md)
to find more styles. Or [make your own](https://github.com/charmbracelet/glamour/tree/master/styles)!

## The Config File

If you find yourself supplying the same flags to `glow` all the time, it's
probably a good idea to create a config file. Run `glow config`, which will open
it in your favorite $EDITOR. Alternatively you can manually put a file named
`glow.yml` in the default config path of you platform. If you're not sure where
that is, please refer to `glow --help`.

Here's an example config:

```yaml
# style name or JSON path (default "auto")
style: "light"
# mouse wheel support (TUI-mode only)
mouse: true
# use pager to display markdown
pager: true
# at which column should we word wrap?
width: 80
# show all files, including hidden and ignored.
all: false
# show line numbers (TUI-mode only)
showLineNumbers: false
# preserve newlines in the output
preserveNewLines: false
# render images when the terminal supports it (kitty or sixel graphics)
images: true
# maximum number of terminal rows an image may occupy (0 for no limit)
imageMaxRows: 20
# load images referenced by http(s) URLs, disabled to avoid leaking your IP
loadRemoteImages: false
# render fenced mermaid diagrams as Unicode/ASCII text
mermaid: true
```

## System Overview

Glow (`charm.land/glow/v3`) is structured as a Go CLI entry-point package (`main`) backed by `./ui` for the interactive Bubble Tea TUI (local markdown stash browser, Glamour document pager, live `fsnotify` reload, horizontal panning, and raw Kitty text-sizing painter), `./utils` for terminal capability probing (Kitty/Sixel graphics, Kitty OSC 66 text sizing, OSC 8 hyperlinks), frontmatter stripping, and deterministic Glamour stylesheet resolution, and `./internal/mermaid` for pure-Go offline Mermaid extraction, layout, theming, caching, and sentinel splicing.

## Local Interface & Invariants

### Entry Points, Commands, Flags & Configuration
- `main()` — initializes logging via `setupLog()`, runs `rootCmd.Execute()`, closes the log file, and exits with status `1` on error `[main.go:main]`.
- `Version`, `CommitSHA` — build-time metadata variables (`Version` defaults to `"unknown (built from source)"`; first 7 chars of `CommitSHA` are appended to the version template when `len >= 7`) `[main.go:Version]`, `[main.go:CommitSHA]`.
- `rootCmd` (`glow [SOURCE|DIR]`) — accepts at most 1 positional argument (`cobra.MaximumNArgs(1)`), validates options in `PersistentPreRunE` (`validateOptions`), dispatches via `execute`, and registers subcommands `config` (`configCmd`, `cobra.NoArgs`) and hidden `man` (`manCmd`, `cobra.NoArgs`) plus Cobra's default shell completion command `[main.go:rootCmd]`, `[config_cmd.go:configCmd]`, `[man_cmd.go:manCmd]`.
- CLI flags & Viper config keys (`glow.yml` / `GLOW_*` via `viper.AutomaticEnv`):
  - `--config` (persistent config file path) `[main.go:--config]`
  - `--pager` / `-p` -> `pager` (default `false`) `[main.go:--pager]`
  - `--tui` / `-t` -> `tui` (default `false`) `[main.go:--tui]`
  - `--style` / `-s` -> `style` (default `"auto"`) `[main.go:--style]`
  - `--width` / `-w` -> `width` (default `0`) `[main.go:--width]`
  - `--all` / `-a` -> `all` (flag default `false`; Viper default `true`; default generated `glow.yml` sets `all: false` and `width: 80`) `[main.go:--all]`, `[main.go:init]`, `[config_cmd.go:defaultConfig]`
  - `--line-numbers` / `-l` -> `showLineNumbers` (default `false`) `[main.go:--line-numbers]`
  - `--preserve-new-lines` / `-n` -> `preserveNewLines` (default `false`) `[main.go:--preserve-new-lines]`
  - `--images` -> `images` (default `true`) `[main.go:--images]`
  - `--image-max-rows` -> `imageMaxRows` (default `20`) `[main.go:--image-max-rows]`
  - `--mermaid` -> `mermaid` (default `true`; `--mermaid=false` / `mermaid: false` / `GLOW_MERMAID=false`) `[main.go:--mermaid]`
  - `--mouse` / `-m` (hidden) -> `mouse` (default `false`) `[main.go:--mouse]`
  - Config-only / env keys: `loadRemoteImages` (default `false`), `GLOW_CONFIG_HOME`, `XDG_CONFIG_HOME`, `PAGER` (defaults to `"less -r"`), `EDITOR`, and `ui.Config` env tags parsed via `env.ParseAs[ui.Config]()` `[main.go:init]`, `[main.go:tryLoadConfigFromDefaultPlaces]`, `[main.go:executeCLI]`, `[main.go:runTUI]`, `[config_cmd.go:configCmd]`.

### Local Invariants
- `pager` and `tui` are mutually exclusive; enabling both fails in `validateOptions` with `"cannot use both pager and tui"` `[main.go:validateOptions]`.
- `stdinIsPipe()` (non-`ModeCharDevice` or `Size() > 0`) takes precedence over positional arguments and routes directly to `executeCLI` reading `os.Stdin`; otherwise 0 args or an existing directory argument launches `runTUI`, and all other arguments flow to `executeArg` `[main.go:execute]`, `[main.go:stdinIsPipe]`.
- `sourceFromArg` resolves arguments in strict order: (1) `"-"` -> `os.Stdin`; (2) `readmeURL` (`github://`, `gitlab://`, `github.com`, `gitlab.com`, falling through on error); (3) `http://` or `https://` URL requiring HTTP `200 OK`; (4) directory walk matching `readmeNames` (`README.md`, `README`, `Readme.md`, `Readme`, `readme.md`, `readme`) case-insensitively; (5) local file via `os.Open` `[main.go:sourceFromArg]`, `[url.go:readmeURL]`, `[github.go:findGitHubREADME]`, `[gitlab.go:findGitLabREADME]`.
- `github://` and `gitlab://` shorthands require exactly 2 `/`-separated segments (`owner/repo`); `readmeURL` dispatches to GitHub/GitLab APIs strictly for `github.com` and `gitlab.com` hostnames `[url.go:githubReadmeURL]`, `[url.go:gitlabReadmeURL]`, `[url.go:readmeURL]`.
- `validateStyle` accepts only `"auto"`, a key in `styles.DefaultStyles`, or an existing expanded file path; when `os.Stdout` is not a TTY and `--style` was not passed, style is forced to `"notty"`; when `--width` was not passed and `width == 0`, TTY width is capped at `120` (falling back to `80`) `[main.go:validateStyle]`, `[main.go:validateOptions]`.
- `executeCLI` strips frontmatter via `utils.RemoveFrontmatter` only for markdown inputs (`!isCode`), wraps non-markdown files via `utils.WrapCodeBlock`, resolves theme polarity deterministically via `utils.ResolveStyle` (`hasDarkBackgroundCLI()` only when `style == utils.AutoStyle`), renders Markdown through `mermaid.Render` when `mermaidEnabled && !isCode`, applies `utils.ApplyTextSizing`, and enables CLI terminal graphics only when `images && !isCode && !pager && !tui` (probing at most once via `imageProtocolForCLI`), short-circuiting to `runTUIFunc` when `tui` is set `[main.go:executeCLI]`, `[main.go:imageProtocolForCLI]`, `[main.go:hasDarkBackgroundCLI]`.
- `ensureConfigFile` accepts only `.yaml` or `.yml` extensions; `tryLoadConfigFromDefaultPlaces` searches `GLOW_CONFIG_HOME`, `XDG_CONFIG_HOME/glow`, then `go-app-paths` user config directories `[config_cmd.go:ensureConfigFile]`, `[main.go:tryLoadConfigFromDefaultPlaces]`.
- `setupLog` defaults logger output to `io.Discard` and silently falls back to a no-op closer if cache directory creation or `glow.log` open fails `[log.go:setupLog]`.

## Subdirectories & System Boundaries

- `ui`: [./ui/README.md](./ui/README.md) — Bubble Tea TUI (`NewProgram`, `Config`, `Styles`, `RemoteImageNotLoadedNote`), local markdown stash browser, Glamour pager with two-pass remote image loading, horizontal pan scrolling, `fsnotify` live reload, and raw Kitty text-sizing terminal painter.
- `utils`: [./utils/README.md](./utils/README.md) — Shared markdown preprocessing (`RemoveFrontmatter`, `WrapCodeBlock`, `IsMarkdownFile`), path expansion (`ExpandPath`, `FileBaseURL`), deterministic Glamour style loading (`AutoStyle`, `ResolveStyle`, `GlamourStyle`), hyperlink detection (`SupportsHyperlinks`), and Kitty/Sixel graphics and OSC 66 text-sizing capability detection (`DetectImageProtocol`, `GraphicsQuery`, `KittyGraphicsOK`, `TextSizingEnabled`, `AddHeadingSizeMarkers`, `ApplyTextSizing`).
- `internal/mermaid`: [./internal/mermaid/README.md](./internal/mermaid/README.md) — Offline pure-Go Mermaid extraction (`goldmark`), quota/timeout-bounded Unicode/ASCII diagram rendering (`flowchart`, `graph`, `sequenceDiagram`) via `./engine`, theme styling, bounded LRU caching, and collision-safe sentinel splicing.

## Global Invariants

- Remote `http(s)` image fetching is disabled by default (`loadRemoteImages: false` / `GLOW_LOAD_REMOTE_IMAGES=false`) across both CLI and TUI paths to avoid leaking client IPs; when disabled, `ui.RemoteImageNotLoadedNote` is rendered instead `[main.go:executeCLI]`, `[ui/pager.go:RemoteImageNotLoadedNote]`, `[ui/pager.go:remoteImagesEnabled]`, `[ui/config.go:Config]`.
- Terminal capability probes for CLI image protocol (`imageProtocolForCLI`) and OSC 66 text sizing (`utils.TextSizingEnabled`) execute at most once per process; in TUI mode, `runTUI` probes `utils.TextSizingEnabled()` before starting Bubble Tea so `ui.NewProgram` can choose between raw painting (`paintModel`) and Bubble Tea's standard renderer `[main.go:imageProtocolForCLI]`, `[main.go:runTUI]`, `[utils/textsize.go:TextSizingEnabled]`, `[ui/ui.go:NewProgram]`.
- Both CLI (`executeCLI`) and TUI (`model.Init` and `pagerModel.renderCurrentDocument`) strip leading YAML frontmatter (`utils.RemoveFrontmatter`) and invoke `internal/mermaid` only for markdown documents (`!isCode`), restrict inline terminal graphics to `!isCode`, and apply Kitty OSC 66 heading post-processing (`utils.ApplyTextSizing`) when enabled `[main.go:executeCLI]`, `[ui/ui.go:model.Init]`, `[ui/pager.go:pagerModel.renderCurrentDocument]`, `[ui/pager.go:glamourRender]`, `[utils/utils.go:RemoveFrontmatter]`, `[utils/textsize.go:ApplyTextSizing]`.

## Global Side Effects

- **Filesystem & Configuration**: Package `init()` reads Viper config and auto-creates a default `glow.yml` (plus parent directories) if absent via `ensureConfigFile()`; `setupLog()` creates the user cache directory and appends `<CacheDir>/glow.log`; CLI and TUI read local markdown, JSON stylesheet, and relative image files, and the TUI watches active document directories via `fsnotify` `[main.go:tryLoadConfigFromDefaultPlaces]`, `[config_cmd.go:ensureConfigFile]`, `[log.go:setupLog]`, `[ui/pager.go:pagerModel.initWatcher]`, `[utils/utils.go:styleConfigFromFile]`.
- **Network I/O**: CLI source resolution performs outbound HTTP(S) `GET` requests for explicit URLs, GitHub REST API (`/repos/<owner>/<repo>/readme` + `download_url`), and GitLab v4 API (`/api/v4/projects/<escaped>` + raw README URL); Glamour fetches remote `http(s)` images when `loadRemoteImages` is enabled `[main.go:sourceFromArg]`, `[github.go:findGitHubREADME]`, `[gitlab.go:findGitLabREADME]`, `[main.go:executeCLI]`, `[ui/pager.go:glamourRender]`.
- **Terminal & Process Control**: Probing and TUI modes open `/dev/tty` or toggle raw mode (`term.MakeRaw` / `term.Restore`), write raw ANSI/DEC/Kitty/Sixel/OSC 66 escape sequences, handle `SIGWINCH`, enable `ENABLE_VIRTUAL_TERMINAL_PROCESSING` on Windows, copy to terminal/OS clipboards (`termenv.Copy`, `clipboard.WriteAll`), suspend via `tea.Suspend`, and spawn external `PAGER` or `EDITOR` subprocesses `[console_windows.go:enableAnsiColors]`, `[main.go:executeCLI]`, `[config_cmd.go:configCmd]`, `[ui/rawpaint_unix.go:openRawTerminal]`, `[ui/editor.go:openEditor]`, `[ui/pager.go:pagerModel.update]`, `[utils/graphics.go:queryTerminal]`, `[utils/textsize.go:probeTextSizing]`.
- **Global & Process State**: Package `init()` mutates global Cobra/Viper/URL state and exits with `os.Exit(1)` if `go-app-paths` fails; `main()` exits `1` on command error; structured logs write to global `github.com/charmbracelet/log` `[main.go:init]`, `[main.go:main]`, `[url.go:init]`, `[log.go:setupLog]`.

## System Verification

- Run: `go test ./...`

## Contributing

See [contributing][contribute].

[contribute]: https://github.com/charmbracelet/glow/contribute

## Feedback

We’d love to hear your thoughts on this project. Feel free to drop us a note!

- [Twitter](https://twitter.com/charmcli)
- [The Fediverse](https://mastodon.social/@charmcli)
- [Discord](https://charm.sh/chat)

## License

[MIT](https://github.com/charmbracelet/glow/raw/master/LICENSE)

---

Part of [Charm](https://charm.sh).

<a href="https://charm.sh/"><img alt="The Charm logo" src="https://stuff.charm.sh/charm-badge.jpg" width="400"></a>

Charm热爱开源 • Charm loves open source
