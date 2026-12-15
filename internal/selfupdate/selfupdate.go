package selfupdate

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/semver"
)

const (
	defaultAPIBaseURL = "https://api.github.com"
	repoSlug          = "miskith/mac-upgrader"
	maxChecksumBytes  = 64 * 1024        // 64 KiB
	maxBinaryBytes    = 64 * 1024 * 1024 // 64 MiB
)

var gitDescribeSuffixRe = regexp.MustCompile(`-\d+-g[0-9a-fA-F]+$`)

// ReleaseInfo describes an available mac-upgrader GitHub Release.
type ReleaseInfo struct {
	CurrentVersion string
	LatestVersion  string
	AssetName      string
	AssetURL       string
	ChecksumsURL   string
	ReleaseURL     string
	HasUpdate      bool
	Bump           core.BumpType
}

// Updater checks for and applies SHA256-verified self-updates from GitHub Releases.
type Updater struct {
	Client     *http.Client
	Runner     detect.Runner
	APIBaseURL string // defaults to https://api.github.com; overridable in tests
	GOOS       string // defaults to runtime.GOOS
	GOARCH     string // defaults to runtime.GOARCH
	TempDir    string // defaults to os.TempDir()
}

// NewUpdater builds an Updater with production defaults.
func NewUpdater(client *http.Client, runner detect.Runner) *Updater {
	if client == nil {
		client = &http.Client{}
	}
	if runner == nil {
		runner = detect.NewOSRunner()
	}
	return &Updater{
		Client:     client,
		Runner:     runner,
		APIBaseURL: defaultAPIBaseURL,
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
		TempDir:    os.TempDir(),
	}
}

// CanSelfUpdate reports whether execPath + currentVersion represent a standalone,
// released binary eligible for self-update (not Homebrew-managed, not a temp/`go run`
// binary, and not a dev/dirty/git-describe build).
func (u *Updater) CanSelfUpdate(execPath, currentVersion string) (bool, string) {
	if execPath == "" {
		return false, "could not resolve executable path"
	}
	targetPath := execPath
	if resolved, err := u.Runner.EvalSymlinks(execPath); err == nil && resolved != "" {
		targetPath = resolved
	}
	if u.isTempBinary(targetPath) {
		return false, "running temporary binary"
	}
	if detect.IsBrewManaged(u.Runner, targetPath) {
		return false, "managed by Homebrew (upgrade via brew)"
	}
	if !isReleaseVersion(currentVersion) {
		return false, "running development build"
	}
	return true, ""
}

// ValidateRelease verifies that a ReleaseInfo contains valid HTTPS download and checksum URLs.
func ValidateRelease(info ReleaseInfo) error {
	if info.AssetURL == "" {
		return fmt.Errorf("release v%s does not contain asset %s", info.LatestVersion, info.AssetName)
	}
	if info.ChecksumsURL == "" {
		return fmt.Errorf("release v%s is missing checksums.txt; refusing unverified binary download", info.LatestVersion)
	}
	if err := requireHTTPS(info.AssetURL, "asset"); err != nil {
		return err
	}
	if err := requireHTTPS(info.ChecksumsURL, "checksums.txt"); err != nil {
		return err
	}
	return nil
}

func requireHTTPS(rawURL, label string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" {
		return fmt.Errorf("refusing non-HTTPS %s URL: %q", label, rawURL)
	}
	return nil
}

func isReleaseVersion(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" || !strings.Contains(s, ".") {
		return false
	}
	lower := strings.ToLower(s)
	if lower == "dev" || strings.Contains(lower, "-dirty") {
		return false
	}
	if gitDescribeSuffixRe.MatchString(s) {
		return false
	}
	_, ok := semver.Parse(s)
	return ok
}

func (u *Updater) httpClient() *http.Client {
	var c http.Client
	if u.Client != nil {
		c = *u.Client
	}
	prev := c.CheckRedirect
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL == nil || !strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("refusing redirect to non-HTTPS URL: %v", req.URL)
		}
		if prev != nil {
			return prev(req, via)
		}
		if len(via) >= 10 {
			return fmt.Errorf("stopped after 10 redirects")
		}
		return nil
	}
	return &c
}

// Check queries GitHub Releases for the latest mac-upgrader version and matching binary asset.
func (u *Updater) Check(ctx context.Context, currentVersion string) (ReleaseInfo, error) {
	goos := u.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := u.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	assetName := fmt.Sprintf("mac-upgrader-%s-%s", goos, goarch)

	base := strings.TrimRight(u.APIBaseURL, "/")
	if base == "" {
		base = defaultAPIBaseURL
	}
	reqURL := fmt.Sprintf("%s/repos/%s/releases/latest", base, repoSlug)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return ReleaseInfo{}, err
	}
	req.Header.Set("User-Agent", "mac-upgrader/1.0 (+https://github.com/"+repoSlug+")")
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := u.httpClient().Do(req)
	if err != nil {
		return ReleaseInfo{}, fmt.Errorf("fetch latest release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return ReleaseInfo{}, fmt.Errorf("GitHub API rate limit reached (set GITHUB_TOKEN to increase limits)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ReleaseInfo{}, fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
	}

	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return ReleaseInfo{}, fmt.Errorf("decode release json: %w", err)
	}

	latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	curNorm := strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")

	info := ReleaseInfo{
		CurrentVersion: curNorm,
		LatestVersion:  latest,
		AssetName:      assetName,
		ReleaseURL:     rel.HTMLURL,
		Bump:           semver.ClassifyBump(curNorm, latest),
	}

	for _, a := range rel.Assets {
		switch a.Name {
		case assetName:
			info.AssetURL = a.BrowserDownloadURL
		case "checksums.txt":
			info.ChecksumsURL = a.BrowserDownloadURL
		}
	}

	if isReleaseVersion(curNorm) {
		curV, ok1 := semver.Parse(curNorm)
		latV, ok2 := semver.Parse(latest)
		if ok1 && ok2 && semver.Compare(latV, curV) > 0 {
			info.HasUpdate = true
		}
	}

	return info, nil
}

