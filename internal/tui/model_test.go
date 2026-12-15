package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/provider"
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

func TestNeedsSudoUnselectedByDefaultAndMinorInspectorNotes(t *testing.T) {
	sudoProv := &fakeProvider{id: "macos", name: "macOS Software Update"}
	normalProv := &fakeProvider{id: "brew-formula", name: "Homebrew Formulae"}

	m := NewModel(Options{Providers: []core.Provider{normalProv, sudoProv}})
	m.populateDetected([]core.ProviderStatus{
		{Provider: normalProv, Detection: core.Detection{Available: true, Version: "7.0"}},
		{Provider: sudoProv, Detection: core.Detection{Available: true, Version: "15.0", NeedsSudo: true}},
	})
	if len(m.availableProviders) != 2 || !m.availableProviders[0].selected || m.availableProviders[1].selected {
		t.Fatalf("expected normal provider selected and NeedsSudo provider unselected by default, got %+v", m.availableProviders)
	}

	// Verify sudoUpgradeDoneMsg records result and transitions to summary when queue finishes.
	m.screen = ScreenUpgrading
	m.upgradeQueue = []core.Update{{ProviderID: "macos", Name: "CLT", CurrentVersion: "installed", LatestVersion: "16.2", NeedsSudo: true}}
	m.upgradeIndex = 0
	next, _ := m.Update(sudoUpgradeDoneMsg{index: 0, cmdStr: "sudo softwareupdate -i CLT"})
	m = next.(Model)
	if m.screen != ScreenSummary || len(m.results) != 1 || !m.results[0].Success || m.results[0].Output != "(ran interactively via sudo)" {
		t.Fatalf("expected sudoUpgradeDoneMsg to record success and interactive output, got screen=%v results=%+v", m.screen, m.results)
	}

	// Verify selectMinor effectiveUpdate does not leak major breaking notes into inspector.
	item := updateItem{
		update: core.Update{
			ProviderID:     "npm",
			Name:           "typescript",
			CurrentVersion: "5.7.0",
			LatestVersion:  "6.0.0",
			SafeVersion:    "5.9.3",
			Bump:           core.BumpMajor,
			Command:        []string{"npm", "install", "-g", "typescript@latest"},
			SafeCommand:    []string{"npm", "install", "-g", "typescript@5.9.3"},
			Notes:          &core.ReleaseNotes{Source: "GitHub Release v6.0.0", HasBreaking: true, Breaking: []string{"Removed old API"}},
		},
		safeNotes: &core.ReleaseNotes{Source: "GitHub Release v5.9.3", Summary: []string{"Bug fixes"}},
		mode:      selectMinor,
	}
	eff := item.effectiveUpdate()
	if eff.Notes == nil || eff.Notes.HasBreaking || eff.Notes.Source != "GitHub Release v5.9.3" {
		t.Fatalf("expected selectMinor effectiveUpdate to use safeNotes, got %+v", eff.Notes)
	}
}

type stubCleanupRunner struct {
	failCmd string
	calls   []string
}

func (s *stubCleanupRunner) LookPath(string) (string, error) { return "", errors.New("unused") }
func (s *stubCleanupRunner) Run(_ context.Context, name string, args ...string) (detect.CmdResult, error) {
	s.calls = append(s.calls, name+" "+strings.Join(args, " "))
	if name == s.failCmd {
		return detect.CmdResult{}, errors.New("cleanup boom")
	}
	return detect.CmdResult{}, nil
}
func (s *stubCleanupRunner) RunStream(context.Context, func(string), string, ...string) error {
	return nil
}
func (s *stubCleanupRunner) EvalSymlinks(p string) (string, error) { return p, nil }
func (s *stubCleanupRunner) Env(string) string                     { return "" }
func (s *stubCleanupRunner) ReadFile(string) ([]byte, error)       { return nil, errors.New("unused") }

