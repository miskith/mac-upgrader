package tui

import (
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/history"
	"github.com/miskith/mac-upgrader/internal/notes"
	"github.com/miskith/mac-upgrader/internal/provider"
	"github.com/miskith/mac-upgrader/internal/selfinstall"
	"github.com/miskith/mac-upgrader/internal/semver"
)

// Screen enumerates the interactive workflow stages.
type Screen int

const (
	ScreenInstallPrompt Screen = iota
	ScreenDetecting
	ScreenSelectProviders
	ScreenChecking
	ScreenSelectUpdates
	ScreenUpgrading
	ScreenSummary
)

// Options configures the TUI session.
type Options struct {
	Providers     []core.Provider
	Runner        detect.Runner
	NotesFetcher  *notes.Fetcher
	HistoryStore  *history.Store
	InstallStatus *selfinstall.Status
	OnInstall     func(selfinstall.Status) (string, error)
	OnDismiss     func() error
	CheckOpts     core.CheckOptions
	Pinned        []string
	DryRun        bool
	FetchNotes    bool
	Concurrency   int
	Version       string
}

type providerItem struct {
	status   core.ProviderStatus
	selected bool
}

type checkState struct {
	provider core.Provider
	done     bool
	result   core.CheckResult
}

type selectMode int

const (
	selectNone  selectMode = iota // [ ] skip
	selectMinor                   // [◐] minor/patch safe target only
	selectFull                    // [✓] full / latest (including major)
)

type updateItem struct {
	update    core.Update
	safeNotes *core.ReleaseNotes
	mode      selectMode
}

// Messages flowing through Bubble Tea's Update loop.
type detectedMsg struct {
	statuses []core.ProviderStatus
}

type checkEventMsg struct {
	result core.CheckResult
	closed bool
}

type notesLoadedMsg struct {
	cacheKey string
	itemKey  string
	version  string
	notes    *core.ReleaseNotes
}

type upgradeEvent struct {
	kind   string // "log", "done"
	index  int
	line   string
	result core.UpgradeResult
}

type upgradeEventMsg struct {
	ev     upgradeEvent
	closed bool
}

type sudoUpgradeDoneMsg struct {
	index    int
	cmdStr   string
	err      error
	duration time.Duration
}

type cleanupDoneMsg struct {
	seq       int
	pruneDone bool
	wipeDone  bool
	pruneErr  bool
	wipeErr   bool
	message   string
	hasErr    bool
}

// Model is the root Bubble Tea model for mac-upgrader.
type Model struct {
	opts   Options
	theme  theme
	screen Screen
	width  int
	height int

	spinner      spinner.Model
	activeCancel context.CancelFunc

	// First-run global install prompt
	installCursor int // 0 = Install, 1 = Not now, 2 = Don't ask again
	detectedReady bool

	// Detection & provider selection
	availableProviders   []providerItem
	unavailableProviders []core.ProviderStatus
	providerCursor       int
	providerFilterMode   bool
	providerFilter       string

	// Checking phase
	checkStates []checkState
	checkChan   <-chan core.CheckResult
	checkedCnt  int

	// Update selection & breaking-change inspector
	updates          []updateItem
	checkErrors      []core.CheckResult
	checkWarnings    []string
	updateCursor     int
	updateFilterMode bool
	updateFilter     string
	showInspector    bool
	loadingNotes     map[string]bool

	// Upgrading phase
	upgradeQueue  []core.Update
	upgradeIndex  int
	upgradeLogs   []string
	upgradeChan   <-chan upgradeEvent
	results       []core.UpgradeResult
	upgradeStart  time.Time
	totalDuration time.Duration

	// Summary phase
	summaryCursor    int
	showSummaryErr   bool
	cleanupSeq       int
	cleanupRunning   bool
	cleanupPruneDone bool
	cleanupWipeDone  bool
	cleanupPruneErr  bool
	cleanupWipeErr   bool
	cleanupMessage   string
	cleanupErr       bool
	statusBanner     string
	statusIsError    bool
}

