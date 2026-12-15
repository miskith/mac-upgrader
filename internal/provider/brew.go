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

type brewOutdatedResponse struct {
	Formulae []struct {
		Name              string   `json:"name"`
		InstalledVersions []string `json:"installed_versions"`
		CurrentVersion    string   `json:"current_version"`
		Pinned            bool     `json:"pinned"`
	} `json:"formulae"`
	Casks []struct {
		Name              string `json:"name"`
		InstalledVersions any    `json:"installed_versions"`
		CurrentVersion    string `json:"current_version"`
	} `json:"casks"`
}

type brewInfoResponse struct {
	Formulae []struct {
		Name     string `json:"name"`
		Homepage string `json:"homepage"`
		URLs     struct {
			Stable struct {
				URL string `json:"url"`
			} `json:"stable"`
		} `json:"urls"`
	} `json:"formulae"`
	Casks []struct {
		Token    string `json:"token"`
		Homepage string `json:"homepage"`
		URL      string `json:"url"`
	} `json:"casks"`
}

// BrewFormulaProvider manages outdated Homebrew formulae.
type BrewFormulaProvider struct {
	runner detect.Runner
}

func NewBrewFormulaProvider(runner detect.Runner) *BrewFormulaProvider {
	return &BrewFormulaProvider{runner: runner}
}

func (p *BrewFormulaProvider) ID() string              { return "brew-formula" }
func (p *BrewFormulaProvider) Name() string            { return "Homebrew Formulae" }
func (p *BrewFormulaProvider) Category() core.Category { return core.CategorySystem }
func (p *BrewFormulaProvider) Description() string     { return "CLI tools and libraries installed via Homebrew" }

func (p *BrewFormulaProvider) Detect(ctx context.Context) core.Detection {
	return detectBrew(ctx, p.runner)
}

func (p *BrewFormulaProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	res, err := p.runner.Run(ctx, "brew", "outdated", "--formula", "--json=v2")
	if err != nil {
		return nil, fmt.Errorf("brew outdated --formula failed: %s", strings.TrimSpace(res.Stderr))
	}

	var parsed brewOutdatedResponse
	if err := json.Unmarshal([]byte(res.Stdout), &parsed); err != nil {
		return nil, fmt.Errorf("parse brew formula json: %w", err)
	}

	updates := make([]core.Update, 0, len(parsed.Formulae))
	names := make([]string, 0, len(parsed.Formulae))
	for _, f := range parsed.Formulae {
		if f.Pinned {
			continue
		}
		cur := ""
		if len(f.InstalledVersions) > 0 {
			cur = f.InstalledVersions[len(f.InstalledVersions)-1]
		}
		u := core.Update{
			ProviderID:     p.ID(),
			ProviderName:   p.Name(),
			Name:           f.Name,
			CurrentVersion: cur,
			LatestVersion:  f.CurrentVersion,
			Bump:           semver.ClassifyBump(cur, f.CurrentVersion),
		}
		u.Command = p.UpgradeCommand(u)
		updates = append(updates, u)
		names = append(names, f.Name)
	}

	if len(names) > 0 {
		enrichBrewFormulaMetadata(ctx, p.runner, names, updates)
	}
	return updates, nil
}

func (p *BrewFormulaProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"brew", "upgrade", "--formula", upd.Name}
}

func (p *BrewFormulaProvider) Upgrade(ctx context.Context, upd core.Update, onOutput func(string)) error {
	args := p.UpgradeCommand(upd)
	return p.runner.RunStream(ctx, onOutput, args[0], args[1:]...)
}

// BrewCaskProvider manages outdated Homebrew GUI apps / casks.
type BrewCaskProvider struct {
	runner detect.Runner
}

func NewBrewCaskProvider(runner detect.Runner) *BrewCaskProvider {
	return &BrewCaskProvider{runner: runner}
}

func (p *BrewCaskProvider) ID() string              { return "brew-cask" }
func (p *BrewCaskProvider) Name() string            { return "Homebrew Casks" }
func (p *BrewCaskProvider) Category() core.Category { return core.CategorySystem }
func (p *BrewCaskProvider) Description() string     { return "macOS GUI apps installed via Homebrew Cask" }

func (p *BrewCaskProvider) Detect(ctx context.Context) core.Detection {
	return detectBrew(ctx, p.runner)
}