func TestCacheCleanupPartialFailureAndTimeoutAndWarningDedup(t *testing.T) {
	p := &fakeProvider{id: "brew-formula", name: "Homebrew Formulae"}
	m := NewModel(Options{Providers: []core.Provider{p}, Runner: &stubCleanupRunner{failCmd: "uv"}})

	actions := []provider.CleanupAction{
		{ID: "brew", Label: "brew cleanup", Command: []string{"brew", "cleanup"}},
		{ID: "uv", Label: "uv cache prune", Command: []string{"uv", "cache", "prune"}},
	}

	// Partial failure reports hasErr=true with both cleared and failed labels.
	msg := m.runCacheCleanupCmd(context.Background(), 1, actions, true, false)().(cleanupDoneMsg)
	if !msg.hasErr || !strings.Contains(msg.message, "brew cleanup") || !strings.Contains(msg.message, "uv cache prune") {
		t.Fatalf("expected partial failure message, got %+v", msg)
	}

	// Pre-canceled context must report hasErr=true, never silent success.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	tmsg := m.runCacheCleanupCmd(canceledCtx, 2, actions, true, false)().(cleanupDoneMsg)
	if !tmsg.hasErr {
		t.Fatalf("expected canceled cleanup to set hasErr=true, got %+v", tmsg)
	}

	// Multiline warning deduplication and single-line truncation.
	m.checkStates = []checkState{
		{provider: p, done: true, result: core.CheckResult{ProviderID: "brew-formula", Warning: "line1\nline2"}},
		{provider: p, done: true, result: core.CheckResult{ProviderID: "brew-cask", Warning: "line1\nline2"}},
	}
	m.finishChecking()
	if len(m.checkWarnings) != 1 {
		t.Fatalf("expected 1 deduplicated warning, got %v", m.checkWarnings)
	}
	if strings.Contains(truncate("line1\nline2", 40), "\n") {
		t.Fatalf("expected truncate to normalize newlines")
	}
}

