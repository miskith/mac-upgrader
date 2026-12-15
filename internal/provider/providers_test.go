package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
)

type mockRunner struct {
	paths    map[string]string
	symlinks map[string]string
	outputs  map[string]detect.CmdResult
	errs     map[string]error
	files    map[string][]byte
	env      map[string]string
}

func newMockRunner() *mockRunner {
	return &mockRunner{
		paths:    map[string]string{},
		symlinks: map[string]string{},
		outputs:  map[string]detect.CmdResult{},
		errs:     map[string]error{},
		files:    map[string][]byte{},
		env:      map[string]string{},
	}
}

func (m *mockRunner) LookPath(file string) (string, error) {
	if p, ok := m.paths[file]; ok {
		return p, nil
	}
	return "", errors.New("not found")
}

func (m *mockRunner) Run(_ context.Context, name string, args ...string) (detect.CmdResult, error) {
	key := name + " " + strings.Join(args, " ")
	res := m.outputs[key]
	if err, ok := m.errs[key]; ok {
		return res, err
	}
	return res, nil
}

func (m *mockRunner) RunStream(_ context.Context, onLine func(string), name string, args ...string) error {
	if onLine != nil {
		onLine("ran " + name + " " + strings.Join(args, " "))
	}
	return nil
}

func (m *mockRunner) EvalSymlinks(path string) (string, error) {
	if s, ok := m.symlinks[path]; ok {
		return s, nil
	}
	return path, nil
}

func (m *mockRunner) Env(key string) string { return m.env[key] }

func (m *mockRunner) ReadFile(path string) ([]byte, error) {
	if b, ok := m.files[path]; ok {
		return b, nil
	}
	return nil, errors.New("file not found")
}

type mockRoundTripper func(*http.Request) (*http.Response, error)

