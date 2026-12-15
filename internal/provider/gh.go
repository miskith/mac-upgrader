package provider

import (
	"context"
	"net/http"
	"strings"
	"sync"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/semver"
)

// GHProvider manages GitHub CLI (gh) extensions.
type GHProvider struct {
	runner detect.Runner
	client *http.Client
}

func NewGHProvider(runner detect.Runner, client *http.Client) *GHProvider {
	return &GHProvider{runner: runner, client: client}
}

func (p *GHProvider) ID() string              { return "gh" }
func (p *GHProvider) Name() string            { return "GitHub CLI Extensions" }
func (p *GHProvider) Category() core.Category { return core.CategoryCLI }
func (p *GHProvider) Description() string     { return "Extensions installed for the GitHub CLI (gh)" }

func (p *GHProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("gh")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, _ := p.runner.Run(ctx, "gh", "--version")
	ver := ""
	if fields := strings.Fields(detect.FirstLine(res.Stdout)); len(fields) >= 3 {
		ver = fields[2]
	}
	return core.Detection{
		Available:   true,
		BinaryPath:  path,
		Version:     ver,
		BrewManaged: detect.IsBrewManaged(p.runner, path),
	}
}

func (p *GHProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	res, err := p.runner.Run(ctx, "gh", "extension", "list")
	if err != nil || strings.TrimSpace(res.Stdout) == "" {
		return nil, nil
	}

	type extEntry struct {
		name    string
		repo    string
		version string
	}
	var exts []extEntry
	for _, line := range strings.Split(res.Stdout, "\n") {
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		name := strings.TrimSpace(parts[0])
		repo := strings.TrimSpace(parts[1])
		ver := strings.TrimPrefix(strings.TrimSpace(parts[2]), "v")
		if name == "" || !strings.Contains(repo, "/") {
			continue
		}
		exts = append(exts, extEntry{name: name, repo: repo, version: ver})
	}
	if len(exts) == 0 {
		return nil, nil
	}

	var updates []core.Update
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)

	for _, ext := range exts {
		wg.Add(1)
		go func(e extEntry) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			var rel struct {
				TagName string `json:"tag_name"`
			}
			u := "https://api.github.com/repos/" + e.repo + "/releases/latest"
			if err := fetchJSON(ctx, p.client, u, &rel); err != nil || rel.TagName == "" {
				return
			}
			latest := strings.TrimPrefix(rel.TagName, "v")
			curV, ok1 := semver.Parse(e.version)
			latV, ok2 := semver.Parse(latest)
			if ok1 && ok2 && semver.Compare(latV, curV) > 0 {
				shortName := strings.TrimPrefix(e.name, "gh ")
				upd := core.Update{
					ProviderID:     p.ID(),
					ProviderName:   p.Name(),
					Name:           e.name,
					TargetID:       shortName,
					CurrentVersion: e.version,
					LatestVersion:  latest,
					Bump:           semver.ClassifyBump(e.version, latest),
					Homepage:       "https://github.com/" + e.repo,
					RepoURL:        "https://github.com/" + e.repo,
				}
				upd.Command = p.UpgradeCommand(upd)
				mu.Lock()
				updates = append(updates, upd)
				mu.Unlock()
			}
		}(ext)
	}
	wg.Wait()
	return updates, nil
}

func (p *GHProvider) UpgradeCommand(upd core.Update) []string {
	target := upd.TargetID
	if target == "" {
		target = upd.Name
	}
	return []string{"gh", "extension", "upgrade", target}
}

func (p *GHProvider) Upgrade(ctx context.Context, upd core.Update, onOutput func(string)) error {
	args := p.UpgradeCommand(upd)
	return p.runner.RunStream(ctx, onOutput, args[0], args[1:]...)
}
