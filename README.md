# mac-upgrader

An interactive, fast terminal UI for macOS that discovers installed package managers and toolchains, checks for available updates in parallel, highlights potential breaking changes, and upgrades only what you select.

Built as a single static Go binary powered by [Bubble Tea](https://github.com/charmbracelet/bubbletea) and [Lip Gloss](https://github.com/charmbracelet/lipgloss).

## Features

- **Automatic Environment Detection** — Scans your Mac for installed package managers and SDKs, showing versions, paths, and noting Homebrew-managed binaries to prevent self-upgrade conflicts.
- **Interactive Multi-Select Workflow**
  1. Choose which detected package managers to scan.
  2. Watch concurrent update checks complete in parallel.
  3. Inspect and cherry-pick which packages to upgrade (with quick filter, select all, or select non-major updates only).
  4. Stream live upgrade output with progress tracking and a final summary report.
- **Semver Badges & Breaking-Change Notes** — Flags `MAJOR`, `minor`, and `patch` bumps inline, automatically prefetches release notes & breaking-change excerpts for major version jumps, and lets you press `i` on any package to inspect its release notes on demand.
- **Smart Conflict Prevention** — Detects tools installed via Homebrew (such as `uv`, `flutter`, or `composer`) so you never accidentally fight Homebrew's Cellar with duplicate self-updates.
- **Safety & Power-User CLI** — Supports `--dry-run`, `--check-only`, `--only`, `--exclude`, `--json`, `--no-notes`, `--history`, and persistent configuration at `~/.config/mac-upgrader/config.toml`.
- **Built-In Self-Update (`--self-update`)** — Checks GitHub Releases for newer `mac-upgrader` versions, verifies SHA256 against `checksums.txt`, and atomically replaces the binary (also surfaced directly inside the TUI when not Homebrew-managed).
- **First-Run Global Install** — Detects if the binary is not yet reachable globally and offers to install `mac-upgrader` on your `PATH` (via a symlink in `~/.local/bin` / writable `PATH` directory, or a shell alias fallback), with automatic collision detection.
- **Upgrade History Log** — Records every upgrade (`old -> new`, status, duration) to `~/.local/state/mac-upgrader/history.jsonl` so you always know what changed.

## Supported Package Systems

| Category | Manager | ID | What It Checks & Upgrades |
|---|---|---|---|
| System | **Homebrew Formulae** | `brew-formula` | Outdated CLI formulae (`brew outdated --formula`) |
| System | **Homebrew Casks** | `brew-cask` | Outdated GUI apps & casks (`brew outdated --cask`) |
| System | **Mac App Store** | `mas` | Outdated App Store apps via `mas` |
| System | **macOS Software Update** | `macos` | System & CLT updates via `softwareupdate` |
| Python | **uv** | `uv` | Installed `uv tool` packages (+ `uv` self when not Homebrew-managed) |
| Python | **pipx** | `pipx` | Isolated Python CLI apps installed via `pipx` |
| JavaScript | **npm (global)** | `npm` | Global npm packages (`npm outdated -g`) |
| JavaScript | **pnpm (global)** | `pnpm` | Global pnpm packages (`pnpm outdated -g`) |
| JavaScript | **yarn (global)** | `yarn` | Global Yarn packages |
| JavaScript | **Bun** | `bun` | Bun runtime (+ global packages when not Homebrew-managed) |
| Mobile / Dart | **Flutter** | `flutter` | Flutter SDK channel updates (skips if Homebrew-managed) |
| Mobile / Dart | **Dart Pub (global)** | `dart` | Globally activated Dart packages against pub.dev |
| PHP | **Composer (global)** | `composer` | Global Composer packages (`composer global outdated`) |
| Ruby | **RubyGems** | `gem` | Outdated gems (`gem outdated`) |
| Rust | **Rust / Cargo** | `cargo` | `rustup` toolchains and `cargo-update` installed crates |
| Toolchains | **mise** | `mise` | Outdated tools managed by `mise` |
| CLI Plugins | **GitHub CLI** | `gh` | Installed `gh` extensions |

## Installation

### Via Homebrew (Recommended)

```bash
brew tap miskith/mac-upgrader https://github.com/miskith/mac-upgrader.git
brew install mac-upgrader
```

Once installed via Homebrew, `mac-upgrader` automatically detects itself through `brew-formula` for future upgrades.

### Prebuilt Binary (GitHub Releases)

Download `mac-upgrader-darwin-arm64` (Apple Silicon) or `mac-upgrader-darwin-amd64` (Intel) from the [Releases](https://github.com/miskith/mac-upgrader/releases) page, make it executable (`chmod +x`), and run it. On first launch it will offer to link `mac-upgrader` onto your `PATH`, and future updates can be applied via `mac-upgrader --self-update` or inside the TUI.

### From Source (Go 1.24+)

```bash
git clone https://github.com/miskith/mac-upgrader.git
cd mac-upgrader
make install
```

Or build a local binary into `bin/mac-upgrader`:

```bash
make build
./bin/mac-upgrader
```

## Usage

Run the interactive TUI:

```bash
mac-upgrader
```

### CLI Flags

```text
mac-upgrader [flags]

Flags:
  --only string       Comma-separated list of manager IDs to include (e.g. brew-formula,uv,npm)
  --exclude string    Comma-separated list of manager IDs to skip
  --config string     Path to config.toml (default ~/.config/mac-upgrader/config.toml)
  --concurrency int   Maximum concurrent update checks (default from config or 6)
  --check-only        Check for updates and print a summary table without launching upgrades
  --dry-run           Show upgrade commands without executing them
  --json              Output check results as JSON (implies --check-only)
  --no-notes          Disable fetching GitHub/registry release notes
  --greedy-casks      Include auto-updating Homebrew casks in outdated checks
  --no-brew-update    Skip running `brew update` before checking Homebrew
  --history           Show recent upgrade history log and exit
  --list-managers     List all supported package managers and detection status
  --install-global    Install global `mac-upgrader` command (symlink on PATH or shell alias)
  --uninstall-global  Remove previously installed global command/alias
  --self-update       Check GitHub Releases and update the mac-upgrader binary in place (SHA256-verified)
  --version           Print version information
```

### Interactive Keybindings

| Key | Action |
|---|---|
| `↑` / `↓` or `j` / `k` | Move cursor |
| `Space` | Toggle selection (cycles `[✓]` major → `[◐]` minor only → `[ ]` skip when both exist) |
| `a` | Select / deselect all visible items (full upgrades) |
| `m` | Select minors/patches only (`[◐]` minor target where available; skips MAJOR jumps) |
| `/` | Filter list by name or manager |
| `i` | Toggle Release Notes & Breaking Changes inspector *(Update Selection)* / command output *(Summary)* |
| `c` / `C` | Prune old caches (`c`) or full cache wipe (`C`) *(Summary screen)* |
| `Enter` | Confirm selection and proceed |
| `Esc` / `b` | Clear filter or go back |
| `q` / `Ctrl+C` | Quit |

## Configuration

Optional configuration file at `~/.config/mac-upgrader/config.toml`:

```toml
# Package managers to disable by default
exclude = ["macos", "gem"]

# Packages to always skip (either "name" or "provider:name")
pin = ["brew-formula:postgresql@16", "npm:npm"]

# Include auto-updating Homebrew casks
greedy_casks = false

# Run `brew update` before checking Homebrew formulae/casks
brew_update = true

# Fetch release notes & breaking-change excerpts for major bumps
fetch_notes = true

# Max concurrent update checks
concurrency = 6
```

Set `GITHUB_TOKEN` (or authenticate with `gh auth login`) to raise GitHub API rate limits when fetching release notes.

## Development

```bash
make test        # Run unit tests
make test-race   # Run unit tests with race detector
make vet         # Run go vet
make fmt         # Format Go sources
```

## Credits

- **Main Developer**: **Antigravity** (Google DeepMind)
- **Project Owner & Concept**: [David Myška](https://github.com/miskith)

## License

[MIT](LICENSE)
