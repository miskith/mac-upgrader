package notes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/miskith/mac-upgrader/internal/core"
)

var (
	githubRepoRe   = regexp.MustCompile(`github\.com[:/]([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)`)
	mdLinkRe       = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	htmlTagRe      = regexp.MustCompile(`<[^>]+>`)
	whitespaceRe   = regexp.MustCompile(`\s+`)
	breakingWordRe = regexp.MustCompile(`(?i)\b(breaking|breaking change|breaking changes|incompatible|removed support|dropped support|migration required|backwards?[- ]incompatible)\b`)
)

// Fetcher retrieves release notes and extracts breaking-change highlights.
type Fetcher struct {
	client      *http.Client
	githubToken string
	apiBaseURL  string // defaults to https://api.github.com; overridable in tests
	npmBaseURL  string // defaults to https://registry.npmjs.org
	gemBaseURL  string // defaults to https://rubygems.org
	cache       sync.Map
}

// NewFetcher constructs a Fetcher with an optional GitHub token for higher rate limits.
func NewFetcher(client *http.Client, githubToken string) *Fetcher {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	return &Fetcher{
		client:      client,
		githubToken: strings.TrimSpace(githubToken),
		apiBaseURL:  "https://api.github.com",
		npmBaseURL:  "https://registry.npmjs.org",
		gemBaseURL:  "https://rubygems.org",
	}
}

// ExtractGitHubRepo parses an owner and repository name from any GitHub URL.
func ExtractGitHubRepo(rawURL string) (owner, repo string, ok bool) {
	m := githubRepoRe.FindStringSubmatch(rawURL)
	if len(m) != 3 {
		return "", "", false
	}
	owner = m[1]
	repo = strings.TrimSuffix(m[2], ".git")
	repo = strings.TrimSuffix(repo, "/")
	if owner == "" || repo == "" {
		return "", "", false
	}
	return owner, repo, true
}

// Fetch returns cached or freshly fetched release notes for an update.
func (f *Fetcher) Fetch(ctx context.Context, upd core.Update) *core.ReleaseNotes {
	cacheKey := upd.Key() + "@" + upd.LatestVersion
	if cached, ok := f.cache.Load(cacheKey); ok {
		return cached.(*core.ReleaseNotes)
	}

	notes := f.fetchUncached(ctx, upd)
	f.cache.Store(cacheKey, notes)
	return notes
}

func (f *Fetcher) fetchUncached(ctx context.Context, upd core.Update) *core.ReleaseNotes {
	owner, repo, ok := f.resolveGitHubRepo(ctx, upd)
	if !ok {
		return &core.ReleaseNotes{
			Source:    "Registry metadata",
			URL:       upd.Homepage,
			FetchedAt: time.Now(),
			Error:     "no GitHub repository found for release notes",
		}
	}

	releases, err := f.fetchGitHubReleases(ctx, owner, repo)
	if err != nil {
		return &core.ReleaseNotes{
			Source:    fmt.Sprintf("github.com/%s/%s", owner, repo),
			URL:       fmt.Sprintf("https://github.com/%s/%s/releases", owner, repo),
			FetchedAt: time.Now(),
			Error:     err.Error(),
		}
	}

	rel, found := matchRelease(releases, upd.LatestVersion)
	if !found {
		return &core.ReleaseNotes{
			Source:    fmt.Sprintf("github.com/%s/%s", owner, repo),
			URL:       fmt.Sprintf("https://github.com/%s/%s/releases", owner, repo),
			FetchedAt: time.Now(),
			Error:     "matching release notes not published on GitHub",
		}
	}

	summary, breaking := ParseReleaseBody(rel.Body)
	return &core.ReleaseNotes{
		Source:      fmt.Sprintf("GitHub Release %s", rel.TagName),
		URL:         rel.HTMLURL,
		Summary:     summary,
		Breaking:    breaking,
		HasBreaking: len(breaking) > 0,
		FetchedAt:   time.Now(),
	}
}

func (f *Fetcher) resolveGitHubRepo(ctx context.Context, upd core.Update) (string, string, bool) {
	if o, r, ok := ExtractGitHubRepo(upd.RepoURL); ok {
		return o, r, true
	}
	if o, r, ok := ExtractGitHubRepo(upd.Homepage); ok {
		return o, r, true
	}

	switch upd.ProviderID {
	case "npm", "pnpm", "yarn", "bun":
		if repoURL := f.lookupNPMRepo(ctx, upd.Name); repoURL != "" {
			if o, r, ok := ExtractGitHubRepo(repoURL); ok {
				return o, r, true
			}
		}
	case "gem":
		if repoURL := f.lookupGemRepo(ctx, upd.Name); repoURL != "" {
			if o, r, ok := ExtractGitHubRepo(repoURL); ok {
				return o, r, true
			}
		}
	}
	return "", "", false
}

func (f *Fetcher) lookupNPMRepo(ctx context.Context, pkg string) string {
	u := f.npmBaseURL + "/" + url.PathEscape(pkg) + "/latest"
	var body struct {
		Homepage   string `json:"homepage"`
		Repository any    `json:"repository"`
	}
	if err := f.getJSON(ctx, u, &body, false); err != nil {
		return ""
	}
	switch v := body.Repository.(type) {
	case string:
		if strings.Contains(v, "github.com") {
			return v
		}
	case map[string]any:
		if raw, ok := v["url"].(string); ok && strings.Contains(raw, "github.com") {
			return raw
		}
	}
	return body.Homepage
}

