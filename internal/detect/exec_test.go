package detect

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type stubRunner struct {
	symlinks map[string]string
	env      map[string]string
}

func (s *stubRunner) LookPath(string) (string, error) { return "", errors.New("unused") }
func (s *stubRunner) Run(context.Context, string, ...string) (CmdResult, error) {
	return CmdResult{}, errors.New("unused")
}
func (s *stubRunner) RunStream(context.Context, func(string), string, ...string) error {
	return errors.New("unused")
}
func (s *stubRunner) EvalSymlinks(p string) (string, error) {
	if v, ok := s.symlinks[p]; ok {
		return v, nil
	}
	return p, nil
}
func (s *stubRunner) Env(k string) string { return s.env[k] }
func (s *stubRunner) ReadFile(string) ([]byte, error) {
	return nil, errors.New("unused")
}

func TestIsBrewManaged(t *testing.T) {
	r := &stubRunner{
		symlinks: map[string]string{
			"/opt/homebrew/bin/uv":       "/opt/homebrew/Cellar/uv/0.13.15/bin/uv",
			"/usr/local/bin/mytool":      "/usr/local/Cellar/mytool/1.0/bin/mytool",
			"/usr/local/bin/standalone":  "/usr/local/bin/standalone",
			"/Users/miski/.cargo/bin/rg": "/Users/miski/.cargo/bin/rg",
			"/custom/brew/bin/flutter":   "/custom/brew/share/flutter/bin/flutter",
		},
		env: map[string]string{
			"HOMEBREW_PREFIX": "/usr/local",
		},
	}

	cases := []struct {
		path string
		want bool
	}{
		{"/opt/homebrew/bin/uv", true},
		{"/usr/local/bin/mytool", true},
		{"/usr/local/bin/standalone", false},
		{"/Users/miski/.cargo/bin/rg", false},
		{"", false},
	}

	for _, tc := range cases {
		if got := IsBrewManaged(r, tc.path); got != tc.want {
			t.Errorf("IsBrewManaged(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestDrainLinesLongProgressWithoutDeadlock(t *testing.T) {
	// Simulate a >64KB line without newlines followed by \r progress updates.
	huge := strings.Repeat("x", 80*1024) + "\rstep 1\rstep 2\nfinal line"
	var got []string
	drainLines(strings.NewReader(huge), func(line string) {
		got = append(got, line)
	})
	if len(got) != 4 {
		t.Fatalf("expected 4 emitted lines, got %d", len(got))
	}
	if len(got[0]) != maxStreamLineBytes {
		t.Fatalf("expected oversized line capped at %d bytes, got %d", maxStreamLineBytes, len(got[0]))
	}
	if got[1] != "step 1" || got[2] != "step 2" || got[3] != "final line" {
		t.Fatalf("unexpected trailing lines: %v", got[1:])
	}
}