// Apply downloads the release binary, verifies its SHA256 against checksums.txt,
// and atomically replaces the resolved executable on disk.
func (u *Updater) Apply(ctx context.Context, info ReleaseInfo, execPath string, logf func(format string, args ...any)) error {
	emit := func(format string, args ...any) {
		if logf != nil {
			logf(format, args...)
		}
	}

	if execPath == "" {
		return fmt.Errorf("cannot self-update: empty executable path")
	}
	targetPath, err := u.Runner.EvalSymlinks(execPath)
	if err != nil {
		return fmt.Errorf("resolve executable symlinks for %s: %w", execPath, err)
	}
	if targetPath == "" {
		return fmt.Errorf("resolve executable symlinks for %s: empty target path", execPath)
	}
	if ok, reason := u.CanSelfUpdate(targetPath, info.CurrentVersion); !ok {
		return fmt.Errorf("cannot self-update: %s", reason)
	}
	if err := ValidateRelease(info); err != nil {
		return err
	}

	emit("Fetching checksums.txt for v%s...", info.LatestVersion)
	expectedHash, err := u.fetchExpectedSHA256(ctx, info.ChecksumsURL, info.AssetName)
	if err != nil {
		return err
	}

	// Preserve existing permissions without widening group/other execute bits.
	perm := os.FileMode(0o755)
	if st, err := os.Stat(targetPath); err == nil {
		perm = st.Mode().Perm() | 0o100
	}

	// Stage in the target binary's directory so os.Rename is atomic on the same filesystem.
	targetDir := filepath.Dir(targetPath)
	tmpFile, err := os.CreateTemp(targetDir, ".mac-upgrader-update-*")
	if err != nil {
		return fmt.Errorf("create staging file in %s: %w", targetDir, err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	emit("Downloading %s...", info.AssetName)
	actualHash, err := u.downloadAndHash(ctx, info.AssetURL, tmpFile)
	if err != nil {
		_ = tmpFile.Close()
		return err
	}

	if !strings.EqualFold(actualHash, expectedHash) {
		_ = tmpFile.Close()
		return fmt.Errorf("SHA256 mismatch for %s: got %s, want %s", info.AssetName, actualHash, expectedHash)
	}
	emit("Verified SHA256 (%s…)", actualHash[:12])

	if err := tmpFile.Chmod(perm); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod staged binary: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("sync staged binary: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close staged binary: %w", err)
	}

	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("replace %s: %w", targetPath, err)
	}
	cleanupTmp = false

	emit("Updated mac-upgrader v%s → v%s at %s", info.CurrentVersion, info.LatestVersion, targetPath)
	return nil
}

func (u *Updater) fetchExpectedSHA256(ctx context.Context, checksumsURL, assetName string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumsURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "mac-upgrader/1.0 (+https://github.com/"+repoSlug+")")

	resp, err := u.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("download checksums.txt: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("download checksums.txt: HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxChecksumBytes))
	if err != nil {
		return "", fmt.Errorf("read checksums.txt: %w", err)
	}

	hash, ok := ParseChecksum(string(body), assetName)
	if !ok {
		return "", fmt.Errorf("checksum for %s not found in checksums.txt", assetName)
	}
	return hash, nil
}

// ParseChecksum extracts the 64-char hex SHA256 digest for targetFile from shasum output.
func ParseChecksum(content, targetFile string) (string, bool) {
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		hash := strings.TrimSpace(fields[0])
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		name = filepath.Base(name)
		if name == targetFile && isValidSHA256Hex(hash) {
			return strings.ToLower(hash), true
		}
	}
	return "", false
}

func isValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (u *Updater) downloadAndHash(ctx context.Context, assetURL string, dst io.Writer) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "mac-upgrader/1.0 (+https://github.com/"+repoSlug+")")

	resp, err := u.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("download binary: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("download binary: HTTP %d", resp.StatusCode)
	}

	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, maxBinaryBytes+1)
	n, err := io.Copy(io.MultiWriter(dst, hasher), limited)
	if err != nil {
		return "", fmt.Errorf("write staged binary: %w", err)
	}
	if n == 0 {
		return "", fmt.Errorf("downloaded binary is empty")
	}
	if n > maxBinaryBytes {
		return "", fmt.Errorf("downloaded binary exceeds %d byte safety limit", maxBinaryBytes)
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func (u *Updater) isTempBinary(path string) bool {
	clean := filepath.Clean(path)
	if strings.Contains(clean, string(filepath.Separator)+"go-build") {
		return true
	}
	if u.TempDir == "" {
		return false
	}
	tempCandidates := []string{filepath.Clean(u.TempDir)}
	if resolvedTmp, err := u.Runner.EvalSymlinks(u.TempDir); err == nil && resolvedTmp != "" {
		tempCandidates = append(tempCandidates, filepath.Clean(resolvedTmp))
	}
	for _, t := range tempCandidates {
		if strings.HasPrefix(clean, t+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
