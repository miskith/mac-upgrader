package notes

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/miskith/mac-upgrader/internal/core"
)

func TestExtractGitHubRepo(t *testing.T) {
	tests := []struct {
		raw   string
		owner string
		repo  string
		ok    bool
	}{
		{"https://github.com/BurntSushi/ripgrep", "BurntSushi", "ripgrep", true},
		{"git+https://github.com/astral-sh/ruff.git", "astral-sh", "ruff", true},
		{"https://github.com/oven-sh/bun/archive/refs/tags/bun-v1.2.0.tar.gz", "oven-sh", "bun", true},
		{"https://flutter.dev", "", "", false},
	}

	for _, tc := range tests {
		o, r, ok := ExtractGitHubRepo(tc.raw)
		if ok != tc.ok || o != tc.owner || r != tc.repo {
			t.Errorf("ExtractGitHubRepo(%q) = (%q, %q, %v), want (%q, %q, %v)", tc.raw, o, r, ok, tc.owner, tc.repo, tc.ok)
		}
	}
}

func TestParseReleaseBody(t *testing.T) {
	body := strings.Join([]string{
		"## What's New",
		"- Added faster parallel resolver (#123)",
		"- Improved macOS Apple Silicon performance",
		"",
		"## Breaking Changes",
		"- Removed deprecated `--legacy-config` flag",
		"- Minimum Node.js version is now 20.x",
		"",
		"**Full Changelog**: https://github.com/example/tool/compare/v1.0.0...v2.0.0",
	}, "\n")
	summary, breaking := ParseReleaseBody(body)
	if len(summary) != 2 {
		t.Fatalf("expected 2 summary items, got %v", summary)
	}
	if len(breaking) != 2 {
		t.Fatalf("expected 2 breaking items, got %v", breaking)
	}
	if !strings.Contains(breaking[0], "legacy-config") {
		t.Errorf("expected breaking change line to mention legacy-config, got %q", breaking[0])
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFetcherCachesAndExtractsBreakingNotes(t *testing.T) {
	calls := 0
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			body := `[{"tag_name":"v2.0.0","html_url":"https://github.com/acme/demo/releases/tag/v2.0.0","body":"## Breaking Changes\n- Dropped old API\n## Features\n- New fast engine"}]`
			return &http.Response{
				StatusCode: 200,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	fetcher := NewFetcher(client, "")
	upd := core.Update{
		ProviderID:    "brew-formula",
		Name:          "demo",
		LatestVersion: "2.0.0",
		RepoURL:       "https://github.com/acme/demo",
	}

	first := fetcher.Fetch(context.Background(), upd)
	second := fetcher.Fetch(context.Background(), upd)

	if calls != 1 {
		t.Fatalf("expected cached second fetch (1 HTTP call), got %d", calls)
	}
	if !first.HasBreaking || len(first.Breaking) != 1 || len(second.Summary) != 1 {
		t.Fatalf("unexpected notes result: %+v", first)
	}
}

func TestScopedNPMRepoLookupAndTransientErrorNotCached(t *testing.T) {
	attempt := 0
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case strings.Contains(req.URL.String(), "registry.npmjs.org/@biomejs%2Fbiome"):
				if strings.HasSuffix(req.URL.Path, "/latest") {
					return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("not found")), Header: make(http.Header)}, nil
				}
				return &http.Response{
					StatusCode: 200,
					Body:       io.NopCloser(strings.NewReader(`{"repository":{"url":"https://github.com/biomejs/biome"}}`)),
					Header:     make(http.Header),
				}, nil
			case strings.Contains(req.URL.String(), "api.github.com/repos/biomejs/biome/releases"):
				attempt++
				if attempt == 1 {
					return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("unavailable")), Header: make(http.Header)}, nil
				}
				return &http.Response{
					StatusCode: 200,
					Body:       io.NopCloser(strings.NewReader(`[{"tag_name":"v2.0.0","html_url":"https://github.com/biomejs/biome/releases/tag/v2.0.0","body":"## Breaking Changes\n- New config schema"}]`)),
					Header:     make(http.Header),
				}, nil
			default:
				return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("not found")), Header: make(http.Header)}, nil
			}
		}),
	}

	fetcher := NewFetcher(client, "")
	upd := core.Update{ProviderID: "npm", Name: "@biomejs/biome", LatestVersion: "2.0.0"}

	// First attempt fails with transient 503 -> should NOT be cached.
	first := fetcher.Fetch(context.Background(), upd)
	if first.Error == "" {
		t.Fatalf("expected transient error on first fetch")
	}

	// Second attempt succeeds -> proving transient errors are not cached.
	second := fetcher.Fetch(context.Background(), upd)
	if second.Error != "" || !second.HasBreaking {
		t.Fatalf("expected second fetch to succeed with breaking notes, got %+v", second)
	}
}

func TestExtractGitHubRepoSkipsSponsors(t *testing.T) {
	if _, _, ok := ExtractGitHubRepo("https://github.com/sponsors/someauthor"); ok {
		t.Fatalf("expected sponsor URL to be rejected")
	}
}