// NewModel builds the initial TUI model.
func NewModel(opts Options) Model {
	if opts.Concurrency <= 0 {
		opts.Concurrency = 6
	}
	if opts.OnInstall == nil {
		opts.OnInstall = selfinstall.Install
	}
	if opts.OnDismiss == nil {
		opts.OnDismiss = selfinstall.Dismiss
	}

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#4F46E5", Dark: "#818CF8"})

	initialScreen := ScreenDetecting
	if opts.InstallStatus != nil && opts.InstallStatus.ShouldPrompt() {
		initialScreen = ScreenInstallPrompt
	}

	return Model{
		opts:         opts,
		theme:        defaultTheme(),
		screen:       initialScreen,
		width:        100,
		height:       32,
		spinner:      sp,
		loadingNotes: make(map[string]bool),
	}
}

func (m *Model) cancelActive() {
	if m.activeCancel != nil {
		m.activeCancel()
		m.activeCancel = nil
	}
}

func (m Model) Init() tea.Cmd {
	// Always start provider detection immediately in the background so that
	// even if the first-run install prompt is displayed, providers are ready
	// the instant the user finishes answering.
	return tea.Batch(m.spinner.Tick, m.detectProvidersCmd())
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case detectedMsg:
		m.populateDetected(msg.statuses)
		m.detectedReady = true
		if m.screen == ScreenDetecting {
			m.screen = ScreenSelectProviders
		}
		return m, nil

	case checkEventMsg:
		if msg.closed {
			m.activeCancel = nil
			m.finishChecking()
			return m, m.prefetchMajorNotesCmd()
		}
		for i := range m.checkStates {
			if m.checkStates[i].provider.ID() == msg.result.ProviderID {
				m.checkStates[i].done = true
				m.checkStates[i].result = msg.result
				m.checkedCnt++
				break
			}
		}
		return m, waitForCheckEvent(m.checkChan)

	case notesLoadedMsg:
		delete(m.loadingNotes, msg.cacheKey)
		for i := range m.updates {
			if m.updates[i].update.Key() != msg.itemKey {
				continue
			}
			if msg.version == m.updates[i].update.SafeVersion && m.updates[i].update.HasSafeAlternative() {
				m.updates[i].safeNotes = msg.notes
			} else {
				m.updates[i].update.Notes = msg.notes
			}
			break
		}
		return m, nil

	case upgradeEventMsg:
		if msg.closed {
			return m, nil
		}
		switch msg.ev.kind {
		case "log":
			m.upgradeLogs = append(m.upgradeLogs, ansi.Strip(msg.ev.line))
			if len(m.upgradeLogs) > 40 {
				m.upgradeLogs = m.upgradeLogs[len(m.upgradeLogs)-40:]
			}
			return m, waitForUpgradeEvent(m.upgradeChan)
		case "done":
			m.activeCancel = nil
			m.results = append(m.results, msg.ev.result)
			m.upgradeIndex++
			return m.advanceUpgradeQueue()
		}
		return m, nil

	case sudoUpgradeDoneMsg:
		upd := m.upgradeQueue[msg.index]
		res := core.UpgradeResult{
			Update:   upd,
			Success:  msg.err == nil,
			Command:  msg.cmdStr,
			Duration: msg.duration,
		}
		if msg.err != nil {
			res.Error = msg.err.Error()
		} else {
			res.Output = "(ran interactively via sudo)"
		}
		if m.opts.HistoryStore != nil {
			_ = m.opts.HistoryStore.Record(res)
		}
		m.results = append(m.results, res)
		m.upgradeIndex++
		return m.advanceUpgradeQueue()

	case cleanupDoneMsg:
		if msg.seq != m.cleanupSeq {
			return m, nil
		}
		m.cancelActive()
		m.cleanupRunning = false
		if msg.pruneDone {
			m.cleanupPruneDone = true
			m.cleanupPruneErr = false
		} else if msg.pruneErr {
			m.cleanupPruneErr = true
		}
		if msg.wipeDone {
			m.cleanupWipeDone = true
			m.cleanupWipeErr = false
		} else if msg.wipeErr {
			m.cleanupWipeErr = true
		}
		m.cleanupMessage = msg.message
		m.cleanupErr = msg.hasErr
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	return m, nil
}

