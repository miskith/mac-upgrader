package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/semver"
)

var gemOutdatedRe = regexp.MustCompile(`^(\S+)\s+\(([^<]+?)\s*<\s*([^\s)]+)\)`)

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

func (p *GemProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("gem")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, _ := p.runner.Run(ctx, "gem", "--version")
	needsSudo := strings.HasPrefix(path, "/usr/bin/")
	note := ""
	if needsSudo {
		note = "macOS system Ruby (requires admin privileges)"
	}
	return core.Detection{
		Available:   true,
		BinaryPath:  path,
		Version:     detect.FirstLine(res.Stdout),
		BrewManaged: detect.IsBrewManaged(p.runner, path),
		NeedsSudo:   needsSudo,
		Note:        note,
	}
}

func (p *GemProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	res, err := p.runner.Run(ctx, "gem", "outdated")
	if err != nil {
		return nil, formatCmdErr("gem outdated", res, err)
	}

	needsSudo := false
	if path, lpErr := p.runner.LookPath("gem"); lpErr == nil && strings.HasPrefix(path, "/usr/bin/") {
		needsSudo = true
	}

	var updates []core.Update
	for _, line := range strings.Split(res.Stdout, "\n") {
		m := gemOutdatedRe.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) != 4 {
			continue
		}
		name, rawCur, lat := m[1], m[2], m[3]
		// Multi-version output looks like "rake (13.0.6, 13.0.3 < 13.2.1)"; take the newest installed.
		cur := strings.TrimSpace(strings.Split(rawCur, ",")[0])
		updates = append(updates, core.Update{
			ProviderID:     p.ID(),
			ProviderName:   p.Name(),
			Name:           name,
			CurrentVersion: cur,
			LatestVersion:  lat,
			Bump:           semver.ClassifyBump(cur, lat),
			NeedsSudo:      needsSudo,
			Homepage:       "https://rubygems.org/gems/" + name,
		})
	}
	return updates, nil
}

func (p *GemProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"gem", "update", upd.Name}
}