func (f *Fetcher) lookupGemRepo(ctx context.Context, gem string) string {
	u := f.gemBaseURL + "/api/v1/gems/" + url.PathEscape(gem) + ".json"
	var body struct {
		SourceCodeURI string `json:"source_code_uri"`
		HomepageURI   string `json:"homepage_uri"`
	}
	if err := f.getJSON(ctx, u, &body, false); err != nil {
		return ""
	}
	if strings.Contains(body.SourceCodeURI, "github.com") {
		return body.SourceCodeURI
	}
	return body.HomepageURI
}

type githubRelease struct {
	TagName    string `json:"tag_name"`
	Name       string `json:"name"`
	Body       string `json:"body"`
	HTMLURL    string `json:"html_url"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

func (f *Fetcher) fetchGitHubReleases(ctx context.Context, owner, repo string) ([]githubRelease, error) {
	u := fmt.Sprintf("%s/repos/%s/%s/releases?per_page=8", f.apiBaseURL, url.PathEscape(owner), url.PathEscape(repo))
	var releases []githubRelease
	if err := f.getJSON(ctx, u, &releases, true); err != nil {
		return nil, err
	}
	return releases, nil
}

func (f *Fetcher) getJSON(ctx context.Context, rawURL string, dst any, githubAuth bool) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "mac-upgrader/1.0 (+https://github.com/miskith/mac-upgrader)")
	req.Header.Set("Accept", "application/vnd.github+json")
	if githubAuth && f.githubToken != "" {
		req.Header.Set("Authorization", "Bearer "+f.githubToken)
	}

	resp, err := f.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("GitHub API rate limit reached (set GITHUB_TOKEN to increase limits)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d fetching release notes", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func matchRelease(releases []githubRelease, latestVersion string) (githubRelease, bool) {
	norm := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(latestVersion), "v"))
	if norm == "" {
		return githubRelease{}, false
	}

	// Exact or suffix match on tag_name first (e.g. "v2.0.0", "2.0.0", "bun-v1.2.3").
	for _, r := range releases {
		if r.Draft {
			continue
		}
		tag := strings.ToLower(strings.TrimPrefix(r.TagName, "v"))
		if tag == norm || strings.HasSuffix(tag, "-v"+norm) || strings.HasSuffix(tag, "-"+norm) || strings.HasSuffix(tag, "/"+norm) {
			return r, true
		}
	}

	// Fallback: first non-draft, non-prerelease release mentioning the version in tag or title.
	for _, r := range releases {
		if r.Draft || r.Prerelease {
			continue
		}
		if strings.Contains(strings.ToLower(r.TagName), norm) || strings.Contains(strings.ToLower(r.Name), norm) {
			return r, true
		}
	}
	return githubRelease{}, false
}

// ParseReleaseBody extracts short summary bullets and breaking-change highlights
// from markdown release notes.
func ParseReleaseBody(body string) (summary []string, breaking []string) {
	const (
		maxBreaking = 5
		maxSummary  = 5
		maxLineLen  = 140
	)

	inBreakingSection := false
	inCodeBlock := false

	for _, rawLine := range strings.Split(body, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "```") {
			inCodeBlock = !inCodeBlock
			continue
		}
		if inCodeBlock || line == "" || strings.HasPrefix(line, "<!--") {
			continue
		}

		// Track markdown headings.
		if strings.HasPrefix(line, "#") {
			heading := strings.ToLower(strings.TrimSpace(strings.TrimLeft(line, "#")))
			inBreakingSection = strings.Contains(heading, "breaking") ||
				strings.Contains(heading, "migration") ||
				strings.Contains(heading, "deprecat") ||
				strings.Contains(heading, "removed")
			continue
		}

		// Skip noise lines (full changelog links, checksums, horizontal rules).
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "full changelog") ||
			strings.HasPrefix(lower, "**full changelog**") ||
			strings.HasPrefix(line, "---") ||
			strings.HasPrefix(line, "***") {
			continue
		}

		isBullet := strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "• ")
		cleaned := cleanMarkdownLine(line)
		if len(cleaned) < 8 {
			continue
		}
		if len(cleaned) > maxLineLen {
			cleaned = cleaned[:maxLineLen-1] + "…"
		}

		if inBreakingSection || breakingWordRe.MatchString(cleaned) {
			if len(breaking) < maxBreaking && !containsString(breaking, cleaned) {
				breaking = append(breaking, cleaned)
			}
			continue
		}

		if isBullet && len(summary) < maxSummary && !containsString(summary, cleaned) {
			summary = append(summary, cleaned)
		}
	}

	// If no bullet points were found, grab first non-heading paragraph line.
	if len(summary) == 0 && len(breaking) == 0 {
		for _, rawLine := range strings.Split(body, "\n") {
			line := strings.TrimSpace(rawLine)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "```") || strings.HasPrefix(line, "<!--") {
				continue
			}
			cleaned := cleanMarkdownLine(line)
			if len(cleaned) >= 12 {
				if len(cleaned) > maxLineLen {
					cleaned = cleaned[:maxLineLen-1] + "…"
				}
				summary = append(summary, cleaned)
				break
			}
		}
	}

	return summary, breaking
}

func cleanMarkdownLine(s string) string {
	s = strings.TrimLeft(s, "-*• ")
	s = mdLinkRe.ReplaceAllString(s, "$1")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	s = strings.ReplaceAll(s, "`", "")
	s = whitespaceRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}