func (m *Model) populateDetected(statuses []core.ProviderStatus) {
	m.availableProviders = nil
	m.unavailableProviders = nil
	m.providerCursor = 0
	for _, st := range statuses {
		if st.Detection.Available {
			// Leave privileged managers (macOS softwareupdate, system Ruby gem)
			// unselected by default; selecting them will prompt via sudo during upgrade.
			m.availableProviders = append(m.availableProviders, providerItem{
				status:   st,
				selected: !st.Detection.NeedsSudo,
			})
		} else {
			m.unavailableProviders = append(m.unavailableProviders, st)
		}
	}
}

func (m *Model) finishChecking() {
	m.updates = nil
	m.checkErrors = nil
	m.checkWarnings = nil
	m.updateCursor = 0
	m.updateFilter = ""
	m.updateFilterMode = false
	m.showInspector = false

	seenWarn := make(map[string]bool)
	for _, cs := range m.checkStates {
		if cs.result.Warning != "" && !seenWarn[cs.result.Warning] {
			seenWarn[cs.result.Warning] = true
			m.checkWarnings = append(m.checkWarnings, cs.result.Warning)
		}
		if cs.result.Error != "" {
			m.checkErrors = append(m.checkErrors, cs.result)
			continue
		}
		filtered := provider.FilterPinnedUpdates(cs.result.Updates, m.opts.Pinned)
		sort.Slice(filtered, func(i, j int) bool {
			if filtered[i].Bump != filtered[j].Bump {
				return bumpPriority(filtered[i].Bump) > bumpPriority(filtered[j].Bump)
			}
			return strings.ToLower(filtered[i].Name) < strings.ToLower(filtered[j].Name)
		})
		for _, u := range filtered {
			m.updates = append(m.updates, updateItem{
				update: u,
				mode:   selectFull,
			})
		}
	}
	m.screen = ScreenSelectUpdates
}

func bumpPriority(b core.BumpType) int {
	switch b {
	case core.BumpMajor:
		return 3
	case core.BumpMinor:
		return 2
	case core.BumpPatch:
		return 1
	default:
		return 0
	}
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "ctrl+c" {
		m.cancelActive()
		return m, tea.Quit
	}

	switch m.screen {
	case ScreenInstallPrompt:
		return m.handleInstallPromptKey(msg)

	case ScreenDetecting, ScreenChecking:
		if key == "q" {
			m.cancelActive()
			return m, tea.Quit
		}

	case ScreenSelectProviders:
		return m.handleProviderSelectKey(msg)

	case ScreenSelectUpdates:
		return m.handleUpdateSelectKey(msg)

	case ScreenUpgrading:
		// Wait for upgrades to finish cleanly; Ctrl+C cancels active subprocess and exits.
		return m, nil

	case ScreenSummary:
		return m.handleSummaryKey(msg)
	}

	return m, nil
}

func (m Model) handleInstallPromptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		m.cancelActive()
		return m, tea.Quit
	case "up", "k":
		if m.installCursor > 0 {
			m.installCursor--
		}
	case "down", "j":
		if m.installCursor < 2 {
			m.installCursor++
		}
	case "y":
		return m.applyInstallChoice(0)
	case "n", "esc":
		return m.applyInstallChoice(1)
	case "d":
		return m.applyInstallChoice(2)
	case "enter", " ":
		return m.applyInstallChoice(m.installCursor)
	}
	return m, nil
}

