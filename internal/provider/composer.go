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

// ComposerProvider manages globally installed PHP Composer packages.
type ComposerProvider struct {
	runner detect.Runner
}

func NewComposerProvider(runner detect.Runner) *ComposerProvider {
	return &ComposerProvider{runner: runner}
}

func (p *ComposerProvider) ID() string              { return "composer" }
func (p *ComposerProvider) Name() string            { return "Composer (global)" }
func (p *ComposerProvider) Category() core.Category { return core.CategoryLanguage }
func (p *ComposerProvider) Description() string     { return "Globally installed PHP Composer packages" }

func (p *ComposerProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("composer")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, _ := p.runner.Run(ctx, "composer", "--version")
	ver := parseComposerVersion(res.Stdout)
	return core.Detection{
		Available:   true,
		BinaryPath:  path,
		Version:     ver,
		BrewManaged: detect.IsBrewManaged(p.runner, path),
	}
}

func parseComposerVersion(out string) string {
	// e.g. "Composer version 2.11.4 2026-12-09 16:36:26"
	for _, field := range strings.Fields(detect.FirstLine(out)) {
		if _, ok := semver.Parse(field); ok && strings.Contains(field, ".") {
			return field
		}
	}
	return ""
}

func (p *ComposerProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	res, err := p.runner.Run(ctx, "composer", "global", "outdated", "--direct", "--format=json")
	stdout := strings.TrimSpace(res.Stdout)
	if stdout == "" {
		if err != nil && res.ExitCode != 1 {
			return nil, fmt.Errorf("composer global outdated failed: %s", strings.TrimSpace(res.Stderr))
		}
		return nil, nil
	}

	// Composer may print "Changed current directory to ..." before JSON on stdout or stderr.
	jsonStart := strings.IndexByte(stdout, '{')
	if jsonStart < 0 {
		return nil, nil
	}
	stdout = stdout[jsonStart:]

	var parsed struct {
		Installed []struct {
			Name     string `json:"name"`
			Version  string `json:"version"`
			Latest   string `json:"latest"`
			Homepage string `json:"homepage"`
			Source   string `json:"source"`
		} `json:"installed"`
	}
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		return nil, fmt.Errorf("parse composer outdated json: %w", err)
	}

	updates := make([]core.Update, 0, len(parsed.Installed))
	for _, pkg := range parsed.Installed {
		cur := strings.TrimPrefix(pkg.Version, "v")
		lat := strings.TrimPrefix(pkg.Latest, "v")
		if lat == "" || cur == lat {
			continue
		}
		repo := ""
		if strings.Contains(pkg.Source, "github.com/") {
			repo = pkg.Source
		} else if strings.Contains(pkg.Homepage, "github.com/") {
			repo = pkg.Homepage
		}
		u := core.Update{
			ProviderID:     p.ID(),
			ProviderName:   p.Name(),
			Name:           pkg.Name,
			CurrentVersion: cur,
			LatestVersion:  lat,
			Bump:           semver.ClassifyBump(cur, lat),
			Homepage:       pkg.Homepage,
			RepoURL:        repo,
		}
		u.Command = p.UpgradeCommand(u)
		updates = append(updates, u)
	}
	return updates, nil
}

func (p *ComposerProvider) UpgradeCommand(upd core.Update) []string {
	if upd.Bump == core.BumpMajor {
		return []string{"composer", "global", "require", upd.Name}
	}
	return []string{"composer", "global", "update", upd.Name}
}

func (p *ComposerProvider) Upgrade(ctx context.Context, upd core.Update, onOutput func(string)) error {
	args := p.UpgradeCommand(upd)
	return p.runner.RunStream(ctx, onOutput, args[0], args[1:]...)
}
