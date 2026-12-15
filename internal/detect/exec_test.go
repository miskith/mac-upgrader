package detect

import (
	"context"
	"errors"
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
			"/Users/miski/.cargo/bin/rg": "/Users/miski/.cargo/bin/rg",
			"/custom/brew/bin/flutter":   "/custom/brew/share/flutter/bin/flutter",
		},
		env: map[string]string{
			"HOMEBREW_PREFIX": "/custom/brew",
		},
	}

	cases := []struct {
		path string
		want bool
	}{
		{"/opt/homebrew/bin/uv", true},
		{"/usr/local/bin/mytool", true},
		{"/Users/miski/.cargo/bin/rg", false},
		{"/custom/brew/bin/flutter", true},
		{"", false},
	}

	for _, tc := range cases {
		if got := IsBrewManaged(r, tc.path); got != tc.want {
			t.Errorf("IsBrewManaged(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}