func (m Model) applyInstallChoice(choice int) (tea.Model, tea.Cmd) {
	switch choice {
	case 0: // Install globally
		if m.opts.InstallStatus != nil {
			msg, err := m.opts.OnInstall(*m.opts.InstallStatus)
			if err != nil {
				m.statusBanner = "Global install failed: " + err.Error()
				m.statusIsError = true
			} else {
				m.statusBanner = "✓ " + msg
				m.statusIsError = false
			}
		}
	case 1: // Skip for now
		m.statusBanner = ""
		m.statusIsError = false
	case 2: // Don't ask again
		if err := m.opts.OnDismiss(); err != nil {
			m.statusBanner = "Could not save preference: " + err.Error()
			m.statusIsError = true
		} else {
			m.statusBanner = "Won't ask again (you can still run --install-global anytime)."
			m.statusIsError = false
		}
	}

	if m.detectedReady {
		m.screen = ScreenSelectProviders
	} else {
		m.screen = ScreenDetecting
	}
	return m, nil
}

func (m Model) handleProviderSelectKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if m.providerFilterMode {
		switch key {
		case "esc", "enter":
			m.providerFilterMode = false
		case "backspace":
			if m.providerFilter != "" {
				m.providerFilter = trimLastRune(m.providerFilter)
				m.providerCursor = 0
			}
		default:
			if len(msg.Runes) > 0 {
				m.providerFilter += string(msg.Runes)
				m.providerCursor = 0
			}
		}
		return m, nil
	}

	visible := m.visibleProviderIndices()
	m.statusBanner = ""
	m.statusIsError = false

	switch key {
	case "q":
		m.cancelActive()
		return m, tea.Quit
	case "/":
		m.providerFilterMode = true
	case "esc":
		m.providerFilter = ""
		m.providerCursor = 0
	case "up", "k":
		if m.providerCursor > 0 {
			m.providerCursor--
		}
	case "down", "j":
		if m.providerCursor < len(visible)-1 {
			m.providerCursor++
		}
	case " ":
		if m.providerCursor >= 0 && m.providerCursor < len(visible) {
			idx := visible[m.providerCursor]
			m.availableProviders[idx].selected = !m.availableProviders[idx].selected
		}
	case "a":
		allSelected := true
		for _, idx := range visible {
			if !m.availableProviders[idx].selected {
				allSelected = false
				break
			}
		}
		for _, idx := range visible {
			m.availableProviders[idx].selected = !allSelected
		}
	case "enter":
		selected := m.selectedProviders()
		if len(selected) == 0 {
			m.statusBanner = "Select at least one package manager to check."
			m.statusIsError = true
			return m, nil
		}
		return m.startChecking(selected)
	}
	return m, nil
}