func (f mockRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockHTTPClient(responses map[string]string) *http.Client {
	return &http.Client{
		Transport: mockRoundTripper(func(req *http.Request) (*http.Response, error) {
			body, ok := responses[req.URL.String()]
			if !ok {
				return &http.Response{
					StatusCode: 404,
					Body:       io.NopCloser(strings.NewReader("not found")),
					Header:     make(http.Header),
				}, nil
			}
			return &http.Response{
				StatusCode: 200,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     make(http.Header),
			}, nil
		}),
	}
}

func TestBrewFormulaAndCaskProviders(t *testing.T) {
	r := newMockRunner()
	r.paths["brew"] = "/opt/homebrew/bin/brew"
	r.outputs["brew --version"] = detect.CmdResult{Stdout: "Homebrew 7.0.21\n"}
	r.outputs["brew outdated --formula --json=v2"] = detect.CmdResult{Stdout: `{
		"formulae": [
			{"name": "ripgrep", "installed_versions": ["14.1.0"], "current_version": "15.0.0", "pinned": false},
			{"name": "postgresql@16", "installed_versions": ["16.1"], "current_version": "16.2", "pinned": true}
		]
	}`}
	r.outputs["brew info --formula --json=v2 ripgrep"] = detect.CmdResult{Stdout: `{
		"formulae": [
			{"name": "ripgrep", "homepage": "https://github.com/BurntSushi/ripgrep", "urls": {"stable": {"url": "https://github.com/BurntSushi/ripgrep/archive/15.0.0.tar.gz"}}}
		]
	}`}
	r.outputs["brew outdated --cask --json=v2"] = detect.CmdResult{Stdout: `{
		"casks": [
			{"name": "raycast", "installed_versions": ["1.90.0"], "current_version": "1.91.2"}
		]
	}`}

	fp := NewBrewFormulaProvider(r)
	if det := fp.Detect(context.Background()); !det.Available || det.Version != "7.0.21" {
		t.Fatalf("unexpected brew detect: %+v", det)
	}
	updates, err := fp.CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil {
		t.Fatalf("CheckUpdates formula error: %v", err)
	}
	if len(updates) != 1 {
		t.Fatalf("expected 1 unpinned formula update, got %d", len(updates))
	}
	if updates[0].Name != "ripgrep" || updates[0].Bump != core.BumpMajor || updates[0].RepoURL == "" {
		t.Errorf("unexpected formula update: %+v", updates[0])
	}

	cp := NewBrewCaskProvider(r)
	caskUpdates, err := cp.CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil {
		t.Fatalf("CheckUpdates cask error: %v", err)
	}
	if len(caskUpdates) != 1 || caskUpdates[0].Name != "raycast" || caskUpdates[0].Bump != core.BumpMinor {
		t.Errorf("unexpected cask updates: %+v", caskUpdates)
	}
}

func TestUVProviderSkipsSelfWhenBrewManaged(t *testing.T) {
	r := newMockRunner()
	r.paths["uv"] = "/opt/homebrew/bin/uv"
	r.symlinks["/opt/homebrew/bin/uv"] = "/opt/homebrew/Cellar/uv/0.13.15/bin/uv"
	r.outputs["uv --version"] = detect.CmdResult{Stdout: "uv 0.13.15 (Homebrew 2026-12-12)\n"}
	r.outputs["uv tool list"] = detect.CmdResult{Stdout: "ruff v0.10.0\n- ruff\nhttpie v3.2.2\n- http\n"}

	client := mockHTTPClient(map[string]string{
		"https://pypi.org/pypi/uv/json":     `{"info":{"version":"0.14.0"}}`,
		"https://pypi.org/pypi/ruff/json":   `{"info":{"version":"0.11.0","project_urls":{"Repository":"https://github.com/astral-sh/ruff"}}}`,
		"https://pypi.org/pypi/httpie/json": `{"info":{"version":"3.2.2"}}`,
	})

	p := NewUVProvider(r, client)
	det := p.Detect(context.Background())
	if !det.Available || !det.BrewManaged {
		t.Fatalf("expected brew-managed uv, got %+v", det)
	}
	updates, err := p.CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil {
		t.Fatalf("uv CheckUpdates error: %v", err)
	}
	if len(updates) != 1 || updates[0].Name != "ruff" || updates[0].LatestVersion != "0.11.0" {
		t.Fatalf("expected only ruff tool update (no uv self), got %+v", updates)
	}
}

func TestNPMAndComposerProviders(t *testing.T) {
	r := newMockRunner()
	r.paths["npm"] = "/Users/miski/.nvm/versions/node/v26.14.0/bin/npm"
	r.outputs["npm --version"] = detect.CmdResult{Stdout: "12.2.3\n"}
	r.outputs["npm outdated -g --json"] = detect.CmdResult{
		Stdout:   `{"typescript":{"current":"5.7.2","wanted":"5.7.3","latest":"6.0.0"}}`,
		ExitCode: 1,
	}
	r.errs["npm outdated -g --json"] = errors.New("exit status 1")

	np := NewNPMProvider(r)
	updates, err := np.CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil {
		t.Fatalf("npm CheckUpdates error: %v", err)
	}
	if len(updates) != 1 || updates[0].Name != "typescript" || updates[0].Bump != core.BumpMajor {
		t.Fatalf("unexpected npm updates: %+v", updates)
	}

	r.paths["composer"] = "/opt/homebrew/bin/composer"
	r.outputs["composer --version"] = detect.CmdResult{Stdout: "Composer version 2.11.4 2026-12-09\n"}
	r.outputs["composer global outdated --direct --format=json"] = detect.CmdResult{
		Stdout: "Changed current directory to /Users/miski/.composer\n{\"installed\":[{\"name\":\"laravel/installer\",\"version\":\"v5.8.0\",\"latest\":\"v5.11.0\",\"source\":\"https://github.com/laravel/installer\"}]}",
	}
	comp := NewComposerProvider(r)
	compUpdates, err := comp.CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil {
		t.Fatalf("composer CheckUpdates error: %v", err)
	}
	if len(compUpdates) != 1 || compUpdates[0].Name != "laravel/installer" || compUpdates[0].Bump != core.BumpMinor {
		t.Fatalf("unexpected composer updates: %+v", compUpdates)
	}
}

func TestFlutterAndDartProviders(t *testing.T) {
	r := newMockRunner()
	r.paths["flutter"] = "/Users/miski/fvm/flutter/bin/flutter"
	r.files["/Users/miski/fvm/flutter/bin/cache/flutter.version.json"] = []byte(`{"frameworkVersion":"3.27.0","channel":"stable"}`)

	client := mockHTTPClient(map[string]string{
		"https://storage.googleapis.com/flutter_infra_release/releases/releases_macos.json": `{
			"current_release": {"stable": "abc123"},
			"releases": [{"hash": "abc123", "channel": "stable", "version": "3.29.0"}]
		}`,
		"https://pub.dev/api/packages/melos": `{
			"latest": {"version": "6.3.2", "pubspec": {"repository": "https://github.com/invertase/melos"}}
		}`,
	})

	fp := NewFlutterProvider(r, client)
	fUpdates, err := fp.CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil {
		t.Fatalf("flutter CheckUpdates error: %v", err)
	}
	if len(fUpdates) != 1 || fUpdates[0].LatestVersion != "3.29.0" || fUpdates[0].Bump != core.BumpMinor {
		t.Fatalf("unexpected flutter updates: %+v", fUpdates)
	}

	r.paths["dart"] = "/Users/miski/fvm/flutter/bin/dart"
	r.outputs["dart pub global list"] = detect.CmdResult{Stdout: "melos 6.1.0\n"}
	dp := NewDartProvider(r, client)
	dUpdates, err := dp.CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil {
		t.Fatalf("dart CheckUpdates error: %v", err)
	}
	if len(dUpdates) != 1 || dUpdates[0].Name != "melos" || dUpdates[0].LatestVersion != "6.3.2" {
		t.Fatalf("unexpected dart updates: %+v", dUpdates)
	}
}

func TestGemCargoMasMacOSMiseProviders(t *testing.T) {
	r := newMockRunner()

	// gem (including multi-version installed format)
	r.paths["gem"] = "/usr/bin/gem"
	r.outputs["gem outdated"] = detect.CmdResult{Stdout: "bundler (2.5.10 < 2.6.2)\nrake (13.0.6, 13.0.3 < 13.2.1)\n"}
	gemUpdates, err := NewGemProvider(r).CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil || len(gemUpdates) != 2 || gemUpdates[0].Name != "bundler" || gemUpdates[1].Name != "rake" || gemUpdates[1].CurrentVersion != "13.0.6" {
		t.Fatalf("unexpected gem updates: %+v err=%v", gemUpdates, err)
	}

	// cargo / rustup
	r.paths["rustup"] = "/Users/miski/.cargo/bin/rustup"
	r.paths["cargo-install-update"] = "/Users/miski/.cargo/bin/cargo-install-update"
	r.outputs["rustup check"] = detect.CmdResult{Stdout: "stable-aarch64-apple-darwin - Update available : 1.84.0 (abc) -> 1.85.0 (def)\n"}
	r.outputs["cargo install-update -l"] = detect.CmdResult{Stdout: "Package Installed Latest Needs update\nbat v0.24.0 v0.25.0 Yes\nfd-find v10.2.0 v10.2.0 No\n"}
	cargoUpdates, err := NewCargoProvider(r).CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil || len(cargoUpdates) != 2 {
		t.Fatalf("expected 2 cargo/rustup updates, got %+v err=%v", cargoUpdates, err)
	}

	// mas
	r.paths["mas"] = "/opt/homebrew/bin/mas"
	r.outputs["mas outdated"] = detect.CmdResult{Stdout: "497799835 Xcode (16.1 -> 16.2)\n"}
	masUpdates, err := NewMasProvider(r).CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil || len(masUpdates) != 1 || masUpdates[0].TargetID != "497799835" {
		t.Fatalf("unexpected mas updates: %+v err=%v", masUpdates, err)
	}

	// macos softwareupdate
	r.paths["softwareupdate"] = "/usr/sbin/softwareupdate"
	r.outputs["softwareupdate -l"] = detect.CmdResult{Stdout: "Software Update Tool\n* Label: Command Line Tools for Xcode-16.2\n\tTitle: Command Line Tools for Xcode, Version: 16.2, Size: 750000KiB\n"}
	macUpdates, err := NewMacOSProvider(r).CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil || len(macUpdates) != 1 || macUpdates[0].TargetID != "Command Line Tools for Xcode-16.2" {
		t.Fatalf("unexpected macos updates: %+v err=%v", macUpdates, err)
	}

	// mise
	r.paths["mise"] = "/opt/homebrew/bin/mise"
	r.outputs["mise outdated --json"] = detect.CmdResult{Stdout: `{"node":{"name":"node","current":"22.1.0","latest":"22.2.0"}}`}
	miseUpdates, err := NewMiseProvider(r).CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil || len(miseUpdates) != 1 || miseUpdates[0].Name != "node" {
		t.Fatalf("unexpected mise updates: %+v err=%v", miseUpdates, err)
	}
}

func TestFilterProvidersAndPins(t *testing.T) {
	r := newMockRunner()
	all := DefaultProviders(r, mockHTTPClient(nil))
	filtered := FilterProviders(all, []string{"brew-formula", "uv", "npm"}, []string{"npm"})
	if len(filtered) != 2 {
		t.Fatalf("expected 2 filtered providers, got %d", len(filtered))
	}

	updates := []core.Update{
		{ProviderID: "brew-formula", Name: "go"},
		{ProviderID: "npm", Name: "npm"},
		{ProviderID: "mas", Name: "Xcode", TargetID: "497799835"},
		{ProviderID: "uv", Name: "ruff"},
	}
	unpinned := FilterPinnedUpdates(updates, []string{"npm:npm", "mas:Xcode", "go"})
	if len(unpinned) != 1 || unpinned[0].Name != "ruff" {
		t.Fatalf("expected only ruff after pin filtering, got %+v", unpinned)
	}
}

func TestPNPMYarnCorepackBunScopedPipxGHAndNPMError(t *testing.T) {
	r := newMockRunner()

	// npm error JSON envelope must surface an error, not "up to date".
	r.paths["npm"] = "/usr/local/bin/npm"
	r.outputs["npm outdated -g --json"] = detect.CmdResult{
		Stdout:   `{"error":{"code":"ENOTFOUND","summary":"request failed"}}`,
		ExitCode: 1,
	}
	r.errs["npm outdated -g --json"] = errors.New("exit status 1")
	if _, err := NewNPMProvider(r).CheckUpdates(context.Background(), core.CheckOptions{}); err == nil {
		t.Fatalf("expected error for npm error JSON payload")
	}

	// pnpm
	r.paths["pnpm"] = "/usr/local/bin/pnpm"
	r.outputs["pnpm outdated -g --format json"] = detect.CmdResult{
		Stdout:   `{"turbo":{"current":"2.3.0","latest":"2.4.0"}}`,
		ExitCode: 1,
	}
	r.errs["pnpm outdated -g --format json"] = errors.New("exit status 1")
	pnpmUpd, err := NewPNPMProvider(r).CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil || len(pnpmUpd) != 1 || pnpmUpd[0].Name != "turbo" {
		t.Fatalf("unexpected pnpm updates: %+v err=%v", pnpmUpd, err)
	}

	// yarn Corepack shim must bail out without running yarn global dir.
	r.paths["yarn"] = "/usr/local/bin/yarn"
	r.outputs["yarn --version"] = detect.CmdResult{Stderr: "corepack error: ENOTFOUND"}
	r.errs["yarn --version"] = errors.New("exit status 1")
	r.errs["yarn global dir"] = errors.New("should not be called on corepack shim")
	yarnUpd, err := NewYarnProvider(r).CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil || len(yarnUpd) != 0 {
		t.Fatalf("expected corepack yarn shim to return 0 updates without error, got %+v err=%v", yarnUpd, err)
	}

	// bun with scoped npm package (@biomejs/biome).
	r.paths["bun"] = "/Users/miski/.bun/bin/bun"
	r.env["HOME"] = "/Users/miski"
	r.outputs["bun --version"] = detect.CmdResult{Stdout: "1.1.0\n"}
	r.files["/Users/miski/.bun/install/global/package.json"] = []byte(`{"dependencies":{"@biomejs/biome":"^1.9.0"}}`)
	client := mockHTTPClient(map[string]string{
		"https://api.github.com/repos/oven-sh/bun/releases/latest":    `{"tag_name":"bun-v1.2.0"}`,
		"https://registry.npmjs.org/@biomejs%2Fbiome":                 `{"dist-tags":{"latest":"2.0.0"}}`,
		"https://pypi.org/pypi/black/json":                            `{"info":{"version":"25.1.0","project_urls":{"Sponsor":"https://github.com/sponsors/psf","Repository":"https://github.com/psf/black"}}}`,
		"https://api.github.com/repos/dlvhdr/gh-dash/releases/latest": `{"tag_name":"v4.1.0"}`,
	})
	bunUpd, err := NewBunProvider(r, client).CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil || len(bunUpd) != 2 {
		t.Fatalf("expected 2 bun updates (runtime + scoped pkg), got %+v err=%v", bunUpd, err)
	}

	// pipx (also verifies deterministic PyPI repo lookup skipping /sponsors/).
	r.paths["pipx"] = "/opt/homebrew/bin/pipx"
	r.outputs["pipx list --json"] = detect.CmdResult{
		Stdout: `{"venvs":{"black":{"metadata":{"main_package":{"package":"black","package_version":"24.10.0"}}}}}`,
	}
	pipxUpd, err := NewPipxProvider(r, client).CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil || len(pipxUpd) != 1 || pipxUpd[0].RepoURL != "https://github.com/psf/black" {
		t.Fatalf("unexpected pipx updates: %+v err=%v", pipxUpd, err)
	}

	// gh extensions
	r.paths["gh"] = "/opt/homebrew/bin/gh"
	r.outputs["gh extension list"] = detect.CmdResult{Stdout: "gh dash\tdlvhdr/gh-dash\tv4.0.0\n"}
	ghUpd, err := NewGHProvider(r, client).CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil || len(ghUpd) != 1 || ghUpd[0].TargetID != "dash" {
		t.Fatalf("unexpected gh updates: %+v err=%v", ghUpd, err)
	}
}

type countingMockRunner struct {
	*mockRunner
	brewUpdateCalls int
	brewUpdateErr   error
	brewUpdateRes   detect.CmdResult
}

func (c *countingMockRunner) Run(ctx context.Context, name string, args ...string) (detect.CmdResult, error) {
	if name == "brew" && len(args) == 1 && args[0] == "update" {
		c.brewUpdateCalls++
		return c.brewUpdateRes, c.brewUpdateErr
	}
	return c.mockRunner.Run(ctx, name, args...)
}

func TestCheckAllBrewUpdateOnceAndSkipOption(t *testing.T) {
	base := newMockRunner()
	base.outputs["brew outdated --formula --json=v2"] = detect.CmdResult{Stdout: `{"formulae":[{"name":"jq","installed_versions":["1.7.0"],"current_version":"1.7.1"}]}`}
	base.outputs["brew outdated --cask --json=v2"] = detect.CmdResult{Stdout: `{"casks":[]}`}
	r := &countingMockRunner{mockRunner: base}

	providers := []core.Provider{NewBrewFormulaProvider(r), NewBrewCaskProvider(r)}
	CheckAll(context.Background(), providers, core.CheckOptions{}, 2, nil)
	if r.brewUpdateCalls != 1 {
		t.Fatalf("expected brew update to run exactly once across formula+cask, got %d", r.brewUpdateCalls)
	}

	// Failing brew update must still return brew outdated updates and attach a single-line warning.
	r.brewUpdateCalls = 0
	r.brewUpdateErr = errors.New("exit status 1")
	r.brewUpdateRes = detect.CmdResult{Stderr: "fatal: unable to access github.com\nsecond line detail"}
	res := CheckAll(context.Background(), providers, core.CheckOptions{}, 2, nil)
	if len(res) != 2 || len(res[0].Updates) != 1 || res[0].Updates[0].Name != "jq" {
		t.Fatalf("expected outdated formula even when brew update fails, got %+v", res)
	}
	if !strings.Contains(res[0].Warning, "unable to access github.com") || strings.Contains(res[0].Warning, "\n") {
		t.Fatalf("expected single-line warning on brew update failure, got %q", res[0].Warning)
	}

	r.brewUpdateCalls = 0
	r.brewUpdateErr = nil
	CheckAll(context.Background(), providers, core.CheckOptions{SkipBrewUpdate: true}, 2, nil)
	if r.brewUpdateCalls != 0 {
		t.Fatalf("expected SkipBrewUpdate=true to skip brew update, got %d", r.brewUpdateCalls)
	}
}

func TestPyPISafeVersionSkipsEmptyAndYankedAndHiddenNoOpDetects(t *testing.T) {
	client := mockHTTPClient(map[string]string{
		"https://pypi.org/pypi/demo/json": `{
			"info": {"version": "2.0.0"},
			"releases": {
				"1.2.0": [{"yanked": false}],
				"1.5.0": [{"yanked": false}],
				"1.6.0": [],
				"1.7.0": [{"yanked": true}],
				"2.0.0": [{"yanked": false}]
			}
		}`,
	})
	latest, safe, _, _, err := fetchPyPILatest(context.Background(), client, "demo", "1.2.0")
	if err != nil {
		t.Fatalf("fetchPyPILatest failed: %v", err)
	}
	if latest != "2.0.0" || safe != "1.5.0" {
		t.Fatalf("expected latest=2.0.0 safe=1.5.0 (skipping empty 1.6.0 and yanked 1.7.0), got latest=%q safe=%q", latest, safe)
	}

	// Hidden no-op detections: Homebrew-managed flutter, Yarn Berry 2+, bare cargo.
	r := newMockRunner()
	r.paths["flutter"] = "/opt/homebrew/bin/flutter"
	r.symlinks["/opt/homebrew/bin/flutter"] = "/opt/homebrew/share/flutter/bin/flutter"
	if det := NewFlutterProvider(r, client).Detect(context.Background()); det.Available {
		t.Fatalf("expected Homebrew-managed flutter to be hidden (Available=false)")
	}

	r.paths["yarn"] = "/usr/local/bin/yarn"
	r.outputs["yarn --version"] = detect.CmdResult{Stdout: "4.5.0\n"}
	if det := NewYarnProvider(r).Detect(context.Background()); det.Available {
		t.Fatalf("expected Yarn Berry 2+ to be hidden (Available=false)")
	}

	r.paths["cargo"] = "/Users/miski/.cargo/bin/cargo"
	if det := NewCargoProvider(r).Detect(context.Background()); det.Available {
		t.Fatalf("expected bare cargo without rustup or cargo-install-update to be hidden (Available=false)")
	}
}

func TestCleanupActionsDeduplicatesAndSkipsFailedOrDryRun(t *testing.T) {
	results := []core.UpgradeResult{
		{Update: core.Update{ProviderID: "brew-formula"}, Success: true},
		{Update: core.Update{ProviderID: "brew-cask"}, Success: true},
		{Update: core.Update{ProviderID: "uv"}, Success: true},
		{Update: core.Update{ProviderID: "npm"}, Success: false},
		{Update: core.Update{ProviderID: "pnpm"}, Success: true, DryRun: true},
		{Update: core.Update{ProviderID: "composer"}, Success: true},
	}

	actions := CleanupActions(results)
	if len(actions) != 3 {
		t.Fatalf("expected 3 deduplicated cleanup actions (brew, uv, composer), got %+v", actions)
	}
	if actions[0].ID != "brew" || actions[1].ID != "uv" || actions[2].ID != "composer" {
		t.Fatalf("unexpected cleanup action order/IDs: %+v", actions)
	}
	prune, wipe := SplitCleanupActions(actions)
	if len(prune) != 2 || len(wipe) != 1 || wipe[0].ID != "composer" {
		t.Fatalf("unexpected split prune=%+v wipe=%+v", prune, wipe)
	}
}

func TestSelfProviderDetectAndCheckUpdates(t *testing.T) {
	r := newMockRunner()
	client := mockHTTPClient(map[string]string{
		"https://api.github.com/repos/miskith/mac-upgrader/releases/latest": `{
			"tag_name": "v0.2.0",
			"html_url": "https://github.com/miskith/mac-upgrader/releases/tag/v0.2.0",
			"assets": [
				{"name": "mac-upgrader-darwin-arm64", "browser_download_url": "https://downloads.example/mac-upgrader-darwin-arm64"},
				{"name": "mac-upgrader-darwin-amd64", "browser_download_url": "https://downloads.example/mac-upgrader-darwin-amd64"},
				{"name": "checksums.txt", "browser_download_url": "https://downloads.example/checksums.txt"}
			]
		}`,
	})

	// Dev build must be hidden.
	if det := NewSelfProvider(r, client, "dev", "/Users/miski/bin/mac-upgrader").Detect(context.Background()); det.Available {
		t.Fatalf("expected dev build to hide SelfProvider")
	}

	// Versioned standalone binary detects and reports v0.2.0 update.
	sp := NewSelfProvider(r, client, "v0.1.0", "/Users/miski/bin/mac-upgrader")
	if det := sp.Detect(context.Background()); !det.Available || det.Version != "0.1.0" {
		t.Fatalf("expected SelfProvider available for v0.1.0, got %+v", det)
	}
	updates, err := sp.CheckUpdates(context.Background(), core.CheckOptions{})
	if err != nil || len(updates) != 1 || updates[0].LatestVersion != "0.2.0" {
		t.Fatalf("unexpected SelfProvider updates: %+v err=%v", updates, err)
	}
	cmd := sp.UpgradeCommand(updates[0])
	if len(cmd) != 2 || cmd[0] != "/Users/miski/bin/mac-upgrader" || cmd[1] != "--self-update" {
		t.Fatalf("unexpected SelfProvider UpgradeCommand: %v", cmd)
	}
}
