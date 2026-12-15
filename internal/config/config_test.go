package config

import (
	"reflect"
	"testing"
)

func TestParseConfig(t *testing.T) {
	raw := `
# User config
exclude = ["macos", "gem"]
pin = ["brew-formula:postgresql@16", "npm:npm"] # pinned
greedy_casks = true
brew_update = false
fetch_notes = false
concurrency = 8
`
	cfg := Parse(raw)
	if !reflect.DeepEqual(cfg.Exclude, []string{"macos", "gem"}) {
		t.Errorf("Exclude = %v", cfg.Exclude)
	}
	if !reflect.DeepEqual(cfg.Pin, []string{"brew-formula:postgresql@16", "npm:npm"}) {
		t.Errorf("Pin = %v", cfg.Pin)
	}
	if !cfg.GreedyCasks || cfg.BrewUpdate || cfg.FetchNotes || cfg.Concurrency != 8 {
		t.Errorf("unexpected scalar config: %+v", cfg)
	}
}

func TestParseMultilineArrays(t *testing.T) {
	raw := `
exclude = [
  "macos",
  "gem", # inline comment
]
pin = [
  "brew-formula:go",
]
`
	cfg := Parse(raw)
	if !reflect.DeepEqual(cfg.Exclude, []string{"macos", "gem"}) {
		t.Fatalf("multiline Exclude = %v", cfg.Exclude)
	}
	if !reflect.DeepEqual(cfg.Pin, []string{"brew-formula:go"}) {
		t.Fatalf("multiline Pin = %v", cfg.Pin)
	}
}