func (m Model) handleUpdateSelectKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if m.updateFilterMode {
		switch key {
		case "esc", "enter":
			m.updateFilterMode = false
		case "backspace":
			if m.updateFilter != "" {
				m.updateFilter = trimLastRune(m.updateFilter)
				m.updateCursor = 0
			}
		default:
			if len(msg.Runes) > 0 {
				m.updateFilter += string(msg.Runes)
				m.updateCursor = 0
			}
		}
		return m, nil
	}

	visible := m.visibleUpdateIndices()
	m.statusBanner = ""
	m.statusIsError = false

	switch key {
	case "q":
		m.cancelActive()
		return m, tea.Quit
	case "b":
		m.screen = ScreenSelectProviders
		return m, nil
	case "/":
		m.updateFilterMode = true
	case "esc":
		if m.updateFilter != "" {
			m.updateFilter = ""
			m.updateCursor = 0
		} else if m.showInspector {
			m.showInspector = false
		}
	case "up", "k":
		if m.updateCursor > 0 {
			m.updateCursor--
			if m.showInspector {
				return m, m.fetchFocusedNotesCmd()
			}
		}
	case "down", "j":
		if m.updateCursor < len(visible)-1 {
			m.updateCursor++
			if m.showInspector {
				return m, m.fetchFocusedNotesCmd()
			}
		}
	case " ":
		if m.updateCursor >= 0 && m.updateCursor < len(visible) {
			idx := visible[m.updateCursor]
			m.updates[idx].cycleMode()
			if m.showInspector {
				return m, m.fetchFocusedNotesCmd()
			}
		}
	case "a":
		allFull := true
		for _, idx := range visible {
			if m.updates[idx].mode != selectFull {
				allFull = false
				break
			}
		}
		nextMode := selectFull
		if allFull {
			nextMode = selectNone
		}
		for _, idx := range visible {
			m.updates[idx].mode = nextMode
		}
		if m.showInspector {
			return m, m.fetchFocusedNotesCmd()
		}
	case "m":
		for _, idx := range visible {
			u := m.updates[idx].update
			switch {
			case u.Bump != core.BumpMajor:
				m.updates[idx].mode = selectFull
			case u.HasSafeAlternative():
				m.updates[idx].mode = selectMinor
			default:
				m.updates[idx].mode = selectNone
			}
		}
		m.statusBanner = "Selected minors/patches only ([◐] minor target where available; skipped MAJOR bumps)."
		if m.showInspector {
			return m, m.fetchFocusedNotesCmd()
		}
	case "i", "tab":
		if len(visible) > 0 {
			m.showInspector = !m.showInspector
			if m.showInspector {
				return m, m.fetchFocusedNotesCmd()
			}
		}
	case "enter":
		selected := m.selectedUpdates()
		if len(selected) == 0 {
			if len(m.updates) == 0 {
				return m, tea.Quit
			}
			m.statusBanner = "Select at least one package to upgrade (Space to toggle)."
			m.statusIsError = true
			return m, nil
		}
		return m.startUpgrading(selected)
	}
	return m, nil
}

func (m Model) handleSummaryKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "enter":
		m.cancelActive()
		return m, tea.Quit
	case "r":
		m.cancelActive()
		m.cleanupSeq++
		m.screen = ScreenDetecting
		m.detectedReady = false
		m.results = nil
		m.cleanupRunning = false
		m.cleanupPruneDone = false
		m.cleanupWipeDone = false
		m.cleanupPruneErr = false
		m.cleanupWipeErr = false
		m.cleanupMessage = ""
		m.cleanupErr = false
		m.statusBanner = ""
		m.statusIsError = false
		m.showSummaryErr = false
		return m, m.detectProvidersCmd()
	case "up", "k":
		if m.summaryCursor > 0 {
			m.summaryCursor--
		}
	case "down", "j":
		if m.summaryCursor < len(m.results)-1 {
			m.summaryCursor++
		}
	case "i":
		m.showSummaryErr = !m.showSummaryErr
	case "c":
		pruneActs, _ := provider.SplitCleanupActions(m.cleanupActions())
		if len(pruneActs) > 0 && !m.cleanupRunning && !m.cleanupPruneDone {
			m.cancelActive()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			m.activeCancel = cancel
			m.cleanupSeq++
			m.cleanupRunning = true
			m.cleanupPruneErr = false
			m.cleanupErr = false
			return m, m.runCacheCleanupCmd(ctx, m.cleanupSeq, pruneActs, true, false)
		}
	case "C":
		pruneActs, wipeActs := provider.SplitCleanupActions(m.cleanupActions())
		if len(wipeActs) > 0 && !m.cleanupRunning && !m.cleanupWipeDone {
			toRun := wipeActs
			ranPrune := false
			if len(pruneActs) > 0 && !m.cleanupPruneDone {
				toRun = append(append([]provider.CleanupAction(nil), pruneActs...), wipeActs...)
				ranPrune = true
			}
			m.cancelActive()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			m.activeCancel = cancel
			m.cleanupSeq++
			m.cleanupRunning = true
			if ranPrune {
				m.cleanupPruneErr = false
			}
			m.cleanupWipeErr = false
			m.cleanupErr = false
			return m, m.runCacheCleanupCmd(ctx, m.cleanupSeq, toRun, ranPrune, true)
		}
	}
	return m, nil
}