func (p *BrewCaskProvider) CheckUpdates(ctx context.Context, opts core.CheckOptions) ([]core.Update, error) {
	args := []string{"outdated", "--cask", "--json=v2"}
	if opts.GreedyCasks {
		args = append(args, "--greedy")
	}

	res, err := p.runner.Run(ctx, "brew", args...)
	if err != nil {
		return nil, fmt.Errorf("brew outdated --cask failed: %s", strings.TrimSpace(res.Stderr))
	}

	var parsed brewOutdatedResponse
	if err := json.Unmarshal([]byte(res.Stdout), &parsed); err != nil {
		return nil, fmt.Errorf("parse brew cask json: %w", err)
	}

	updates := make([]core.Update, 0, len(parsed.Casks))
	names := make([]string, 0, len(parsed.Casks))
	for _, c := range parsed.Casks {
		cur := extractInstalledVersion(c.InstalledVersions)
		u := core.Update{
			ProviderID:     p.ID(),
			ProviderName:   p.Name(),
			Name:           c.Name,
			CurrentVersion: cur,
			LatestVersion:  c.CurrentVersion,
			Bump:           semver.ClassifyBump(cur, c.CurrentVersion),
		}
		u.Command = p.UpgradeCommand(u)
		updates = append(updates, u)
		names = append(names, c.Name)
	}

	if len(names) > 0 {
		enrichBrewCaskMetadata(ctx, p.runner, names, updates)
	}
	return updates, nil
}

func (p *BrewCaskProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"brew", "upgrade", "--cask", upd.Name}
}

func (p *BrewCaskProvider) Upgrade(ctx context.Context, upd core.Update, onOutput func(string)) error {
	args := p.UpgradeCommand(upd)
	return p.runner.RunStream(ctx, onOutput, args[0], args[1:]...)
}

func detectBrew(ctx context.Context, runner detect.Runner) core.Detection {
	path, err := runner.LookPath("brew")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, _ := runner.Run(ctx, "brew", "--version")
	ver := strings.TrimPrefix(detect.FirstLine(res.Stdout), "Homebrew ")
	return core.Detection{
		Available:  true,
		BinaryPath: path,
		Version:    ver,
	}
}

func extractInstalledVersion(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case []any:
		if len(val) > 0 {
			if s, ok := val[len(val)-1].(string); ok {
				return s
			}
		}
	}
	return ""
}

func enrichBrewFormulaMetadata(ctx context.Context, runner detect.Runner, names []string, updates []core.Update) {
	args := append([]string{"info", "--formula", "--json=v2"}, names...)
	res, err := runner.Run(ctx, "brew", args...)
	if err != nil || strings.TrimSpace(res.Stdout) == "" {
		return
	}
	var info brewInfoResponse
	if err := json.Unmarshal([]byte(res.Stdout), &info); err != nil {
		return
	}
	byName := make(map[string]struct{ homepage, repo string }, len(info.Formulae))
	for _, f := range info.Formulae {
		repo := ""
		if strings.Contains(f.URLs.Stable.URL, "github.com/") {
			repo = f.URLs.Stable.URL
		} else if strings.Contains(f.Homepage, "github.com/") {
			repo = f.Homepage
		}
		byName[f.Name] = struct{ homepage, repo string }{homepage: f.Homepage, repo: repo}
	}
	for i := range updates {
		if meta, ok := byName[updates[i].Name]; ok {
			updates[i].Homepage = meta.homepage
			updates[i].RepoURL = meta.repo
		}
	}
}

func enrichBrewCaskMetadata(ctx context.Context, runner detect.Runner, names []string, updates []core.Update) {
	args := append([]string{"info", "--cask", "--json=v2"}, names...)
	res, err := runner.Run(ctx, "brew", args...)
	if err != nil || strings.TrimSpace(res.Stdout) == "" {
		return
	}
	var info brewInfoResponse
	if err := json.Unmarshal([]byte(res.Stdout), &info); err != nil {
		return
	}
	byToken := make(map[string]struct{ homepage, repo string }, len(info.Casks))
	for _, c := range info.Casks {
		repo := ""
		if strings.Contains(c.URL, "github.com/") {
			repo = c.URL
		} else if strings.Contains(c.Homepage, "github.com/") {
			repo = c.Homepage
		}
		byToken[c.Token] = struct{ homepage, repo string }{homepage: c.Homepage, repo: repo}
	}
	for i := range updates {
		if meta, ok := byToken[updates[i].Name]; ok {
			updates[i].Homepage = meta.homepage
			updates[i].RepoURL = meta.repo
		}
	}
}
