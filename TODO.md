# TODO / Roadmap

## Distribution
- [x] **Homebrew Formula (`Formula/mac-upgrader.rb`)** — Added in-repo Homebrew tap formula with automated SHA256 updates in `.github/workflows/release.yml`.
- [ ] **Optional dedicated `miskith/homebrew-tap` repo** — Create `github.com/miskith/homebrew-tap` and set `HOMEBREW_TAP_TOKEN` secret to enable the shorter `brew install miskith/tap/mac-upgrader` alias (`release.yml` already supports syncing to it automatically).
- [ ] **Official `homebrew/core` submission** — Once the repository meets Homebrew's notability threshold (225+ GitHub stars for self-submission or 75+ for third-party submission).

## Future Enhancements
- [ ] Add `bun` (`bun pm cache rm`) and `gem` (`gem cleanup`) to optional post-upgrade cache cleanup.
- [ ] Consider optional two-step confirmation for `[C]` full cache wipe.
- [ ] Consider a non-interactive `--upgrade-safe` CLI mode for scripted minor/patch upgrades.
