package history

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/miskith/mac-upgrader/internal/core"
)

func TestStoreRecordAndReadRecent(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(filepath.Join(dir, "history.jsonl"))

	err := store.Record(core.UpgradeResult{
		Update: core.Update{
			ProviderID:     "brew-formula",
			ProviderName:   "Homebrew Formulae",
			Name:           "ripgrep",
			CurrentVersion: "14.1.0",
			LatestVersion:  "15.0.0",
			Bump:           core.BumpMajor,
		},
		Success:  true,
		Command:  "brew upgrade --formula ripgrep",
		Duration: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("Record failed: %v", err)
	}

	// Dry-run entries should not be persisted.
	if err := store.Record(core.UpgradeResult{DryRun: true}); err != nil {
		t.Fatalf("DryRun Record failed: %v", err)
	}

	entries, err := store.ReadRecent(10)
	if err != nil {
		t.Fatalf("ReadRecent failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Package != "ripgrep" || !entries[0].Success {
		t.Fatalf("unexpected entries: %+v", entries)
	}
}