func (m Model) visibleProviderIndices() []int {
	q := strings.ToLower(strings.TrimSpace(m.providerFilter))
	out := make([]int, 0, len(m.availableProviders))
	for i, item := range m.availableProviders {
		if q != "" {
			hay := strings.ToLower(item.status.Provider.Name() + " " + item.status.Provider.ID() + " " + string(item.status.Provider.Category()))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, i)
	}
	return out
}

func (m Model) visibleUpdateIndices() []int {
	q := strings.ToLower(strings.TrimSpace(m.updateFilter))
	out := make([]int, 0, len(m.updates))
	for i, item := range m.updates {
		if q != "" {
			hay := strings.ToLower(item.update.Name + " " + item.update.ProviderID + " " + item.update.ProviderName + " " + string(item.update.Bump))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, i)
	}
	return out
}

func (m Model) selectedProviders() []core.Provider {
	var out []core.Provider
	for _, item := range m.availableProviders {
		if item.selected {
			out = append(out, item.status.Provider)
		}
	}
	return out
}

func (it *updateItem) cycleMode() {
	if it.update.HasSafeAlternative() {
		switch it.mode {
		case selectFull:
			it.mode = selectMinor
		case selectMinor:
			it.mode = selectNone
		default:
			it.mode = selectFull
		}
		return
	}
	if it.mode == selectNone {
		it.mode = selectFull
	} else {
		it.mode = selectNone
	}
}

func (it updateItem) effectiveUpdate() core.Update {
	u := it.update
	if it.mode == selectMinor && u.HasSafeAlternative() {
		u.LatestVersion = u.SafeVersion
		u.Command = u.SafeCommand
		u.Bump = semver.ClassifyBump(u.CurrentVersion, u.SafeVersion)
		u.Notes = it.safeNotes
	}
	return u
}

func notesCacheKey(u core.Update) string {
	return u.Key() + "@" + u.LatestVersion
}

func (m Model) selectedUpdates() []core.Update {
	var out []core.Update
	for _, item := range m.updates {
		if item.mode != selectNone {
			out = append(out, item.effectiveUpdate())
		}
	}
	return out
}

func (m Model) cleanupActions() []provider.CleanupAction {
	if m.opts.DryRun {
		return nil
	}
	return provider.CleanupActions(m.results)
}

func (m Model) detectProvidersCmd() tea.Cmd {
	providers := m.opts.Providers
	concurrency := m.opts.Concurrency
	return func() tea.Msg {
		statuses := provider.DetectAll(context.Background(), providers, concurrency)
		return detectedMsg{statuses: statuses}
	}
}

func (m Model) startChecking(selected []core.Provider) (Model, tea.Cmd) {
	m.cancelActive()
	ctx, cancel := context.WithCancel(context.Background())
	m.activeCancel = cancel

	m.screen = ScreenChecking
	m.checkedCnt = 0
	m.checkStates = make([]checkState, len(selected))
	for i, p := range selected {
		m.checkStates[i] = checkState{provider: p}
	}

	ch := make(chan core.CheckResult, len(selected))
	m.checkChan = ch
	opts := m.opts.CheckOpts
	concurrency := m.opts.Concurrency

	go func() {
		defer close(ch)
		provider.CheckAll(ctx, selected, opts, concurrency, func(res core.CheckResult) {
			select {
			case ch <- res:
			case <-ctx.Done():
			}
		})
	}()

	return m, waitForCheckEvent(ch)
}

func waitForCheckEvent(ch <-chan core.CheckResult) tea.Cmd {
	return func() tea.Msg {
		res, ok := <-ch
		if !ok {
			return checkEventMsg{closed: true}
		}
		return checkEventMsg{result: res}
	}
}

