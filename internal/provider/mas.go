package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/semver"
)

var masOutdatedRe = regexp.MustCompile(`^(\d+)\s+(.+?)\s+\(([^\s)]+)\s*->\s*([^\s)]+)\)\s*$`)

// MasProvider manages Mac App Store apps via the mas CLI.
type MasProvider struct {
	runner detect.Runner
}

func NewMasProvider(runner detect.Runner) *MasProvider {
	return &MasProvider{runner: runner}
}

func (p *MasProvider) ID() string              { return "mas" }
func (p *MasProvider) Name() string            { return "Mac App Store (mas)" }
func (p *MasProvider) Category() core.Category { return core.CategorySystem }

func (p *MasProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("mas")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, _ := p.runner.Run(ctx, "mas", "version")
	return core.Detection{
		Available:   true,
		BinaryPath:  path,
		Version:     detect.FirstLine(res.Stdout),
		BrewManaged: detect.IsBrewManaged(p.runner, path),
	}
}

func (p *MasProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	res, err := p.runner.Run(ctx, "mas", "outdated")
	if err != nil {
		return nil, formatCmdErr("mas outdated", res, err)
	}

	var updates []core.Update
	for _, line := range strings.Split(res.Stdout, "\n") {
		m := masOutdatedRe.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) != 5 {
			continue
		}
		appID, name, cur, lat := m[1], strings.TrimSpace(m[2]), m[3], m[4]
		updates = append(updates, core.Update{
			ProviderID:     p.ID(),
			ProviderName:   p.Name(),
			Name:           name,
			TargetID:       appID,
			CurrentVersion: cur,
			LatestVersion:  lat,
			Bump:           semver.ClassifyBump(cur, lat),
		})
	}
	return updates, nil
}

func (p *MasProvider) UpgradeCommand(upd core.Update) []string {
	target := upd.TargetID
	if target == "" {
		target = upd.Name
	}
	return []string{"mas", "upgrade", target}
}
