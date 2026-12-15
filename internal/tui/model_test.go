package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/miskith/mac-upgrader/internal/core"
)

type fakeProvider struct {
	id      string
	name    string
	updates []core.Update
}

func (f *fakeProvider) ID() string              { return f.id }
func (f *fakeProvider) Name() string            { return f.name }
func (f *fakeProvider) Category() core.Category { return core.CategorySystem }
func (f *fakeProvider) Description() string     { return "fake" }
func (f *fakeProvider) Detect(context.Context) core.Detection {
	return core.Detection{Available: true, Version: "1.0.0"}
}
func (f *fakeProvider) CheckUpdates(context.Context, core.CheckOptions) ([]core.Update, error) {
	return f.updates, nil
}
func (f *fakeProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"fake", "upgrade", upd.Name}
}
func (f *fakeProvider) Upgrade(_ context.Context, _ core.Update, onOutput func(string)) error {
	if onOutput != nil {
		onOutput("upgraded ok")
	}
	return nil
}

func TestTUIWorkflowTransitions(t *testing.T) {
	p := &fakeProvider{
		id:   "brew-formula",
		name: "Homebrew Formulae",
		updates: []core.Update{
			{ProviderID: "brew-formula", ProviderName: "Homebrew Formulae", Name: "ripgrep", CurrentVersion: "14.1.0", LatestVersion: "15.0.0", Bump: core.BumpMajor},
			{ProviderID: "brew-formula", ProviderName: "Homebrew Formulae", Name: "jq", CurrentVersion: "1.7.0", LatestVersion: "1.7.1", Bump: core.BumpPatch},
		},
	}

	m := NewModel(Options{
		Providers:  []core.Provider{p},
		DryRun:     true,
		FetchNotes: false,
	})

	// 1. Complete detection.
	next, _ := m.Update(detectedMsg{
		statuses: []core.ProviderStatus{{Provider: p, Detection: p.Detect(context.Background())}},
	})
	m = next.(Model)
	if m.screen != ScreenSelectProviders {
		t.Fatalf("expected ScreenSelectProviders, got %v", m.screen)
	}
	if !strings.Contains(m.View(), "Homebrew Formulae") {
		t.Fatalf("expected provider name in view")
	}

	// 2. Simulate check results arriving and channel closing.
	m.checkStates = []checkState{{provider: p}}
	m.screen = ScreenChecking
	next, _ = m.Update(checkEventMsg{
		result: core.CheckResult{ProviderID: p.ID(), ProviderName: p.Name(), Updates: p.updates},
	})
	m = next.(Model)
	next, _ = m.Update(checkEventMsg{closed: true})
	m = next.(Model)

	if m.screen != ScreenSelectUpdates {
		t.Fatalf("expected ScreenSelectUpdates, got %v", m.screen)
	}
	if len(m.updates) != 2 {
		t.Fatalf("expected 2 updates, got %d", len(m.updates))
	}

	// 3. Press 'm' to select non-major updates only.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	m = next.(Model)
	sel := m.selectedUpdates()
	if len(sel) != 1 || sel[0].Name != "jq" {
		t.Fatalf("expected only non-major update jq selected after 'm', got %+v", sel)
	}

	// 4. Press 'i' to open release notes inspector.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	m = next.(Model)
	if !m.showInspector {
		t.Fatalf("expected inspector to be visible after pressing i")
	}
	if !strings.Contains(m.View(), "Release Notes") {
		t.Fatalf("expected Release Notes panel in view")
	}
}
