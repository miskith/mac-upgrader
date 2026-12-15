package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/semver"
)

// NPMProvider manages global npm packages.
type NPMProvider struct {
	runner detect.Runner
}

func NewNPMProvider(runner detect.Runner) *NPMProvider {
	return &NPMProvider{runner: runner}
}

func (p *NPMProvider) ID() string              { return "npm" }
func (p *NPMProvider) Name() string            { return "npm (global)" }
func (p *NPMProvider) Category() core.Category { return core.CategoryJavaScript }
func (p *NPMProvider) Description() string     { return "Globally installed npm packages" }

func (p *NPMProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("npm")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, _ := p.runner.Run(ctx, "npm", "--version")
	return core.Detection{
		Available:  true,
		BinaryPath: path,
		Version:    detect.FirstLine(res.Stdout),
	}
}

func (p *NPMProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	// npm outdated returns exit code 1 when outdated packages exist.
	res, err := p.runner.Run(ctx, "npm", "outdated", "-g", "--json")
	stdout := strings.TrimSpace(res.Stdout)
	if stdout == "" {
		if err != nil && res.ExitCode != 1 {
			return nil, fmt.Errorf("npm outdated failed: %s", strings.TrimSpace(res.Stderr))
		}
		return nil, nil
	}

	var parsed map[string]struct {
		Current string `json:"current"`
		Wanted  string `json:"wanted"`
		Latest  string `json:"latest"`
	}
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		return nil, fmt.Errorf("parse npm outdated json: %w", err)
	}

	updates := make([]core.Update, 0, len(parsed))
	for name, info := range parsed {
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
			Homepage:       "https://www.npmjs.com/package/" + name,
		}
		u.Command = p.UpgradeCommand(u)
		updates = append(updates, u)
	}
	return updates, nil
}

func (p *NPMProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"npm", "install", "-g", upd.Name + "@latest"}
}

func (p *NPMProvider) Upgrade(ctx context.Context, upd core.Update, onOutput func(string)) error {
	args := p.UpgradeCommand(upd)
	return p.runner.RunStream(ctx, onOutput, args[0], args[1:]...)
}

// PNPMProvider manages global pnpm packages.
type PNPMProvider struct {
	runner detect.Runner
}

func NewPNPMProvider(runner detect.Runner) *PNPMProvider {
	return &PNPMProvider{runner: runner}
}

func (p *PNPMProvider) ID() string              { return "pnpm" }
func (p *PNPMProvider) Name() string            { return "pnpm (global)" }
func (p *PNPMProvider) Category() core.Category { return core.CategoryJavaScript }
func (p *PNPMProvider) Description() string     { return "Globally installed pnpm packages" }

func (p *PNPMProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("pnpm")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, _ := p.runner.Run(ctx, "pnpm", "--version")
	return core.Detection{
		Available:  true,
		BinaryPath: path,
		Version:    detect.FirstLine(res.Stdout),
	}
}

func (p *PNPMProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	res, err := p.runner.Run(ctx, "pnpm", "outdated", "-g", "--format", "json")
	stdout := strings.TrimSpace(res.Stdout)
	if stdout == "" || stdout == "{}" || stdout == "[]" {
		if err != nil && res.ExitCode != 1 {
			// pnpm exits non-zero when no global dir exists yet; treat as no updates.
			if strings.Contains(strings.ToLower(res.Stderr), "no global") || strings.Contains(strings.ToLower(res.Stderr), "enoent") {
				return nil, nil
			}
			return nil, fmt.Errorf("pnpm outdated failed: %s", strings.TrimSpace(res.Stderr))
		}
		return nil, nil
	}

	var parsed map[string]struct {
		Current string `json:"current"`
		Latest  string `json:"latest"`
	}
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		return nil, fmt.Errorf("parse pnpm outdated json: %w", err)
	}

	updates := make([]core.Update, 0, len(parsed))
	for name, info := range parsed {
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
			Homepage:       "https://www.npmjs.com/package/" + name,
		}
		u.Command = p.UpgradeCommand(u)
		updates = append(updates, u)
	}
	return updates, nil
}

