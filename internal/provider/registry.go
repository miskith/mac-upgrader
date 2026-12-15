package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/semver"
)

const (
	defaultProviderTimeout = 45 * time.Second
	defaultHTTPTimeout     = 10 * time.Second
)

type githubAuthTransport struct {
	base  http.RoundTripper
	token string
}

func (t *githubAuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.token != "" && req.URL != nil && strings.EqualFold(req.URL.Host, "api.github.com") {
		cloned := req.Clone(req.Context())
		if cloned.Header.Get("Authorization") == "" {
			cloned.Header.Set("Authorization", "Bearer "+t.token)
		}
		req = cloned
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}

// NewHTTPClient returns an HTTP client configured with reasonable timeouts
// and optional GitHub bearer authentication for api.github.com requests.
func NewHTTPClient(githubToken string) *http.Client {
	client := &http.Client{Timeout: defaultHTTPTimeout}
	if tok := strings.TrimSpace(githubToken); tok != "" {
		client.Transport = &githubAuthTransport{token: tok}
	}
	return client
}

// DefaultProviders constructs the ordered list of all built-in macOS providers.
func DefaultProviders(runner detect.Runner, client *http.Client) []core.Provider {
	if client == nil {
		client = NewHTTPClient("")
	}
	return []core.Provider{
		NewBrewFormulaProvider(runner),
		NewBrewCaskProvider(runner),
		NewUVProvider(runner, client),
		NewNPMProvider(runner),
		NewPNPMProvider(runner),
		NewYarnProvider(runner),
		NewBunProvider(runner, client),
		NewFlutterProvider(runner, client),
		NewDartProvider(runner, client),
		NewComposerProvider(runner),
		NewGemProvider(runner),
		NewPipxProvider(runner, client),
		NewCargoProvider(runner),
		NewMiseProvider(runner),
		NewGHProvider(runner, client),
		NewMasProvider(runner),
		NewMacOSProvider(runner),
	}
}

// FilterProviders filters providers by optional allowlist (only) and denylist (exclude).
func FilterProviders(providers []core.Provider, only, exclude []string) []core.Provider {
	onlySet := toLowerSet(only)
	excludeSet := toLowerSet(exclude)

	out := make([]core.Provider, 0, len(providers))
	for _, p := range providers {
		id := strings.ToLower(p.ID())
		if len(onlySet) > 0 && !onlySet[id] {
			continue
		}
		if excludeSet[id] {
			continue
		}
		out = append(out, p)
	}
	return out
}

// FilterPinnedUpdates removes updates matching any pin entry ("name" or "provider:name").
func FilterPinnedUpdates(updates []core.Update, pins []string) []core.Update {
	if len(pins) == 0 {
		return updates
	}
	pinSet := toLowerSet(pins)
	out := make([]core.Update, 0, len(updates))
	for _, u := range updates {
		if pinSet[strings.ToLower(u.Name)] ||
			pinSet[strings.ToLower(u.Key())] ||
			pinSet[strings.ToLower(u.ProviderID+":"+u.Name)] {
			continue
		}
		out = append(out, u)
	}
	return out
}

// DetectAll runs Detect concurrently across providers while preserving order.
func DetectAll(ctx context.Context, providers []core.Provider, concurrency int) []core.ProviderStatus {
	if concurrency <= 0 {
		concurrency = 6
	}
	results := make([]core.ProviderStatus, len(providers))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for i, p := range providers {
		wg.Add(1)
		go func(idx int, prov core.Provider) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			detCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()

			results[idx] = core.ProviderStatus{
				Provider:  prov,
				Detection: prov.Detect(detCtx),
			}
		}(i, p)
	}
	wg.Wait()
	return results
}

// CheckAll checks updates concurrently across providers, calling onResult as each finishes.
// When Homebrew providers are included and opts.SkipBrewUpdate is false, `brew update` runs
// once before querying Homebrew so results reflect the latest tap metadata.
func CheckAll(
	ctx context.Context,
	providers []core.Provider,
	opts core.CheckOptions,
	concurrency int,
	onResult func(core.CheckResult),
) []core.CheckResult {
	if concurrency <= 0 {
		concurrency = 6
	}

	// Coordinate a single `brew update` shared across brew-formula and brew-cask.
	var brewUpdateOnce sync.Once
	var brewUpdateWarn string
	var brewRunner detect.Runner
	for _, p := range providers {
		switch bp := p.(type) {
		case *BrewFormulaProvider:
			brewRunner = bp.runner
		case *BrewCaskProvider:
			brewRunner = bp.runner
		}
		if brewRunner != nil {
			break
		}
	}
	ensureBrewUpdated := func() string {
		if opts.SkipBrewUpdate || brewRunner == nil {
			return ""
		}
		brewUpdateOnce.Do(func() {
			updCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
			defer cancel()
			if res, err := brewRunner.Run(updCtx, "brew", "update"); err != nil {
				detail := detect.FirstLine(res.Stderr)
				if detail == "" {
					detail = err.Error()
				}
				brewUpdateWarn = fmt.Sprintf("brew update failed (results may be stale): %s", detail)
			}
		})
		return brewUpdateWarn
	}

	results := make([]core.CheckResult, len(providers))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var cbMu sync.Mutex

	for i, p := range providers {
		wg.Add(1)
		go func(idx int, prov core.Provider) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			start := time.Now()
			warning := ""
			if prov.ID() == "brew-formula" || prov.ID() == "brew-cask" {
				warning = ensureBrewUpdated()
			}
			checkCtx, cancel := context.WithTimeout(ctx, defaultProviderTimeout)
			defer cancel()

			updates, err := prov.CheckUpdates(checkCtx, opts)
			res := core.CheckResult{
				ProviderID:   prov.ID(),
				ProviderName: prov.Name(),
				Updates:      updates,
				Warning:      warning,
				Duration:     time.Since(start),
			}
			if err != nil {
				res.Error = err.Error()
			}
			for j := range res.Updates {
				if len(res.Updates[j].Command) == 0 {
					res.Updates[j].Command = prov.UpgradeCommand(res.Updates[j])
				}
			}

			results[idx] = res
			if onResult != nil {
				cbMu.Lock()
				onResult(res)
				cbMu.Unlock()
			}
		}(i, p)
	}
	wg.Wait()
	return results
}