func TestSummaryCleanupRetryAndPruneVsFullWipeKeys(t *testing.T) {
	p := &fakeProvider{id: "brew-formula", name: "Homebrew Formulae"}
	runner := &stubCleanupRunner{}
	m := NewModel(Options{Providers: []core.Provider{p}, Runner: runner})
	m.screen = ScreenSummary
	m.results = []core.UpgradeResult{
		{Update: core.Update{ProviderID: "brew-formula", Name: "jq"}, Success: true},
		{Update: core.Update{ProviderID: "npm", Name: "typescript"}, Success: true},
	}

	// Verify both [c] prune and [C] full wipe + re-downloads warning are visible at 100 and 80 cols.
	for _, w := range []int{100, 80} {
		m.width = w
		view := m.View()
		if !strings.Contains(view, "[c] prune old") || !strings.Contains(view, "[C] full wipe") || !strings.Contains(view, "re-downloads") {
			t.Fatalf("width=%d: expected [c], [C], and re-downloads warning in view, got:\n%s", w, view)
		}
	}

	// Press 'c' -> runs ONLY prune command (brew cleanup), NOT npm cache clean.
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	m = next.(Model)
	if cmd == nil {
		t.Fatalf("expected cmd for 'c'")
	}
	doneMsg := cmd().(cleanupDoneMsg)
	if len(runner.calls) != 1 || runner.calls[0] != "brew cleanup" {
		t.Fatalf("expected 'c' to run only brew cleanup, got %v", runner.calls)
	}
	next, _ = m.Update(doneMsg)
	m = next.(Model)
	if !m.cleanupPruneDone || m.cleanupWipeDone {
		t.Fatalf("expected cleanupPruneDone=true and cleanupWipeDone=false after 'c'")
	}
	// After 'c' succeeds, remaining [C] full wipe tip + re-downloads warning must remain visible.
	if postPruneView := m.View(); !strings.Contains(postPruneView, "[C] full wipe") || !strings.Contains(postPruneView, "re-downloads") {
		t.Fatalf("expected remaining [C] full wipe warning to stay visible after 'c' succeeds, got:\n%s", postPruneView)
	}

	// Pressing 'C' after 'c' succeeded must still work and run ONLY remaining wipe command (npm).
	runner.calls = nil
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'C'}})
	m = next.(Model)
	if cmd == nil {
		t.Fatalf("expected 'C' to remain available after 'c' succeeded")
	}
	wipeMsg := cmd().(cleanupDoneMsg)
	if len(runner.calls) != 1 || runner.calls[0] != "npm cache clean --force" {
		t.Fatalf("expected 'C' after prune to run only npm cache clean, got %v", runner.calls)
	}

	// Simulate failure on wipe -> cleanupWipeDone stays false so user can retry 'C'.
	wipeMsg.hasErr = true
	wipeMsg.wipeDone = false
	wipeMsg.wipeErr = true
	wipeMsg.message = "Cache cleanup errors: npm cache clean --force (exit status 1)"
	next, _ = m.Update(wipeMsg)
	m = next.(Model)
	if m.cleanupWipeDone || !m.cleanupWipeErr || !m.cleanupErr {
		t.Fatalf("expected cleanupWipeDone=false and cleanupWipeErr=true on failure")
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'C'}})
	m = next.(Model)
	if !m.cleanupRunning || cmd == nil {
		t.Fatalf("expected 'C' retry after failure to start cleanupRunning")
	}

	// Direct 'C' with partial failure (brew succeeds, npm fails): brew marked done, only npm retried.
	partialRunner := &stubCleanupRunner{failCmd: "npm"}
	mPartial := NewModel(Options{Providers: []core.Provider{p}, Runner: partialRunner})
	mPartial.screen = ScreenSummary
	mPartial.results = m.results
	next, cmd = mPartial.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'C'}})
	mPartial = next.(Model)
	partialMsg := cmd().(cleanupDoneMsg)
	next, _ = mPartial.Update(partialMsg)
	mPartial = next.(Model)
	if !mPartial.cleanupPruneDone || mPartial.cleanupWipeDone || !mPartial.cleanupWipeErr || mPartial.cleanupPruneErr {
		t.Fatalf("expected pruneDone=true wipeDone=false wipeErr=true pruneErr=false, got %+v", mPartial)
	}
	partialRunner.calls = nil
	next, cmd = mPartial.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'C'}})
	mPartial = next.(Model)
	_ = cmd()
	if len(partialRunner.calls) != 1 || partialRunner.calls[0] != "npm cache clean --force" {
		t.Fatalf("expected retry 'C' to run only failed npm wipe, got %v", partialRunner.calls)
	}

	// If 'C' fails both tiers and then 'c' succeeds, [C] full wipe + re-downloads warning must reappear.
	mRecover := NewModel(Options{Providers: []core.Provider{p}, Runner: runner})
	mRecover.screen = ScreenSummary
	mRecover.results = m.results
	mRecover.cleanupPruneErr = true
	mRecover.cleanupWipeErr = true
	mRecover.cleanupErr = true
	mRecover.cleanupMessage = "Cache cleanup errors: both failed"
	mRecover.cleanupSeq = 1
	next, _ = mRecover.Update(cleanupDoneMsg{seq: 1, pruneDone: true, message: "✓ Cleared caches: brew cleanup"})
	mRecover = next.(Model)
	if v := mRecover.View(); !strings.Contains(v, "[C] full wipe") || !strings.Contains(v, "re-downloads") {
		t.Fatalf("expected [C] full wipe + re-downloads tip after 'c' recovers from failed 'C', got:\n%s", v)
	}

	// Empty-tier no-op guards: 'C' no-op for prune-only, 'c' no-op for wipe-only.
	mOnlyPrune := NewModel(Options{Providers: []core.Provider{p}, Runner: runner})
	mOnlyPrune.screen = ScreenSummary
	mOnlyPrune.results = []core.UpgradeResult{{Update: core.Update{ProviderID: "brew-formula", Name: "jq"}, Success: true}}
	_, cmd = mOnlyPrune.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'C'}})
	if cmd != nil {
		t.Fatalf("expected 'C' to be a no-op when no wipe actions exist")
	}

	mOnlyWipe := NewModel(Options{Providers: []core.Provider{p}, Runner: runner})
	mOnlyWipe.screen = ScreenSummary
	mOnlyWipe.results = []core.UpgradeResult{{Update: core.Update{ProviderID: "npm", Name: "typescript"}, Success: true}}
	_, cmd = mOnlyWipe.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if cmd != nil {
		t.Fatalf("expected 'c' to be a no-op when no prune actions exist")
	}
}