func (p *PNPMProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"pnpm", "update", "-g", "--latest", upd.Name}
}

func (p *PNPMProvider) Upgrade(ctx context.Context, upd core.Update, onOutput func(string)) error {
	args := p.UpgradeCommand(upd)
	return p.runner.RunStream(ctx, onOutput, args[0], args[1:]...)
}

// YarnProvider manages global Yarn Classic (1.x) packages.
type YarnProvider struct {
	runner detect.Runner
}

func NewYarnProvider(runner detect.Runner) *YarnProvider {
	return &YarnProvider{runner: runner}
}

func (p *YarnProvider) ID() string              { return "yarn" }
func (p *YarnProvider) Name() string            { return "Yarn (global)" }
func (p *YarnProvider) Category() core.Category { return core.CategoryJavaScript }
func (p *YarnProvider) Description() string     { return "Globally installed Yarn packages" }

func (p *YarnProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("yarn")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, runErr := p.runner.Run(ctx, "yarn", "--version")
	ver := detect.FirstLine(res.Stdout)
	note := ""
	if runErr != nil && strings.Contains(strings.ToLower(res.Stderr), "corepack") {
		note = "Corepack shim (Yarn not downloaded yet)"
		ver = ""
	} else if v, ok := semver.Parse(ver); ok && v.Major >= 2 {
		note = "Yarn Berry (2+) has no global package store"
	}
	return core.Detection{
		Available:  true,
		BinaryPath: path,
		Version:    ver,
		Note:       note,
	}
}

