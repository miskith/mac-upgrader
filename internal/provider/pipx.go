package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/semver"
)

// PipxProvider manages Python CLI applications installed via pipx.
type PipxProvider struct {
	runner detect.Runner
	client *http.Client
}

func NewPipxProvider(runner detect.Runner, client *http.Client) *PipxProvider {
	return &PipxProvider{runner: runner, client: client}
}

func (p *PipxProvider) ID() string              { return "pipx" }
func (p *PipxProvider) Name() string            { return "pipx" }
func (p *PipxProvider) Category() core.Category { return core.CategoryPython }
func (p *PipxProvider) Description() string     { return "Isolated Python CLI applications installed via pipx" }

func (p *PipxProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("pipx")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, _ := p.runner.Run(ctx, "pipx", "--version")
	return core.Detection{
		Available:   true,
		BinaryPath:  path,
		Version:     detect.FirstLine(res.Stdout),
		BrewManaged: detect.IsBrewManaged(p.runner, path),
	}
}

func (p *PipxProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	res, err := p.runner.Run(ctx, "pipx", "list", "--json")
	if err != nil {
		return nil, fmt.Errorf("pipx list failed: %s", strings.TrimSpace(res.Stderr))
	}
	if strings.TrimSpace(res.Stdout) == "" {
		return nil, nil
	}

	var parsed struct {
		Venvs map[string]struct {
			Metadata struct {
				MainPackage struct {
					Package        string `json:"package"`
					PackageVersion string `json:"package_version"`
				} `json:"main_package"`
			} `json:"metadata"`
		} `json:"venvs"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &parsed); err != nil {
		return nil, fmt.Errorf("parse pipx list json: %w", err)
	}

	var updates []core.Update
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)

	for venvName, venv := range parsed.Venvs {
		pkgName := venv.Metadata.MainPackage.Package
		if pkgName == "" {
			pkgName = venvName
		}
		cur := venv.Metadata.MainPackage.PackageVersion
		if cur == "" {
			continue
		}
		wg.Add(1)
		go func(name, current string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			latest, homepage, repo, err := fetchPyPILatest(ctx, p.client, name)
			if err != nil || latest == "" {
				return
			}
			curV, ok1 := semver.Parse(current)
			latV, ok2 := semver.Parse(latest)
			if ok1 && ok2 && semver.Compare(latV, curV) > 0 {
				u := core.Update{
					ProviderID:     p.ID(),
					ProviderName:   p.Name(),
					Name:           name,
					CurrentVersion: current,
					LatestVersion:  latest,
					Bump:           semver.ClassifyBump(current, latest),
					Homepage:       homepage,
					RepoURL:        repo,
				}
				u.Command = p.UpgradeCommand(u)
				mu.Lock()
				updates = append(updates, u)
				mu.Unlock()
			}
		}(pkgName, cur)
	}
	wg.Wait()
	return updates, nil
}

func (p *PipxProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"pipx", "upgrade", upd.Name}
}

func (p *PipxProvider) Upgrade(ctx context.Context, upd core.Update, onOutput func(string)) error {
	args := p.UpgradeCommand(upd)
	return p.runner.RunStream(ctx, onOutput, args[0], args[1:]...)
}
