package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"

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
		if err != nil && (res.ExitCode != 1 || strings.TrimSpace(res.Stderr) != "") {
			return nil, formatCmdErr("npm outdated", res, err)
		}
		return nil, nil
	}

	// Detect npm JSON error payload (e.g. {"error": {"code": "ENOTFOUND", "summary": "..."}}).
	var errEnvelope struct {
		Error *struct {
			Code    string `json:"code"`
			Summary string `json:"summary"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(stdout), &errEnvelope) == nil && errEnvelope.Error != nil && (errEnvelope.Error.Code != "" || errEnvelope.Error.Summary != "") {
		return nil, fmt.Errorf("npm outdated: %s (%s)", errEnvelope.Error.Summary, errEnvelope.Error.Code)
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
		bump := semver.ClassifyBump(info.Current, info.Latest)
		safeVer, safeCmd := safeTarget(info.Current, info.Wanted, info.Latest, bump, []string{"npm", "install", "-g", name + "@" + info.Wanted})
		updates = append(updates, core.Update{
			ProviderID:     p.ID(),
			ProviderName:   p.Name(),
			Name:           name,
			CurrentVersion: info.Current,
			LatestVersion:  info.Latest,
			SafeVersion:    safeVer,
			SafeCommand:    safeCmd,
			Bump:           bump,
			Homepage:       "https://www.npmjs.com/package/" + name,
		})
	}
	return updates, nil
}

func (p *NPMProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"npm", "install", "-g", upd.Name + "@latest"}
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
		if err != nil {
			if strings.Contains(strings.ToLower(res.Stderr), "no global") || strings.Contains(strings.ToLower(res.Stderr), "enoent") {
				return nil, nil
			}
			if res.ExitCode != 1 || strings.TrimSpace(res.Stderr) != "" {
				return nil, formatCmdErr("pnpm outdated", res, err)
			}
		}
		return nil, nil
	}

	var parsed map[string]struct {
		Current string `json:"current"`
		Wanted  string `json:"wanted"`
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
		bump := semver.ClassifyBump(info.Current, info.Latest)
		safeVer, safeCmd := safeTarget(info.Current, info.Wanted, info.Latest, bump, []string{"pnpm", "add", "-g", name + "@" + info.Wanted})
		updates = append(updates, core.Update{
			ProviderID:     p.ID(),
			ProviderName:   p.Name(),
			Name:           name,
			CurrentVersion: info.Current,
			LatestVersion:  info.Latest,
			SafeVersion:    safeVer,
			SafeCommand:    safeCmd,
			Bump:           bump,
			Homepage:       "https://www.npmjs.com/package/" + name,
		})
	}
	return updates, nil
}

func (p *PNPMProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"pnpm", "update", "-g", "--latest", upd.Name}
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

func (p *YarnProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("yarn")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, runErr := p.runner.Run(ctx, "yarn", "--version")
	ver := detect.FirstLine(res.Stdout)
	// Hide Yarn when it's an unactivated Corepack shim or Yarn Berry (2+),
	// which has no global package store.
	if runErr != nil || ver == "" {
		return core.Detection{Available: false}
	}
	if v, ok := semver.Parse(ver); ok && v.Major >= 2 {
		return core.Detection{Available: false}
	}
	return core.Detection{
		Available:  true,
		BinaryPath: path,
		Version:    ver,
	}
}

func (p *YarnProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	det := p.Detect(ctx)
	if !det.Available || det.Version == "" {
		return nil, nil
	}
	if v, ok := semver.Parse(det.Version); ok && v.Major >= 2 {
		return nil, nil
	}

	dirRes, err := p.runner.Run(ctx, "yarn", "global", "dir")
	if err != nil {
		return nil, formatCmdErr("yarn global dir", dirRes, err)
	}
	globalDir := detect.FirstLine(dirRes.Stdout)
	if globalDir == "" {
		return nil, nil
	}
	res, err := p.runner.Run(ctx, "yarn", "--cwd", globalDir, "outdated", "--json")
	if strings.TrimSpace(res.Stdout) == "" {
		if err != nil && (res.ExitCode != 1 || strings.TrimSpace(res.Stderr) != "") {
			return nil, formatCmdErr("yarn outdated", res, err)
		}
		return nil, nil
	}

	var updates []core.Update
	var sawTable bool
	var yarnErrMsg string
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var header struct {
			Type string          `json:"type"`
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal([]byte(line), &header); err != nil {
			continue
		}
		if header.Type == "error" && yarnErrMsg == "" {
			var errText string
			if json.Unmarshal(header.Data, &errText) == nil && errText != "" {
				yarnErrMsg = errText
			}
			continue
		}
		if header.Type != "table" {
			continue
		}
		var table struct {
			Body [][]string `json:"body"`
		}
		if err := json.Unmarshal(header.Data, &table); err != nil {
			continue
		}
		sawTable = true
		for _, row := range table.Body {
			if len(row) < 4 {
				continue
			}
			name, cur, wanted, lat := row[0], row[1], row[2], row[3]
			if lat == "" || cur == lat {
				continue
			}
			bump := semver.ClassifyBump(cur, lat)
			safeVer, safeCmd := safeTarget(cur, wanted, lat, bump, []string{"yarn", "global", "add", name + "@" + wanted})
			updates = append(updates, core.Update{
				ProviderID:     p.ID(),
				ProviderName:   p.Name(),
				Name:           name,
				CurrentVersion: cur,
				LatestVersion:  lat,
				SafeVersion:    safeVer,
				SafeCommand:    safeCmd,
				Bump:           bump,
				Homepage:       "https://www.npmjs.com/package/" + name,
			})
		}
	}
	if !sawTable {
		if yarnErrMsg != "" {
			return nil, fmt.Errorf("yarn outdated: %s", yarnErrMsg)
		}
		if err != nil && res.ExitCode != 1 {
			return nil, formatCmdErr("yarn outdated", res, err)
		}
	}
	return updates, nil
}

func (p *YarnProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"yarn", "global", "add", upd.Name + "@latest"}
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
	var firstErr error
	var mu sync.Mutex
	var wg sync.WaitGroup

	if !det.BrewManaged && det.Version != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var rel struct {
				TagName string `json:"tag_name"`
			}
			if err := fetchJSON(ctx, p.client, "https://api.github.com/repos/oven-sh/bun/releases/latest", &rel); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			latest := strings.TrimPrefix(rel.TagName, "bun-v")
			latest = strings.TrimPrefix(latest, "v")
			curV, ok1 := semver.Parse(det.Version)
			latV, ok2 := semver.Parse(latest)
			if ok1 && ok2 && semver.Compare(latV, curV) > 0 {
				mu.Lock()
				updates = append(updates, core.Update{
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
				})
				mu.Unlock()
			}
		}()
	}

	// Check ~/.bun/install/global/package.json concurrently if present.
	home := p.runner.Env("HOME")
	if home != "" {
		pkgPath := filepath.Join(home, ".bun", "install", "global", "package.json")
		if raw, err := p.runner.ReadFile(pkgPath); err == nil {
			var pkgJSON struct {
				Dependencies map[string]string `json:"dependencies"`
			}
			if json.Unmarshal(raw, &pkgJSON) == nil {
				sem := make(chan struct{}, 6)
				for name, verSpec := range pkgJSON.Dependencies {
					cur := strings.TrimLeft(verSpec, "^~>=< ")
					wg.Add(1)
					go func(pkgName, current string) {
						defer wg.Done()
						sem <- struct{}{}
						defer func() { <-sem }()

						latest, err := fetchNPMLatestVersion(ctx, p.client, pkgName)
						if err != nil {
							if !isNotFoundErr(err) {
								mu.Lock()
								if firstErr == nil {
									firstErr = err
								}
								mu.Unlock()
							}
							return
						}
						if latest == "" {
							return
						}
						curV, ok1 := semver.Parse(current)
						latV, ok2 := semver.Parse(latest)
						if ok1 && ok2 && semver.Compare(latV, curV) > 0 {
							mu.Lock()
							updates = append(updates, core.Update{
								ProviderID:     p.ID(),
								ProviderName:   p.Name(),
								Name:           pkgName,
								CurrentVersion: current,
								LatestVersion:  latest,
								Bump:           semver.ClassifyBump(current, latest),
								Homepage:       "https://www.npmjs.com/package/" + pkgName,
								Metadata:       map[string]string{"kind": "pkg"},
							})
							mu.Unlock()
						}
					}(name, cur)
				}
			}
		}
	}

	wg.Wait()
	if len(updates) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return updates, nil
}

func fetchNPMLatestVersion(ctx context.Context, client *http.Client, pkg string) (string, error) {
	if strings.HasPrefix(pkg, "@") {
		// Scoped packages do not support `/latest`; request abbreviated packument to avoid multi-MB downloads.
		var packument struct {
			DistTags map[string]string `json:"dist-tags"`
		}
		u := "https://registry.npmjs.org/" + url.PathEscape(pkg)
		if err := fetchJSONWithAccept(ctx, client, u, "application/vnd.npm.install-v1+json", &packument); err != nil {
			return "", err
		}
		return packument.DistTags["latest"], nil
	}
	var reg struct {
		Version string `json:"version"`
	}
	u := "https://registry.npmjs.org/" + url.PathEscape(pkg) + "/latest"
	if err := fetchJSON(ctx, client, u, &reg); err != nil {
		return "", err
	}
	return reg.Version, nil
}

func (p *BunProvider) UpgradeCommand(upd core.Update) []string {
	if upd.Metadata != nil && upd.Metadata["kind"] == "self" {
		return []string{"bun", "upgrade"}
	}
	return []string{"bun", "update", "-g", "--latest", upd.Name}
}

func safeTarget(current, wanted, latest string, bump core.BumpType, cmd []string) (string, []string) {
	if bump != core.BumpMajor || wanted == "" || wanted == current || wanted == latest {
		return "", nil
	}
	curV, ok1 := semver.Parse(current)
	wanV, ok2 := semver.Parse(wanted)
	if !ok1 || !ok2 || wanV.Major != curV.Major || semver.Compare(wanV, curV) <= 0 {
		return "", nil
	}
	return wanted, cmd
}
