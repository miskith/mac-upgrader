package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type stubRunner struct {
	symlinks map[string]string
}

func (s *stubRunner) LookPath(string) (string, error) { return "", errors.New("unused") }
func (s *stubRunner) Run(context.Context, string, ...string) (detect.CmdResult, error) {
	return detect.CmdResult{}, nil
}
func (s *stubRunner) RunStream(context.Context, func(string), string, ...string) error { return nil }
func (s *stubRunner) EvalSymlinks(p string) (string, error) {
	if v, ok := s.symlinks[p]; ok {
		return v, nil
	}
	return p, nil
}
func (s *stubRunner) Env(string) string               { return "" }
func (s *stubRunner) ReadFile(string) ([]byte, error) { return nil, errors.New("unused") }

func TestCheckAndApplyVerifiesSHA256AndReplacesBinaryAtomically(t *testing.T) {
	newPayload := []byte("#!/bin/sh\necho v0.2.0\n")
	sum := sha256.Sum256(newPayload)
	validHash := hex.EncodeToString(sum[:])

	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.String() {
			case "https://api.github.com/repos/miskith/mac-upgrader/releases/latest":
				body := `{
					"tag_name": "v0.2.0",
					"html_url": "https://github.com/miskith/mac-upgrader/releases/tag/v0.2.0",
					"assets": [
						{"name": "mac-upgrader-darwin-arm64", "browser_download_url": "https://downloads.example/mac-upgrader-darwin-arm64"},
						{"name": "checksums.txt", "browser_download_url": "https://downloads.example/checksums.txt"}
					]
				}`
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
			case "https://downloads.example/checksums.txt":
				body := validHash + "  mac-upgrader-darwin-arm64\n"
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
			case "https://downloads.example/mac-upgrader-darwin-arm64":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(newPayload))), Header: make(http.Header)}, nil
			default:
				return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("not found")), Header: make(http.Header)}, nil
			}
		}),
	}

	tmp := t.TempDir()
	binPath := filepath.Join(tmp, "mac-upgrader")
	if err := os.WriteFile(binPath, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	u := &Updater{
		Client:     client,
		Runner:     &stubRunner{},
		APIBaseURL: "https://api.github.com",
		GOOS:       "darwin",
		GOARCH:     "arm64",
		TempDir:    "/nonexistent/tmp",
	}

	info, err := u.Check(context.Background(), "v0.1.0")
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !info.HasUpdate || info.LatestVersion != "0.2.0" || info.Bump != core.BumpMinor {
		t.Fatalf("unexpected ReleaseInfo: %+v", info)
	}

	if err := u.Apply(context.Background(), info, binPath, nil); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	got, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(newPayload) {
		t.Fatalf("binary content mismatch: got %q, want %q", string(got), string(newPayload))
	}
}

func TestApplyRejectsChecksumMismatchAndBrewManaged(t *testing.T) {
	badHash := strings.Repeat("a", 64)
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.String() {
			case "https://downloads.example/checksums.txt":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(badHash + "  mac-upgrader-darwin-arm64\n")), Header: make(http.Header)}, nil
			case "https://downloads.example/mac-upgrader-darwin-arm64":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("tampered-binary")), Header: make(http.Header)}, nil
			default:
				return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("not found")), Header: make(http.Header)}, nil
			}
		}),
	}

	tmp := t.TempDir()
	binPath := filepath.Join(tmp, "mac-upgrader")
	_ = os.WriteFile(binPath, []byte("original"), 0o755)

	u := &Updater{
		Client:     client,
		Runner:     &stubRunner{},
		APIBaseURL: "https://api.github.com",
		GOOS:       "darwin",
		GOARCH:     "arm64",
		TempDir:    "/nonexistent/tmp",
	}
	info := ReleaseInfo{
		CurrentVersion: "0.1.0",
		LatestVersion:  "0.2.0",
		AssetName:      "mac-upgrader-darwin-arm64",
		AssetURL:       "https://downloads.example/mac-upgrader-darwin-arm64",
		ChecksumsURL:   "https://downloads.example/checksums.txt",
		HasUpdate:      true,
	}

	if err := u.Apply(context.Background(), info, binPath, nil); err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("expected SHA256 mismatch error, got %v", err)
	}
	// Original binary must remain untouched and staging files must be cleaned up on mismatch.
	got, _ := os.ReadFile(binPath)
	if string(got) != "original" {
		t.Fatalf("original binary was modified on checksum mismatch")
	}
	if matches, _ := filepath.Glob(filepath.Join(tmp, ".mac-upgrader-update-*")); len(matches) != 0 {
		t.Fatalf("expected staging files cleaned up on checksum mismatch, found %v", matches)
	}

	// Brew-managed binary must be refused.
	if ok, _ := u.CanSelfUpdate("/opt/homebrew/bin/mac-upgrader", "0.1.0"); ok {
		t.Fatalf("expected brew-managed binary to be ineligible for self-update")
	}
	// Dev build must be refused.
	if ok, _ := u.CanSelfUpdate(binPath, "dev"); ok {
		t.Fatalf("expected dev build to be ineligible for self-update")
	}
}