func formatCmdErr(op string, res detect.CmdResult, err error) error {
	stderr := strings.TrimSpace(res.Stderr)
	if stderr != "" {
		return fmt.Errorf("%s: %s (%w)", op, stderr, err)
	}
	return fmt.Errorf("%s: %w", op, err)
}

func toLowerSet(items []string) map[string]bool {
	set := make(map[string]bool, len(items))
	for _, item := range items {
		item = strings.ToLower(strings.TrimSpace(item))
		if item != "" {
			set[item] = true
		}
	}
	return set
}

// fetchJSON performs a GET request and decodes the JSON body into dst.
func fetchJSON(ctx context.Context, client *http.Client, rawURL string, dst any) error {
	return fetchJSONWithAccept(ctx, client, rawURL, "application/json", dst)
}

type httpStatusError struct {
	StatusCode int
	URL        string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("HTTP %d from %s", e.StatusCode, e.URL)
}

func isNotFoundErr(err error) bool {
	var st *httpStatusError
	return errors.As(err, &st) && st.StatusCode == http.StatusNotFound
}

func fetchJSONWithAccept(ctx context.Context, client *http.Client, rawURL, accept string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "mac-upgrader/1.0 (+https://github.com/miskith/mac-upgrader)")
	req.Header.Set("Accept", accept)

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &httpStatusError{StatusCode: resp.StatusCode, URL: rawURL}
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

type pypiResponse struct {
	Info struct {
		Version     string            `json:"version"`
		HomePage    string            `json:"home_page"`
		ProjectURLs map[string]string `json:"project_urls"`
	} `json:"info"`
	Releases map[string][]struct {
		Yanked bool `json:"yanked"`
	} `json:"releases"`
}

var pypiRepoKeyPriority = []string{
	"repository",
	"source",
	"source code",
	"code",
	"github",
	"homepage",
	"home",
	"changelog",
}

func fetchPyPILatest(ctx context.Context, client *http.Client, pkg, currentVersion string) (version, safeVersion, homepage, repoURL string, err error) {
	u := "https://pypi.org/pypi/" + url.PathEscape(pkg) + "/json"
	var resp pypiResponse
	if err := fetchJSON(ctx, client, u, &resp); err != nil {
		return "", "", "", "", err
	}
	homepage = resp.Info.HomePage

	// Normalize keys for deterministic lookup (avoid Go random map iteration order).
	lowered := make(map[string]string, len(resp.Info.ProjectURLs))
	for k, v := range resp.Info.ProjectURLs {
		lowered[strings.ToLower(strings.TrimSpace(k))] = v
	}

	for _, key := range pypiRepoKeyPriority {
		v, ok := lowered[key]
		if !ok || v == "" {
			continue
		}
		if homepage == "" && (key == "homepage" || key == "home") {
			homepage = v
		}
		if repoURL == "" && strings.Contains(v, "github.com/") && !strings.Contains(strings.ToLower(v), "github.com/sponsors/") {
			repoURL = v
		}
	}
	if repoURL == "" && strings.Contains(homepage, "github.com/") && !strings.Contains(strings.ToLower(homepage), "github.com/sponsors/") {
		repoURL = homepage
	}

	// When the latest release is a major bump, find the highest non-yanked stable release in the current major.
	if curV, okCur := semver.Parse(currentVersion); okCur && semver.ClassifyBump(currentVersion, resp.Info.Version) == core.BumpMajor {
		var bestV semver.Version
		var bestStr string
		for relVer, files := range resp.Releases {
			hasUsableFile := false
			for _, f := range files {
				if !f.Yanked {
					hasUsableFile = true
					break
				}
			}
			if !hasUsableFile {
				continue
			}
			rv, ok := semver.Parse(relVer)
			if !ok || rv.Prerelease != "" || rv.Major != curV.Major {
				continue
			}
			if semver.Compare(rv, curV) > 0 && (bestStr == "" || semver.Compare(rv, bestV) > 0) {
				bestV = rv
				bestStr = relVer
			}
		}
		safeVersion = bestStr
	}

	return resp.Info.Version, safeVersion, homepage, repoURL, nil
}
