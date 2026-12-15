# Changelog

All notable changes to `mac-upgrader` will be documented in this file.

## [v1.0.0] - 2026-12-15

First stable **1.0.0** release of `mac-upgrader`!

### Added
- **Homebrew Tap Formula (`Formula/mac-upgrader.rb`)** — Install directly via `brew tap miskith/mac-upgrader https://github.com/miskith/mac-upgrader.git && brew install mac-upgrader`, with automated SHA256 formula updates on every GitHub release (plus optional sync to a dedicated `miskith/homebrew-tap` repo).
- **Complete 1.0 Feature Set** — 17 package manager providers + built-in SHA256-verified self-update, parallel update checks with automatic `brew update`, tri-state `[✓]`/`[◐]`/`[ ]` major/minor selection, inline semver badges & GitHub breaking-change inspector, native `sudo` elevation for privileged updates, separate `[c]` prune / `[C]` full cache wipe with per-tier retry, responsive full-viewport TUI, first-run global install, and JSONL upgrade history.

## [v0.2.0] - 2026-12-15

### Added
- **Built-in SHA256-verified self-update (`--self-update`)** — Checks GitHub Releases for newer `mac-upgrader` versions, enforces HTTPS on download & redirect hops, verifies the downloaded binary's SHA256 against `checksums.txt`, and atomically replaces the resolved executable on disk (preserving symlinks and permissions).
- **In-TUI `mac-upgrader (self)` provider** — Automatically appears in the interactive TUI for versioned standalone binaries so `mac-upgrader` can upgrade itself alongside your other tools, while staying out of Homebrew's way when Homebrew-managed and skipping dev/dirty/`go run` builds.
- Added [TODO.md](TODO.md) tracking the upcoming Homebrew Tap (`miskith/homebrew-tap`) and future enhancements.

## [v0.1.0] - 2026-12-15

Initial public release of **mac-upgrader** — an interactive, single-binary Go + Bubble Tea terminal UI for keeping macOS package managers and toolchains up to date.

### Highlights

- **Automatic Environment Detection across 17 Package Systems** — Discovers installed managers (`brew-formula`, `brew-cask`, `uv`, `npm`, `pnpm`, `yarn`, `bun`, `flutter`, `dart`, `composer`, `gem`, `pipx`, `cargo`/`rustup`, `mise`, `gh`, `mas`, `macos`) and hides unused/no-op managers (Corepack `yarn` shims, Yarn Berry 2+, Homebrew-managed `flutter`, bare `cargo`).
- **Parallel Update Checks + Automatic `brew update`** — Checks selected managers concurrently with live progress and runs a single shared `brew update` before Homebrew checks (opt-out via `--no-brew-update` or `brew_update = false` in `config.toml`).
- **Tri-State Major / Minor Selection (`[✓]` / `[◐]` / `[ ]`)** — Cycle `[✓]` major/full → `[◐]` safe minor/patch target → `[ ]` skip on a single row (`npm`, `pnpm`, `yarn`, `uv`, `pipx`), with `m` (minors/patches only) and `a` (all/none) shortcuts.
- **Breaking-Change & Release Notes Inspector** — Color-coded `MAJOR` / `minor` / `patch` badges, automatic GitHub release-notes prefetch for major bumps, and an on-demand `i` inspector panel per target version.
- **Native Privileged Upgrades (`sudo`)** — Unselects privileged managers (`macos` `softwareupdate`, system `/usr/bin/gem`) by default and suspends the TUI cleanly via `tea.ExecProcess` to prompt natively via `sudo` when selected.
- **Optional Post-Upgrade Cache Cleanup** — Separates `[c]` safe stale-cache pruning (`brew cleanup`, `uv cache prune`, `pnpm store prune`) from `[C]` full cache wipe (`npm`, `yarn`, `composer`, clearly noting re-download impact), with per-tier retry on error.
- **Responsive Full-Viewport TUI & First-Run Global Install** — Dynamically adapts to live terminal resizing, offers first-run global `mac-upgrader` install (`~/.local/bin` symlink or shell alias fallback), logs upgrades to `~/.local/state/mac-upgrader/history.jsonl`, and supports `--check-only`, `--dry-run`, `--json`, `--only`, `--exclude`, `--history`, and `--list-managers`.
