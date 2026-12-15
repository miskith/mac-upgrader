package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/semver"
)

var gemOutdatedRe = regexp.MustCompile(`^(\S+)\s+\(([^\s<]+)\s*<\s*([^\s)]+)\)`)

// GemProvider manages RubyGems updates.
type GemProvider struct {
	runner detect.Runner
}

func NewGemProvider(runner detect.Runner) *GemProvider {
	return &GemProvider{runner: runner}
}

func (p *GemProvider) ID() string              { return "gem" }
func (p *GemProvider) Name() string            { return "RubyGems" }
func (p *GemProvider) Category() core.Category { return core.CategoryLanguage }
func (p *GemProvider) Description() string     { return "Installed Ruby gems" }

func (p *GemProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("gem")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, _ := p.runner.Run(ctx, "gem", "--version")
	note := ""
	if strings.HasPrefix(path, "/usr/bin/") {
		note = "macOS system Ruby (may require --user-install or Homebrew Ruby)"
	}
	return core.Detection{
		Available:   true,
		BinaryPath:  path,
		Version:     detect.FirstLine(res.Stdout),
		BrewManaged: detect.IsBrewManaged(p.runner, path),
		Note:        note,
	}
}

func (p *GemProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	res, err := p.runner.Run(ctx, "gem", "outdated")
	if err != nil {
		return nil, fmt.Errorf("gem outdated failed: %s", strings.TrimSpace(res.Stderr))
	}

	var updates []core.Update
	for _, line := range strings.Split(res.Stdout, "\n") {
		m := gemOutdatedRe.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) != 4 {
			continue
		}
		name, cur, lat := m[1], m[2], m[3]
		u := core.Update{
			ProviderID:     p.ID(),
			ProviderName:   p.Name(),
			Name:           name,
			CurrentVersion: cur,
			LatestVersion:  lat,
			Bump:           semver.ClassifyBump(cur, lat),
			Homepage:       "https://rubygems.org/gems/" + name,
		}
		u.Command = p.UpgradeCommand(u)
		updates = append(updates, u)
	}
	return updates, nil
}

func (p *GemProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"gem", "update", upd.Name}
}

func (p *GemProvider) Upgrade(ctx context.Context, upd core.Update, onOutput func(string)) error {
	args := p.UpgradeCommand(upd)
	return p.runner.RunStream(ctx, onOutput, args[0], args[1:]...)
}
