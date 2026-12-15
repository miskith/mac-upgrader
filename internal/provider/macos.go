package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
)

var (
	swUpdateLabelRe = regexp.MustCompile(`^\*\s*Label:\s*(.+)$`)
	swUpdateMetaRe  = regexp.MustCompile(`Title:\s*(.+?),\s*Version:\s*([^,\s]+)`)
)

// MacOSProvider checks and installs Apple macOS system updates via softwareupdate.
type MacOSProvider struct {
	runner detect.Runner
}

func NewMacOSProvider(runner detect.Runner) *MacOSProvider {
	return &MacOSProvider{runner: runner}
}

func (p *MacOSProvider) ID() string              { return "macos" }
func (p *MacOSProvider) Name() string            { return "macOS Software Update" }
func (p *MacOSProvider) Category() core.Category { return core.CategorySystem }

func (p *MacOSProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("softwareupdate")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, _ := p.runner.Run(ctx, "sw_vers", "-productVersion")
	return core.Detection{
		Available:  true,
		BinaryPath: path,
		Version:    detect.FirstLine(res.Stdout),
		NeedsSudo:  true,
		Note:       "requires admin privileges (will prompt via sudo)",
	}
}

func (p *MacOSProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	res, err := p.runner.Run(ctx, "softwareupdate", "-l")
	if err != nil && !strings.Contains(res.Stdout+res.Stderr, "No new software available") {
		return nil, formatCmdErr("softwareupdate -l", res, err)
	}

	var updates []core.Update
	var pendingLabel string

	for _, rawLine := range strings.Split(res.Stdout, "\n") {
		line := strings.TrimSpace(rawLine)
		if m := swUpdateLabelRe.FindStringSubmatch(line); len(m) == 2 {
			pendingLabel = strings.TrimSpace(m[1])
			continue
		}
		if pendingLabel != "" {
			if m := swUpdateMetaRe.FindStringSubmatch(line); len(m) == 3 {
				title := strings.TrimSpace(m[1])
				ver := strings.TrimSpace(m[2])
				updates = append(updates, core.Update{
					ProviderID:     p.ID(),
					ProviderName:   p.Name(),
					Name:           title,
					TargetID:       pendingLabel,
					CurrentVersion: "installed",
					LatestVersion:  ver,
					Bump:           core.BumpUnknown,
					NeedsSudo:      true,
				})
				pendingLabel = ""
			}
		}
	}

	return updates, nil
}

func (p *MacOSProvider) UpgradeCommand(upd core.Update) []string {
	target := upd.TargetID
	if target == "" {
		target = upd.Name
	}
	return []string{"softwareupdate", "-i", target}
}
