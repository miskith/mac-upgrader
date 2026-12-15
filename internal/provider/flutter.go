package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/semver"
)

// FlutterProvider checks and upgrades the Flutter SDK channel.
type FlutterProvider struct {
	runner detect.Runner
	client *http.Client
}

func NewFlutterProvider(runner detect.Runner, client *http.Client) *FlutterProvider {
	return &FlutterProvider{runner: runner, client: client}
}

func (p *FlutterProvider) ID() string              { return "flutter" }
func (p *FlutterProvider) Name() string            { return "Flutter SDK" }
func (p *FlutterProvider) Category() core.Category { return core.CategoryMobile }

func (p *FlutterProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("flutter")
	if err != nil {
		return core.Detection{Available: false}
	}
	// When Flutter is installed via Homebrew Cask, brew-cask owns its upgrades;
	// hide this separate provider so we don't offer a no-op manager.
	if detect.IsBrewManaged(p.runner, path) {
		return core.Detection{Available: false}
	}
	ver, channel := p.readFlutterVersion(ctx, path)
	note := ""
	if channel != "" {
		note = "channel: " + channel
	}
	return core.Detection{
		Available:  true,
		BinaryPath: path,
		Version:    ver,
		Note:       note,
	}
}

func (p *FlutterProvider) readFlutterVersion(ctx context.Context, binPath string) (version, channel string) {
	resolved := binPath
	if r, err := p.runner.EvalSymlinks(binPath); err == nil && r != "" {
		resolved = r
	}
	sdkRoot := filepath.Dir(filepath.Dir(resolved))
	if data, err := p.runner.ReadFile(filepath.Join(sdkRoot, "bin", "cache", "flutter.version.json")); err == nil {
		var fv struct {
			FrameworkVersion string `json:"frameworkVersion"`
			Channel          string `json:"channel"`
		}
		if json.Unmarshal(data, &fv) == nil && fv.FrameworkVersion != "" {
			return fv.FrameworkVersion, fv.Channel
		}
	}
	if data, err := p.runner.ReadFile(filepath.Join(sdkRoot, "version")); err == nil {
		if v := detect.FirstLine(string(data)); v != "" {
			return v, "stable"
		}
	}
	res, err := p.runner.Run(ctx, "flutter", "--version", "--machine")
	if err == nil {
		var fv struct {
			FrameworkVersion string `json:"frameworkVersion"`
			Channel          string `json:"channel"`
		}
		if json.Unmarshal([]byte(res.Stdout), &fv) == nil {
			return fv.FrameworkVersion, fv.Channel
		}
	}
	return "", ""
}

func (p *FlutterProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	path, err := p.runner.LookPath("flutter")
	if err != nil || detect.IsBrewManaged(p.runner, path) {
		return nil, nil
	}
	ver, channel := p.readFlutterVersion(ctx, path)
	if ver == "" {
		return nil, nil
	}
	if channel == "" {
		channel = "stable"
	}

	var manifest struct {
		CurrentRelease map[string]string `json:"current_release"`
		Releases       []struct {
			Hash    string `json:"hash"`
			Channel string `json:"channel"`
			Version string `json:"version"`
		} `json:"releases"`
	}
	const manifestURL = "https://storage.googleapis.com/flutter_infra_release/releases/releases_macos.json"
	if err := fetchJSON(ctx, p.client, manifestURL, &manifest); err != nil {
		return nil, err
	}

	targetHash := manifest.CurrentRelease[channel]
	latest := ""
	for _, r := range manifest.Releases {
		if r.Hash == targetHash {
			latest = strings.TrimPrefix(r.Version, "v")
			break
		}
	}
	if latest == "" {
		return nil, nil
	}

	curV, ok1 := semver.Parse(ver)
	latV, ok2 := semver.Parse(latest)
	if !ok1 || !ok2 || semver.Compare(latV, curV) <= 0 {
		return nil, nil
	}

	return []core.Update{{
		ProviderID:     p.ID(),
		ProviderName:   p.Name(),
		Name:           "flutter (" + channel + ")",
		TargetID:       "flutter",
		CurrentVersion: ver,
		LatestVersion:  latest,
		Bump:           semver.ClassifyBump(ver, latest),
		Homepage:       "https://flutter.dev",
		RepoURL:        "https://github.com/flutter/flutter",
	}}, nil
}

