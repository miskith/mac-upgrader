package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/selfinstall"
)

type fakeProvider struct {
	id      string
	name    string
	updates []core.Update
}

func (f *fakeProvider) ID() string              { return f.id }
func (f *fakeProvider) Name() string            { return f.name }
func (f *fakeProvider) Category() core.Category { return core.CategorySystem }
func (f *fakeProvider) Detect(context.Context) core.Detection {
	return core.Detection{Available: true, Version: "1.0.0"}
}
func (f *fakeProvider) CheckUpdates(context.Context, core.CheckOptions) ([]core.Update, error) {
	return f.updates, nil
}
func (f *fakeProvider) UpgradeCommand(upd core.Update) []string {
	return []string{"fake", "upgrade", upd.Name}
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

func TestTUIResizesToTerminalWindow(t *testing.T) {
	p := &fakeProvider{id: "brew-formula", name: "Homebrew Formulae"}
	m := NewModel(Options{Providers: []core.Provider{p}})
	next, _ := m.Update(detectedMsg{
		statuses: []core.ProviderStatus{{Provider: p, Detection: p.Detect(context.Background())}},
	})
	m = next.(Model)

	// Resize to large terminal (160x48).
	next, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	m = next.(Model)
	viewLarge := m.View()
	if gotW := lipgloss.Width(viewLarge); gotW < 150 {
		t.Fatalf("expected rendered width to grow with 160-col terminal, got %d", gotW)
	}
	if gotH := lipgloss.Height(viewLarge); gotH < 46 {
		t.Fatalf("expected rendered height to grow with 48-row terminal, got %d", gotH)
	}

	// Resize back to compact terminal (80x24).
	next, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(Model)
	viewSmall := m.View()
	if gotW := lipgloss.Width(viewSmall); gotW != 80 {
		t.Fatalf("expected rendered width 80 on compact terminal, got %d", gotW)
	}
	if gotH := lipgloss.Height(viewSmall); gotH != 24 {
		t.Fatalf("expected rendered height 24 on compact terminal, got %d", gotH)
	}
}

func TestFirstRunInstallPromptFlow(t *testing.T) {
	p := &fakeProvider{id: "brew-formula", name: "Homebrew Formulae"}
	installed := false

	st := &selfinstall.Status{
		SuggestedName: "mac-upgrader",
		Method:        selfinstall.MethodSymlink,
		TargetPath:    "/Users/demo/.local/bin/mac-upgrader",
		ExecPath:      "/Users/demo/mac-upgrader/bin/mac-upgrader",
	}

	m := NewModel(Options{
		Providers:     []core.Provider{p},
		InstallStatus: st,
		OnInstall: func(s selfinstall.Status) (string, error) {
			installed = true
			return "Installed `mac-upgrader` → " + s.TargetPath, nil
		},
	})

	if m.screen != ScreenInstallPrompt {
		t.Fatalf("expected ScreenInstallPrompt initially, got %v", m.screen)
	}
	if !strings.Contains(m.View(), "mac-upgrader") {
		t.Fatalf("expected install prompt to mention mac-upgrader")
	}

	// Background detection completes while user is still on prompt.
	next, _ := m.Update(detectedMsg{
		statuses: []core.ProviderStatus{{Provider: p, Detection: p.Detect(context.Background())}},
	})
	m = next.(Model)
	if m.screen != ScreenInstallPrompt {
		t.Fatalf("expected to remain on ScreenInstallPrompt until user responds")
	}

	// User presses 'y' to install globally.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = next.(Model)
	if !installed {
		t.Fatalf("expected OnInstall callback to be invoked")
	}
	if m.screen != ScreenSelectProviders {
		t.Fatalf("expected transition straight to ScreenSelectProviders since detection finished, got %v", m.screen)
	}
	if !strings.Contains(m.statusBanner, "mac-upgrader") {
		t.Fatalf("expected confirmation banner mentioning mac-upgrader, got %q", m.statusBanner)
	}
}

func TestUTF8TruncateAndFilterBackspace(t *testing.T) {
	// Multi-byte UTF-8 characters must never be split into invalid UTF-8.
	got := truncate("Café → résumé 🚀", 8)
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("expected ellipsis suffix, got %q", got)
	}
	if w := lipgloss.Width(got); w > 8 {
		t.Fatalf("expected visual width <= 8, got %d (%q)", w, got)
	}

	if trimmed := trimLastRune("café"); trimmed != "caf" {
		t.Fatalf("trimLastRune(\"café\") = %q, want \"caf\"", trimmed)
	}
}

func TestCancelActiveContextOnCtrlC(t *testing.T) {
	p := &fakeProvider{id: "brew-formula", name: "Homebrew Formulae"}
	m := NewModel(Options{Providers: []core.Provider{p}})

	canceled := false
	m.activeCancel = func() { canceled = true }
	m.screen = ScreenUpgrading

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if !canceled {
		t.Fatalf("expected activeCancel to be called on Ctrl+C")
	}
	if cmd == nil {
		t.Fatalf("expected tea.Quit command on Ctrl+C")
	}
}

func TestTriStateMajorMinorSelection(t *testing.T) {
	p := &fakeProvider{
		id:   "npm",
		name: "npm (global)",
		updates: []core.Update{
			{
				ProviderID:     "npm",
				ProviderName:   "npm (global)",
				Name:           "typescript",
				CurrentVersion: "5.7.2",
				LatestVersion:  "6.0.0",
				SafeVersion:    "5.9.3",
				Bump:           core.BumpMajor,
				Command:        []string{"npm", "install", "-g", "typescript@latest"},
				SafeCommand:    []string{"npm", "install", "-g", "typescript@5.9.3"},
			},
			{
				ProviderID:     "npm",
				ProviderName:   "npm (global)",
				Name:           "eslint",
				CurrentVersion: "9.0.0",
				LatestVersion:  "10.0.0",
				Bump:           core.BumpMajor,
				Command:        []string{"npm", "install", "-g", "eslint@latest"},
			},
		},
	}

	m := NewModel(Options{Providers: []core.Provider{p}})
	m.checkStates = []checkState{{provider: p, done: true, result: core.CheckResult{ProviderID: p.ID(), ProviderName: p.Name(), Updates: p.updates}}}
	m.finishChecking()

	// Press 'm': typescript (has safe minor 5.9.3) becomes selectMinor [◐]; eslint (no safe alt) becomes selectNone [ ].
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	m = next.(Model)

	sel := m.selectedUpdates()
	if len(sel) != 1 || sel[0].Name != "typescript" || sel[0].LatestVersion != "5.9.3" {
		t.Fatalf("expected typescript@5.9.3 in minor-only mode, got %+v", sel)
	}
	if !strings.Contains(m.View(), "[◐]") {
		t.Fatalf("expected partial checkbox [◐] in view")
	}

	// Cycle typescript with Space: selectMinor -> selectNone -> selectFull (6.0.0).
	m.updateCursor = 1 // sorted alphabetically: eslint (0), typescript (1)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(Model)
	if m.updates[1].mode != selectNone {
		t.Fatalf("expected selectNone after first Space from selectMinor, got %v", m.updates[1].mode)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(Model)
	if m.updates[1].mode != selectFull {
		t.Fatalf("expected selectFull after second Space, got %v", m.updates[1].mode)
	}
}
