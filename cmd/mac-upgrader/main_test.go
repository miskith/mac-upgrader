package main

import (
	"reflect"
	"testing"
)

func TestResolveEffectiveExcludes(t *testing.T) {
	// Explicit --only should override config.toml exclude, while keeping explicit CLI --exclude.
	got := resolveEffectiveExcludes([]string{"gem"}, []string{"macos", "gem"}, nil)
	if len(got) != 0 {
		t.Fatalf("expected --only to override cfg.Exclude, got %v", got)
	}

	got = resolveEffectiveExcludes([]string{"gem", "npm"}, []string{"macos", "gem"}, []string{"npm"})
	if !reflect.DeepEqual(got, []string{"npm"}) {
		t.Fatalf("expected explicit CLI --exclude to still apply with --only, got %v", got)
	}

	got = resolveEffectiveExcludes(nil, []string{"macos"}, []string{"gem"})
	if !reflect.DeepEqual(got, []string{"macos", "gem"}) {
		t.Fatalf("expected merged excludes when --only is empty, got %v", got)
	}
}

func TestNeedsGitHubAPI(t *testing.T) {
	if needsGitHubAPI([]string{"brew-formula", "npm"}, nil) {
		t.Fatalf("expected false when only brew-formula and npm are requested")
	}
	if !needsGitHubAPI([]string{"gh"}, nil) {
		t.Fatalf("expected true when gh is requested")
	}
	if needsGitHubAPI(nil, []string{"bun", "gh", "mac-upgrader"}) {
		t.Fatalf("expected false when bun, gh, and mac-upgrader are all excluded")
	}
}