func (m *Model) prefetchMajorNotesCmd() tea.Cmd {
	if !m.opts.FetchNotes || m.opts.NotesFetcher == nil {
		return nil
	}
	limit := max(4, m.opts.Concurrency)
	var cmds []tea.Cmd
	for _, item := range m.updates {
		if len(cmds) >= limit {
			break
		}
		if item.update.Bump == core.BumpMajor && item.update.Notes == nil {
			upd := item.update
			ck := notesCacheKey(upd)
			m.loadingNotes[ck] = true
			fetcher := m.opts.NotesFetcher
			cmds = append(cmds, func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				return notesLoadedMsg{cacheKey: ck, itemKey: upd.Key(), version: upd.LatestVersion, notes: fetcher.Fetch(ctx, upd)}
			})
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

func (m *Model) fetchFocusedNotesCmd() tea.Cmd {
	if !m.opts.FetchNotes || m.opts.NotesFetcher == nil {
		return nil
	}
	visible := m.visibleUpdateIndices()
	if m.updateCursor < 0 || m.updateCursor >= len(visible) {
		return nil
	}
	upd := m.updates[visible[m.updateCursor]].effectiveUpdate()
	ck := notesCacheKey(upd)
	if m.loadingNotes[ck] || (upd.Notes != nil && upd.Notes.Error == "") {
		return nil
	}
	m.loadingNotes[ck] = true
	fetcher := m.opts.NotesFetcher
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return notesLoadedMsg{cacheKey: ck, itemKey: upd.Key(), version: upd.LatestVersion, notes: fetcher.Fetch(ctx, upd)}
	}
}

func (m Model) startUpgrading(selected []core.Update) (Model, tea.Cmd) {
	m.cancelActive()
	m.screen = ScreenUpgrading
	m.upgradeQueue = selected
	m.upgradeIndex = 0
	m.upgradeLogs = nil
	m.results = nil
	m.upgradeStart = time.Now()
	return m.advanceUpgradeQueue()
}

func (m Model) advanceUpgradeQueue() (Model, tea.Cmd) {
	if m.upgradeIndex >= len(m.upgradeQueue) {
		m.activeCancel = nil
		m.totalDuration = time.Since(m.upgradeStart)
		m.screen = ScreenSummary
		m.summaryCursor = 0
		return m, nil
	}

	idx := m.upgradeIndex
	upd := m.upgradeQueue[idx]
	m.upgradeLogs = nil

	cmdArgs := upd.Command
	if len(cmdArgs) == 0 {
		for _, p := range m.opts.Providers {
			if p.ID() == upd.ProviderID {
				cmdArgs = p.UpgradeCommand(upd)
				break
			}
		}
	}

	// Privileged upgrades (macOS softwareupdate, system Ruby gem) suspend the TUI
	// via tea.ExecProcess so sudo can prompt the user natively for Touch ID / password.
	if !m.opts.DryRun && upd.NeedsSudo && len(cmdArgs) > 0 {
		sudoArgs := append([]string(nil), cmdArgs...)
		cmdStr := "sudo " + strings.Join(sudoArgs, " ")
		start := time.Now()
		c := exec.Command("sudo", sudoArgs...)
		return m, tea.ExecProcess(c, func(err error) tea.Msg {
			return sudoUpgradeDoneMsg{
				index:    idx,
				cmdStr:   cmdStr,
				err:      err,
				duration: time.Since(start),
			}
		})
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.activeCancel = cancel

	ch := make(chan upgradeEvent, 64)
	m.upgradeChan = ch
	dryRun := m.opts.DryRun
	runner := m.opts.Runner
	histStore := m.opts.HistoryStore

	emit := func(ev upgradeEvent) bool {
		select {
		case ch <- ev:
			return true
		case <-ctx.Done():
			return false
		}
	}

	go func() {
		defer close(ch)
		start := time.Now()
		cmdStr := strings.Join(cmdArgs, " ")
		if upd.NeedsSudo {
			cmdStr = "sudo " + cmdStr
		}

		var outBuf strings.Builder
		var runErr error
		if dryRun {
			line := "[dry-run] would run: " + cmdStr
			outBuf.WriteString(line + "\n")
			emit(upgradeEvent{kind: "log", index: idx, line: line})
			select {
			case <-time.After(80 * time.Millisecond):
			case <-ctx.Done():
				return
			}
		} else if len(cmdArgs) == 0 || runner == nil {
			runErr = fmt.Errorf("no upgrade command available for %s", upd.Name)
		} else {
			emit(upgradeEvent{kind: "log", index: idx, line: "$ " + cmdStr})
			runErr = runner.RunStream(ctx, func(line string) {
				outBuf.WriteString(line + "\n")
				emit(upgradeEvent{kind: "log", index: idx, line: line})
			}, cmdArgs[0], cmdArgs[1:]...)
		}

		if ctx.Err() != nil {
			return
		}

		res := core.UpgradeResult{
			Update:   upd,
			Success:  runErr == nil,
			DryRun:   dryRun,
			Command:  cmdStr,
			Output:   strings.TrimSpace(outBuf.String()),
			Duration: time.Since(start),
		}
		if runErr != nil {
			res.Error = runErr.Error()
		}
		if histStore != nil {
			_ = histStore.Record(res)
		}
		emit(upgradeEvent{kind: "done", index: idx, result: res})
	}()

	return m, waitForUpgradeEvent(ch)
}

func waitForUpgradeEvent(ch <-chan upgradeEvent) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return upgradeEventMsg{closed: true}
		}
		return upgradeEventMsg{ev: ev}
	}
}