func (p *YarnProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	det := p.Detect(ctx)
	if !det.Available {
		return nil, nil
	}
	if v, ok := semver.Parse(det.Version); ok && v.Major >= 2 {
		return nil, nil
	}

	// Find yarn global directory and run outdated there.
	dirRes, err := p.runner.Run(ctx, "yarn", "global", "dir")
	if err != nil {
		return nil, nil
	}
	globalDir := detect.FirstLine(dirRes.Stdout)
	if globalDir == "" {
		return nil, nil
	}
	res, err := p.runner.Run(ctx, "yarn", "--cwd", globalDir, "outdated", "--json")
	if strings.TrimSpace(res.Stdout) == "" {
		if err != nil && res.ExitCode != 1 {
			return nil, fmt.Errorf("yarn outdated failed: %s", strings.TrimSpace(res.Stderr))
		}
		return nil, nil
	}

	var updates []core.Update
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var msg struct {
			Type string `json:"type"`
			Data struct {
				Body [][]string `json:"body"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil || msg.Type != "table" {
			continue
		}
		for _, row := range msg.Data.Body {
			if len(row) < 4 {
				continue
			}
			name, cur, lat := row[0], row[1], row[3]
			if lat == "" || cur == lat {
				continue
			}
			u := core.Update{
				ProviderID:     p.ID(),
				ProviderName:   p.Name(),
				Name:           name,
				CurrentVersion: cur,
				LatestVersion:  lat,
				Bump:           semver.ClassifyBump(cur, lat),
				Homepage:       "https://www.npmjs.com/package/" + name,
			}
			u.Command = p.UpgradeCommand(u)
			updates = append(updates, u)
		}
	}
	return updates, nil
}

func (p *YarnProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"yarn", "global", "add", upd.Name + "@latest"}
}

func (p *YarnProvider) Upgrade(ctx context.Context, upd core.Update, onOutput func(string)) error {
	args := p.UpgradeCommand(upd)
	return p.runner.RunStream(ctx, onOutput, args[0], args[1:]...)
}

// BunProvider manages Bun runtime updates (when not brew-managed) and global Bun packages.
type BunProvider struct {
	runner detect.Runner
	client *http.Client
}

func NewBunProvider(runner detect.Runner, client *http.Client) *BunProvider {
	return &BunProvider{runner: runner, client: client}
}

func (p *BunProvider) ID() string              { return "bun" }
func (p *BunProvider) Name() string            { return "Bun" }
func (p *BunProvider) Category() core.Category { return core.CategoryJavaScript }
func (p *BunProvider) Description() string     { return "Bun runtime and global packages" }

func (p *BunProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("bun")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, _ := p.runner.Run(ctx, "bun", "--version")
	brewManaged := detect.IsBrewManaged(p.runner, path)
	note := ""
	if brewManaged {
		note = "bun binary managed by Homebrew; checking global packages only"
	}
	return core.Detection{
		Available:   true,
		BinaryPath:  path,
		Version:     detect.FirstLine(res.Stdout),
		BrewManaged: brewManaged,
		Note:        note,
	}
}

func (p *BunProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	det := p.Detect(ctx)
	if !det.Available {
		return nil, nil
	}

	var updates []core.Update
	if !det.BrewManaged && det.Version != "" {
		var rel struct {
			TagName string `json:"tag_name"`
			HTMLURL string `json:"html_url"`
		}
		if err := fetchJSON(ctx, p.client, "https://api.github.com/repos/oven-sh/bun/releases/latest", &rel); err == nil {
			latest := strings.TrimPrefix(rel.TagName, "bun-v")
			latest = strings.TrimPrefix(latest, "v")
			curV, ok1 := semver.Parse(det.Version)
			latV, ok2 := semver.Parse(latest)
			if ok1 && ok2 && semver.Compare(latV, curV) > 0 {
				u := core.Update{
					ProviderID:     p.ID(),
					ProviderName:   p.Name(),
					Name:           "bun (runtime)",
					TargetID:       "self",
					CurrentVersion: det.Version,
					LatestVersion:  latest,
					Bump:           semver.ClassifyBump(det.Version, latest),
					Homepage:       "https://bun.sh",
					RepoURL:        "https://github.com/oven-sh/bun",
					Metadata:       map[string]string{"kind": "self"},
				}
				u.Command = p.UpgradeCommand(u)
				updates = append(updates, u)
			}
		}
	}

	// Check ~/.bun/install/global/package.json if present.
	home := p.runner.Env("HOME")
	if home != "" {
		pkgPath := filepath.Join(home, ".bun", "install", "global", "package.json")
		if raw, err := p.runner.ReadFile(pkgPath); err == nil {
			var pkgJSON struct {
				Dependencies map[string]string `json:"dependencies"`
			}
			if json.Unmarshal(raw, &pkgJSON) == nil {
				for name, verSpec := range pkgJSON.Dependencies {
					cur := strings.TrimLeft(verSpec, "^~>=< ")
					var reg struct {
						Version string `json:"version"`
					}
					if err := fetchJSON(ctx, p.client, "https://registry.npmjs.org/"+name+"/latest", &reg); err != nil {
						continue
					}
					curV, ok1 := semver.Parse(cur)
					latV, ok2 := semver.Parse(reg.Version)
					if ok1 && ok2 && semver.Compare(latV, curV) > 0 {
						u := core.Update{
							ProviderID:     p.ID(),
							ProviderName:   p.Name(),
							Name:           name,
							CurrentVersion: cur,
							LatestVersion:  reg.Version,
							Bump:           semver.ClassifyBump(cur, reg.Version),
							Homepage:       "https://www.npmjs.com/package/" + name,
							Metadata:       map[string]string{"kind": "pkg"},
						}
						u.Command = p.UpgradeCommand(u)
						updates = append(updates, u)
					}
				}
			}
		}
	}
	return updates, nil
}

func (p *BunProvider) UpgradeCommand(upd core.Update) []string {
	if upd.Metadata != nil && upd.Metadata["kind"] == "self" {
		return []string{"bun", "upgrade"}
	}
	return []string{"bun", "update", "-g", "--latest", upd.Name}
}

func (p *BunProvider) Upgrade(ctx context.Context, upd core.Update, onOutput func(string)) error {
	args := p.UpgradeCommand(upd)
	return p.runner.RunStream(ctx, onOutput, args[0], args[1:]...)
}
