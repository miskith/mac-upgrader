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
