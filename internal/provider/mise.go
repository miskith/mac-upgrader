package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/semver"
)

// MiseProvider manages runtimes and CLI tools installed via mise.
type MiseProvider struct {
	runner detect.Runner
}

func NewMiseProvider(runner detect.Runner) *MiseProvider {
	return &MiseProvider{runner: runner}
}

func (p *MiseProvider) ID() string              { return "mise" }
func (p *MiseProvider) Name() string            { return "mise" }
func (p *MiseProvider) Category() core.Category { return core.CategoryToolchain }
func (p *MiseProvider) Description() string     { return "Polyglot runtimes and dev tools managed by mise" }

func (p *MiseProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("mise")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, _ := p.runner.Run(ctx, "mise", "--version")
	ver := ""
	if fields := strings.Fields(detect.FirstLine(res.Stdout)); len(fields) > 0 {
		ver = fields[0]
	}
	return core.Detection{
		Available:   true,
		BinaryPath:  path,
		Version:     ver,
		BrewManaged: detect.IsBrewManaged(p.runner, path),
	}
}

func (p *MiseProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	res, err := p.runner.Run(ctx, "mise", "outdated", "--json")
	if err != nil {
		return nil, fmt.Errorf("mise outdated failed: %s", strings.TrimSpace(res.Stderr))
	}
	stdout := strings.TrimSpace(res.Stdout)
	if stdout == "" || stdout == "{}" {
		return nil, nil
	}

	var parsed map[string]struct {
		Name    string `json:"name"`
		Current string `json:"current"`
		Latest  string `json:"latest"`
	}
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		return nil, fmt.Errorf("parse mise outdated json: %w", err)
	}

	updates := make([]core.Update, 0, len(parsed))
	for key, info := range parsed {
		name := info.Name
		if name == "" {
			name = key
		}
		if info.Latest == "" || info.Current == info.Latest {
			continue
		}
		u := core.Update{
			ProviderID:     p.ID(),
			ProviderName:   p.Name(),
			Name:           name,
			CurrentVersion: info.Current,
			LatestVersion:  info.Latest,
			Bump:           semver.ClassifyBump(info.Current, info.Latest),
		}
		u.Command = p.UpgradeCommand(u)
		updates = append(updates, u)
	}
	return updates, nil
}

func (p *MiseProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"mise", "upgrade", upd.Name}
}

func (p *MiseProvider) Upgrade(ctx context.Context, upd core.Update, onOutput func(string)) error {
	args := p.UpgradeCommand(upd)
	return p.runner.RunStream(ctx, onOutput, args[0], args[1:]...)
}