func (m Model) runCacheCleanupCmd(ctx context.Context, seq int, actions []provider.CleanupAction, ranPrune, ranWipe bool) tea.Cmd {
	runner := m.opts.Runner
	return func() tea.Msg {
		if runner == nil {
			return cleanupDoneMsg{
				seq:      seq,
				pruneErr: ranPrune,
				wipeErr:  ranWipe,
				message:  "cache cleanup failed: no command runner available",
				hasErr:   true,
			}
		}
		var okLabels []string
		var failedLabels []string
		pruneFailed := false
		wipeFailed := false
		for i, act := range actions {
			if ctx.Err() != nil {
				failedLabels = append(failedLabels, fmt.Sprintf("%s (%v)", act.Label, ctx.Err()))
				for _, rem := range actions[i:] {
					if rem.Mode == provider.CleanupFullWipe {
						wipeFailed = true
					} else {
						pruneFailed = true
					}
				}
				break
			}
			if _, err := runner.Run(ctx, act.Command[0], act.Command[1:]...); err != nil {
				failedLabels = append(failedLabels, fmt.Sprintf("%s (%v)", act.Label, err))
				if act.Mode == provider.CleanupFullWipe {
					wipeFailed = true
				} else {
					pruneFailed = true
				}
			} else {
				okLabels = append(okLabels, act.Label)
			}
		}
		pruneDone := ranPrune && !pruneFailed
		wipeDone := ranWipe && !wipeFailed
		if len(failedLabels) > 0 {
			msg := "Cache cleanup errors: " + strings.Join(failedLabels, "; ")
			if len(okLabels) > 0 {
				msg = "Cleared: " + strings.Join(okLabels, ", ") + " · " + msg
			}
			return cleanupDoneMsg{
				seq:       seq,
				pruneDone: pruneDone,
				wipeDone:  wipeDone,
				pruneErr:  pruneFailed,
				wipeErr:   wipeFailed,
				message:   msg,
				hasErr:    true,
			}
		}
		return cleanupDoneMsg{
			seq:       seq,
			pruneDone: pruneDone,
			wipeDone:  wipeDone,
			message:   "✓ Cleared caches: " + strings.Join(okLabels, ", "),
			hasErr:    false,
		}
	}
}

func trimLastRune(s string) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return ""
	}
	return string(runes[:len(runes)-1])
}
