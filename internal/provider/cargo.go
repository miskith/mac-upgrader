package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/semver"
)

var rustupUpdateRe = regexp.MustCompile(`^(\S+)\s+-\s+Update available\s*:\s*([^\s(]+).*?->\s*([^\s(]+)`)

// CargoProvider manages Rust toolchains (via rustup) and Cargo binaries (via cargo-update).
type CargoProvider struct {
	runner detect.Runner
}

func NewCargoProvider(runner detect.Runner) *CargoProvider {
	return &CargoProvider{runner: runner}
}

func (p *CargoProvider) ID() string              { return "cargo" }
func (p *CargoProvider) Name() string            { return "Rustup & Cargo" }
func (p *CargoProvider) Category() core.Category { return core.CategoryLanguage }
func (p *CargoProvider) Description() string     { return "Rust toolchains (rustup) and installed Cargo binaries" }

func (p *CargoProvider) Detect(ctx context.Context) core.Detection {
	rustupPath, rustupErr := p.runner.LookPath("rustup")
	cargoPath, cargoErr := p.runner.LookPath("cargo")
	if rustupErr != nil && cargoErr != nil {
		return core.Detection{Available: false}
	}

	binPath := rustupPath
	ver := ""
	if rustupErr == nil {
		res, _ := p.runner.Run(ctx, "rustup", "--version")
		fields := strings.Fields(detect.FirstLine(res.Stdout))
		if len(fields) >= 2 {
			ver = fields[1]
		}
	} else {
		binPath = cargoPath
		res, _ := p.runner.Run(ctx, "cargo", "--version")
		fields := strings.Fields(detect.FirstLine(res.Stdout))
		if len(fields) >= 2 {
			ver = fields[1]
		}
	}

	note := ""
	if _, err := p.runner.LookPath("cargo-install-update"); err != nil {
		note = "install cargo-update to also check Cargo binaries"
	}

	return core.Detection{
		Available:   true,
		BinaryPath:  binPath,
		Version:     ver,
		BrewManaged: detect.IsBrewManaged(p.runner, binPath),
		Note:        note,
	}
}

func (p *CargoProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	var updates []core.Update

	// 1. Check rustup toolchains.
	if _, err := p.runner.LookPath("rustup"); err == nil {
		if res, err := p.runner.Run(ctx, "rustup", "check"); err == nil {
			for _, line := range strings.Split(res.Stdout, "\n") {
				m := rustupUpdateRe.FindStringSubmatch(strings.TrimSpace(line))
				if len(m) != 4 {
					continue
				}
				toolchain, cur, lat := m[1], m[2], m[3]
				u := core.Update{
					ProviderID:     p.ID(),
					ProviderName:   p.Name(),
					Name:           "rustup: " + toolchain,
					TargetID:       toolchain,
					CurrentVersion: cur,
					LatestVersion:  lat,
					Bump:           semver.ClassifyBump(cur, lat),
					Homepage:       "https://www.rust-lang.org",
					RepoURL:        "https://github.com/rust-lang/rust",
					Metadata:       map[string]string{"kind": "rustup"},
				}
				u.Command = p.UpgradeCommand(u)
				updates = append(updates, u)
			}
		}
	}

	// 2. Check installed Cargo crates if cargo-install-update is present.
	if _, err := p.runner.LookPath("cargo-install-update"); err == nil {
		if res, err := p.runner.Run(ctx, "cargo", "install-update", "-l"); err == nil {
			for _, line := range strings.Split(res.Stdout, "\n") {
				fields := strings.Fields(line)
				// Format: Package Installed Latest Needs update
				if len(fields) < 4 || fields[0] == "Package" {
					continue
				}
				if strings.EqualFold(fields[len(fields)-1], "Yes") {
					name := fields[0]
					cur := strings.TrimPrefix(fields[1], "v")
					lat := strings.TrimPrefix(fields[2], "v")
					u := core.Update{
						ProviderID:     p.ID(),
						ProviderName:   p.Name(),
						Name:           name,
						CurrentVersion: cur,
						LatestVersion:  lat,
						Bump:           semver.ClassifyBump(cur, lat),
						Homepage:       "https://crates.io/crates/" + name,
						Metadata:       map[string]string{"kind": "crate"},
					}
					u.Command = p.UpgradeCommand(u)
					updates = append(updates, u)
				}
			}
		}
	}

	return updates, nil
}

func (p *CargoProvider) UpgradeCommand(upd core.Update) []string {
	if upd.Metadata != nil && upd.Metadata["kind"] == "rustup" {
		target := upd.TargetID
		if target == "" {
			return []string{"rustup", "update"}
		}
		return []string{"rustup", "update", target}
	}
	return []string{"cargo", "install-update", upd.Name}
}

func (p *CargoProvider) Upgrade(ctx context.Context, upd core.Update, onOutput func(string)) error {
	args := p.UpgradeCommand(upd)
	return p.runner.RunStream(ctx, onOutput, args[0], args[1:]...)
}