func TestSelfUpdateEdgeCasesSymlinksPermissionsDirtyAndTempCleanup(t *testing.T) {
	newPayload := []byte("#!/bin/sh\necho v0.2.0\n")
	sum := sha256.Sum256(newPayload)
	validHash := hex.EncodeToString(sum[:])

	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.String() {
			case "https://downloads.example/checksums.txt":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(validHash + "  mac-upgrader-darwin-arm64\n")), Header: make(http.Header)}, nil
			case "https://downloads.example/mac-upgrader-darwin-arm64":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(newPayload))), Header: make(http.Header)}, nil
			default:
				return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("not found")), Header: make(http.Header)}, nil
			}
		}),
	}

	tmp := t.TempDir()
	realBin := filepath.Join(tmp, "mac-upgrader-real")
	if err := os.WriteFile(realBin, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(tmp, "mac-upgrader-link")
	if err := os.Symlink(realBin, linkPath); err != nil {
		t.Fatal(err)
	}

	u := &Updater{
		Client:     client,
		Runner:     detect.NewOSRunner(),
		APIBaseURL: "https://api.github.com",
		GOOS:       "darwin",
		GOARCH:     "arm64",
		TempDir:    "/nonexistent/tmp",
	}

	// Reject dev / dirty / git-describe / all-digit SHA / temp / Homebrew Cellar binaries.
	for _, badVer := range []string{"dev", "v0.1.0-dirty", "v0.1.0-3-gabcdef0", "9910117", ""} {
		if ok, _ := u.CanSelfUpdate(realBin, badVer); ok {
			t.Fatalf("expected version %q to be ineligible for self-update", badVer)
		}
	}
	if ok, _ := u.CanSelfUpdate("/var/folders/xx/go-build123/mac-upgrader", "v0.1.0"); ok {
		t.Fatalf("expected go-build temp binary to be ineligible")
	}

	// Standalone symlink in /opt/homebrew/bin pointing to standalone binary must be allowed,
	// whereas symlink into /opt/homebrew/Cellar must be blocked.
	symRunner := &stubRunner{
		symlinks: map[string]string{
			"/opt/homebrew/bin/mac-upgrader": realBin,
			"/opt/homebrew/bin/brew-managed": "/opt/homebrew/Cellar/mac-upgrader/0.1.0/bin/mac-upgrader",
		},
	}
	uSym := &Updater{Client: client, Runner: symRunner, GOOS: "darwin", GOARCH: "arm64", TempDir: "/nonexistent/tmp"}
	if ok, reason := uSym.CanSelfUpdate("/opt/homebrew/bin/mac-upgrader", "v0.1.0"); !ok {
		t.Fatalf("expected standalone binary linked from /opt/homebrew/bin to be eligible, got %q", reason)
	}
	if ok, _ := uSym.CanSelfUpdate("/opt/homebrew/bin/brew-managed", "v0.1.0"); ok {
		t.Fatalf("expected Cellar binary to be blocked")
	}

	// ValidateRelease rejects missing asset, missing checksums, and non-HTTPS URLs.
	if err := ValidateRelease(ReleaseInfo{LatestVersion: "0.2.0", AssetName: "a"}); err == nil {
		t.Fatalf("expected missing AssetURL error")
	}
	if err := ValidateRelease(ReleaseInfo{LatestVersion: "0.2.0", AssetURL: "http://example.com/bin", ChecksumsURL: "https://example.com/c"}); err == nil {
		t.Fatalf("expected non-HTTPS URL error")
	}

	// Applying via symlink replaces realBin while preserving symlink and 0o700 mode.
	info := ReleaseInfo{
		CurrentVersion: "0.1.0",
		LatestVersion:  "0.2.0",
		AssetName:      "mac-upgrader-darwin-arm64",
		AssetURL:       "https://downloads.example/mac-upgrader-darwin-arm64",
		ChecksumsURL:   "https://downloads.example/checksums.txt",
		HasUpdate:      true,
	}
	if err := u.Apply(context.Background(), info, linkPath, nil); err != nil {
		t.Fatalf("Apply via symlink failed: %v", err)
	}
	linfo, err := os.Lstat(linkPath)
	if err != nil || linfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected symlink at %s to be preserved", linkPath)
	}
	rinfo, err := os.Stat(realBin)
	if err != nil || rinfo.Mode().Perm() != 0o700 {
		t.Fatalf("expected permissions 0700 preserved, got %o (err=%v)", rinfo.Mode().Perm(), err)
	}

	// Verify no leftover staging files after atomic rename.
	matches, _ := filepath.Glob(filepath.Join(tmp, ".mac-upgrader-update-*"))
	if len(matches) != 0 {
		t.Fatalf("expected no leftover staging files, found %v", matches)
	}
}
