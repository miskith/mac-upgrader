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
	if !cfg.GreedyCasks || cfg.FetchNotes || cfg.Concurrency != 8 {
		t.Errorf("unexpected scalar config: %+v", cfg)
	}
}