func (p *FlutterProvider) UpgradeCommand(_ core.Update) []string {
	return []string{"flutter", "upgrade"}
}

// DartProvider manages globally activated Dart pub packages.
type DartProvider struct {
	runner detect.Runner
	client *http.Client
}

func NewDartProvider(runner detect.Runner, client *http.Client) *DartProvider {
	return &DartProvider{runner: runner, client: client}
}

func (p *DartProvider) ID() string              { return "dart" }
func (p *DartProvider) Name() string            { return "Dart Pub (global)" }
func (p *DartProvider) Category() core.Category { return core.CategoryMobile }

func (p *DartProvider) Detect(ctx context.Context) core.Detection {
	path, err := p.runner.LookPath("dart")
	if err != nil {
		return core.Detection{Available: false}
	}
	ver := p.readDartVersion(ctx, path)
	return core.Detection{
		Available:   true,
		BinaryPath:  path,
		Version:     ver,
		BrewManaged: detect.IsBrewManaged(p.runner, path),
	}
}

func (p *DartProvider) readDartVersion(ctx context.Context, binPath string) string {
	resolved := binPath
	if r, err := p.runner.EvalSymlinks(binPath); err == nil && r != "" {
		resolved = r
	}
	sdkRoot := filepath.Dir(filepath.Dir(resolved))
	for _, candidate := range []string{
		filepath.Join(sdkRoot, "bin", "cache", "dart-sdk", "version"),
		filepath.Join(sdkRoot, "version"),
	} {
		if data, err := p.runner.ReadFile(candidate); err == nil {
			if v := parseDartVersion(string(data)); v != "" {
				return v
			}
		}
	}
	res, _ := p.runner.Run(ctx, "dart", "--version")
	return parseDartVersion(res.Stdout + "\n" + res.Stderr)
}

func parseDartVersion(out string) string {
	for _, field := range strings.Fields(out) {
		if _, ok := semver.Parse(field); ok && strings.Contains(field, ".") {
			return field
		}
	}
	return ""
}

func (p *DartProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	res, err := p.runner.Run(ctx, "dart", "pub", "global", "list")
	if err != nil {
		return nil, formatCmdErr("dart pub global list", res, err)
	}

	type dartPkg struct{ name, version string }
	var pkgs []dartPkg
	for _, line := range strings.Split(res.Stdout, "\n") {
		fields := strings.Fields(line)
		// Hosted pub.dev activations have exactly 2 fields ("<pkg> <ver>");
		// local path and git activations have trailing descriptors ("at path ...", "from Git ...").
		if len(fields) != 2 {
			continue
		}
		if _, ok := semver.Parse(fields[1]); !ok {
			continue
		}
		pkgs = append(pkgs, dartPkg{name: fields[0], version: fields[1]})
	}
	if len(pkgs) == 0 {
		return nil, nil
	}

	var updates []core.Update
	var firstErr error
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)

	for _, pkg := range pkgs {
		wg.Add(1)
		go func(name, current string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			var resp struct {
				Latest struct {
					Version string `json:"version"`
					Pubspec struct {
						Homepage   string `json:"homepage"`
						Repository string `json:"repository"`
					} `json:"pubspec"`
				} `json:"latest"`
			}
			u := "https://pub.dev/api/packages/" + url.PathEscape(name)
			if err := fetchJSON(ctx, p.client, u, &resp); err != nil {
				if !isNotFoundErr(err) {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
				}
				return
			}
			curV, ok1 := semver.Parse(current)
			latV, ok2 := semver.Parse(resp.Latest.Version)
			if ok1 && ok2 && semver.Compare(latV, curV) > 0 {
				upd := core.Update{
					ProviderID:     p.ID(),
					ProviderName:   p.Name(),
					Name:           name,
					CurrentVersion: current,
					LatestVersion:  resp.Latest.Version,
					Bump:           semver.ClassifyBump(current, resp.Latest.Version),
					Homepage:       resp.Latest.Pubspec.Homepage,
					RepoURL:        resp.Latest.Pubspec.Repository,
				}
				if upd.Homepage == "" {
					upd.Homepage = "https://pub.dev/packages/" + name
				}
				mu.Lock()
				updates = append(updates, upd)
				mu.Unlock()
			}
		}(pkg.name, pkg.version)
	}
	wg.Wait()
	if len(updates) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return updates, nil
}

func (p *DartProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"dart", "pub", "global", "activate", upd.Name}
}
