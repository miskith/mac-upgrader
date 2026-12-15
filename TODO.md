# TODO / Roadmap

## Distribution
- [ ] **Homebrew Tap (`miskith/homebrew-tap`)**
  - Create a dedicated `miskith/homebrew-tap` repository with a `Formula/mac-upgrader.rb` formula.
  - Automate formula version + SHA256 updates from `.github/workflows/release.yml` on every `v*` tag push.
  - Add `brew install miskith/tap/mac-upgrader` instructions to `README.md`.

## Future Enhancements
- [ ] Add `bun` (`bun pm cache rm`) and `gem` (`gem cleanup`) to optional post-upgrade cache cleanup.
- [ ] Consider optional two-step confirmation for `[C]` full cache wipe.
- [ ] Consider a non-interactive `--upgrade-safe` CLI mode for scripted minor/patch upgrades.
