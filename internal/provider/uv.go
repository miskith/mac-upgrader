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

// UVProvider manages Python tools installed with uv (and uv itself when not Homebrew-managed).
type UVProvider struct {
	runner detect.Runner
	client *http.Client
}

func NewUVProvider(runner detect.Runner, client *http.Client) *UVProvider {
	return &UVProvider{runner: runner, client: client}
}

func (p *UVProvider) ID() string              { return "uv" }
func (p *UVProvider) Name() string            { return "uv (Python Tools)" }
func (p *UVProvider) Category() core.Category { return core.CategoryPython }

func (p *UVProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("uv")
	if err != nil {
		return core.Detection{Available: false}
	}
	res, _ := p.runner.Run(ctx, "uv", "--version")
	ver := parseUVVersion(res.Stdout)
	brewManaged := detect.IsBrewManaged(p.runner, path) || strings.Contains(strings.ToLower(res.Stdout), "homebrew")
	note := ""
	if brewManaged {
		note = "uv binary managed by Homebrew; checking uv tools only"
	}
	return core.Detection{
		Available:   true,
		BinaryPath:  path,
		Version:     ver,
		BrewManaged: brewManaged,
		Note:        note,
	}
}

func (p *UVProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	det := p.Detect(ctx)
	if !det.Available {
		return nil, nil
	}

	res, toolErr := p.runner.Run(ctx, "uv", "tool", "list")
	if toolErr != nil && det.BrewManaged {
		return nil, formatCmdErr("uv tool list", res, toolErr)
	}

	var updates []core.Update
	var firstErr error
	var mu sync.Mutex
	var wg sync.WaitGroup

	// Check uv self-update only when not managed by Homebrew.
	if !det.BrewManaged && det.Version != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			latest, _, homepage, repo, err := fetchPyPILatest(ctx, p.client, "uv", det.Version)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			if latest == "" {
				return
			}
			curV, ok1 := semver.Parse(det.Version)
			latV, ok2 := semver.Parse(latest)
			if ok1 && ok2 && semver.Compare(latV, curV) > 0 {
				mu.Lock()
				updates = append(updates, core.Update{
					ProviderID:     p.ID(),
					ProviderName:   p.Name(),
					Name:           "uv (self)",
					TargetID:       "self",
					CurrentVersion: det.Version,
					LatestVersion:  latest,
					Bump:           semver.ClassifyBump(det.Version, latest),
					Homepage:       homepage,
					RepoURL:        repo,
					Metadata:       map[string]string{"kind": "self"},
				})
				mu.Unlock()
			}
		}()
	}

	if toolErr == nil {
		tools := parseUVToolList(res.Stdout)
		sem := make(chan struct{}, 6)
		for _, tool := range tools {
			wg.Add(1)
			go func(name, current string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				latest, safeVer, homepage, repo, err := fetchPyPILatest(ctx, p.client, name, current)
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
					var safeCmd []string
					if safeVer != "" {
						safeCmd = []string{"uv", "tool", "upgrade", name + "==" + safeVer}
					}
					mu.Lock()
					updates = append(updates, core.Update{
						ProviderID:     p.ID(),
						ProviderName:   p.Name(),
						Name:           name,
						CurrentVersion: current,
						LatestVersion:  latest,
						SafeVersion:    safeVer,
						SafeCommand:    safeCmd,
						Bump:           semver.ClassifyBump(current, latest),
						Homepage:       homepage,
						RepoURL:        repo,
						Metadata:       map[string]string{"kind": "tool"},
					})
					mu.Unlock()
				}
			}(tool.name, tool.version)
		}
	}

	wg.Wait()
	if toolErr != nil && len(updates) == 0 {
		return nil, formatCmdErr("uv tool list", res, toolErr)
	}
	if len(updates) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return updates, nil
}

func (p *UVProvider) UpgradeCommand(upd core.Update) []string {
	if upd.Metadata != nil && upd.Metadata["kind"] == "self" {
		return []string{"uv", "self", "update"}
	}
	if upd.LatestVersion != "" {
		return []string{"uv", "tool", "upgrade", upd.Name + ">=" + upd.LatestVersion}
	}
	return []string{"uv", "tool", "upgrade", upd.Name}
}

func parseUVVersion(out string) string {
	fields := strings.Fields(detect.FirstLine(out))
	if len(fields) >= 2 && fields[0] == "uv" {
		return strings.TrimPrefix(fields[1], "v")
	}
	return ""
}

type uvToolEntry struct {
	name    string
	version string
}

func parseUVToolList(out string) []uvToolEntry {
	var tools []uvToolEntry
	for _, line := range strings.Split(out, "\n") {
		if line == "" || strings.HasPrefix(line, "-") || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "no tools installed") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		ver := strings.TrimPrefix(fields[1], "v")
		if _, ok := semver.Parse(ver); !ok {
			continue
		}
		tools = append(tools, uvToolEntry{name: fields[0], version: ver})
	}
	return tools
}
