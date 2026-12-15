package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/provider"
	"github.com/miskith/mac-upgrader/internal/selfinstall"
)

const (
	padX = 2
	padY = 1
)

func (m Model) innerWidth() int {
	return max(44, m.width-padX*2)
}

// View renders a responsive full-viewport frame matching the live terminal size:
// sticky header + divider at the top, dynamically sized body in the middle,
// and divider + keybinding help bar anchored to the bottom edge.
func (m Model) View() string {
	iw := m.innerWidth()
	header := m.renderHeader(iw)
	help := m.renderHelp(iw)

	headerH := lipgloss.Height(header)
	helpH := lipgloss.Height(help)
	bodyH := max(5, m.height-padY*2-headerH-helpH-2) // 1 blank line above body, 1 above footer

	var body string
	switch m.screen {
	case ScreenInstallPrompt:
		body = m.renderInstallPrompt(iw)
	case ScreenDetecting:
		body = m.renderDetecting()
	case ScreenSelectProviders:
		body = m.renderSelectProviders(iw, bodyH)
	case ScreenChecking:
		body = m.renderChecking(iw, bodyH)
	case ScreenSelectUpdates:
		body = m.renderSelectUpdates(iw, bodyH)
	case ScreenUpgrading:
		body = m.renderUpgrading(iw, bodyH)
	case ScreenSummary:
		body = m.renderSummary(iw, bodyH)
	}

	bodyBlock := lipgloss.NewStyle().
		Width(iw).
		Height(bodyH).
		MaxHeight(bodyH).
		Render(body)

	frame := lipgloss.JoinVertical(
		lipgloss.Left,
		header,
		"",
		bodyBlock,
		"",
		help,
	)

	return lipgloss.NewStyle().
		Padding(padY, padX).
		Width(max(m.width, iw+padX*2)).
		Height(max(m.height, headerH+bodyH+helpH+padY*2+2)).
		Render(frame)
}

func (m Model) renderHeader(iw int) string {
	left := m.theme.appTitle.Render("mac-upgrader")
	if m.opts.Version != "" {
		left += " " + m.theme.subtle.Render(m.opts.Version)
	}
	if m.opts.DryRun {
		left += " " + m.theme.dryRunBadge.Render("DRY RUN")
	}

	var step string
	switch m.screen {
	case ScreenInstallPrompt:
		step = "First-Run Setup · Global Command"
	case ScreenDetecting:
		step = "Discovering package managers..."
	case ScreenSelectProviders:
		step = "Step 1/3 · Select package managers to check"
	case ScreenChecking:
		step = fmt.Sprintf("Step 2/3 · Checking for updates (%d/%d)", m.checkedCnt, len(m.checkStates))
	case ScreenSelectUpdates:
		step = "Step 3/3 · Select packages to upgrade"
	case ScreenUpgrading:
		step = fmt.Sprintf("Upgrading (%d/%d)", min(m.upgradeIndex+1, len(m.upgradeQueue)), len(m.upgradeQueue))
	case ScreenSummary:
		step = "Upgrade Summary"
	}

	leftW := lipgloss.Width(left)
	availRight := max(8, iw-leftW-2)
	right := m.theme.stepLabel.Render(truncate(step, availRight))
	gap := iw - leftW - lipgloss.Width(right)
	topLine := left + strings.Repeat(" ", max(2, gap)) + right

	rule := m.theme.divider.Render(strings.Repeat("─", iw))
	return topLine + "\n" + rule
}

func (m Model) renderHelp(iw int) string {
	var text string
	switch m.screen {
	case ScreenInstallPrompt:
		text = "↑/↓ choose · enter confirm · y install · n skip · d don't ask again · q quit"
	case ScreenDetecting:
		text = "Scanning system · q quit"
	case ScreenSelectProviders:
		text = "↑/↓ move · space toggle · a all/none · / filter · enter check updates · q quit"
	case ScreenChecking:
		text = "Running update checks concurrently · q quit"
	case ScreenSelectUpdates:
		if len(m.updates) == 0 {
			text = "b back to managers · enter/q quit"
		} else {
			text = "↑/↓ move · space cycle [✓]/[◐]/[ ] · a all/none · m minors only · i notes · / filter · b back · enter upgrade · q quit"
		}
	case ScreenUpgrading:
		text = "Upgrading selected packages sequentially · ctrl+c abort"
	case ScreenSummary:
		text = "↑/↓ select · i inspect output · r rescan · enter/q quit"
		if !m.cleanupRunning {
			pruneActs, wipeActs := provider.SplitCleanupActions(m.cleanupActions())
			var prefix []string
			if len(pruneActs) > 0 && !m.cleanupPruneDone {
				if m.cleanupPruneErr {
					prefix = append(prefix, "c retry prune")
				} else {
					prefix = append(prefix, "c prune old caches")
				}
			}
			if len(wipeActs) > 0 && !m.cleanupWipeDone {
				if m.cleanupWipeErr {
					prefix = append(prefix, "C retry full wipe")
				} else {
					prefix = append(prefix, "C full cache wipe")
				}
			}
			if len(prefix) > 0 {
				text = strings.Join(prefix, " · ") + " · " + text
			}
		}
	}

	rule := m.theme.divider.Render(strings.Repeat("─", iw))
	return rule + "\n" + m.theme.helpBar.Render(truncate(text, iw))
}

func (m Model) renderInstallPrompt(iw int) string {
	st := m.opts.InstallStatus
	if st == nil {
		return ""
	}

	var card strings.Builder
	card.WriteString(m.theme.sectionHeader.Render(fmt.Sprintf("Make `%s` available globally?", st.SuggestedName)))
	card.WriteString("\n\n")
	card.WriteString("Right now you're running mac-upgrader from:\n")
	card.WriteString("  " + m.theme.subtle.Render(st.ExecPath) + "\n\n")

	if st.Method == selfinstall.MethodSymlink {
		card.WriteString("Installing creates a symlink on your PATH so you can run `" + st.SuggestedName + "` from anywhere:\n")
		card.WriteString("  " + m.theme.providerTag.Render(st.TargetPath) + "  →  " + m.theme.subtle.Render(st.ExecPath) + "\n\n")
	} else {
		card.WriteString("Installing adds a shell alias so you can run `" + st.SuggestedName + "` from anywhere:\n")
		card.WriteString("  " + m.theme.providerTag.Render(st.TargetPath) + "\n\n")
	}

	choices := []struct {
		key   string
		label string
	}{
		{"y", fmt.Sprintf("Install `%s` globally (recommended)", st.SuggestedName)},
		{"n", "Not now (ask again next time)"},
		{"d", "Don't ask again"},
	}

	for i, c := range choices {
		pointer := "  "
		label := fmt.Sprintf("[%s] %s", c.key, c.label)
		if i == m.installCursor {
			pointer = m.theme.cursor.Render("▸ ")
			label = m.theme.selectedRow.Render(label)
		}
		card.WriteString(pointer + label + "\n")
	}

	card.WriteString("\n")
	if m.detectedReady {
		card.WriteString(m.theme.successText.Render(fmt.Sprintf("✓ Detected %d package managers in background", len(m.availableProviders))))
	} else {
		card.WriteString(m.theme.subtle.Render(m.spinner.View() + " Detecting package managers in background..."))
	}

	boxW := min(iw-2, max(62, iw-4))
	return m.theme.promptBox.Width(boxW).Render(card.String())
}

func (m Model) renderDetecting() string {
	return fmt.Sprintf("%s Scanning macOS for installed package managers and toolchains...", m.spinner.View())
}

func (m Model) renderSelectProviders(iw, bodyH int) string {
	var b strings.Builder

	if len(m.availableProviders) == 0 {
		return m.theme.warningText.Render("No supported package managers were detected on this machine.")
	}

	usedLines := 0

	if m.statusBanner != "" {
		style := m.theme.successText
		if m.statusIsError {
			style = m.theme.warningText
		}
		b.WriteString(style.Render(truncate(m.statusBanner, iw)) + "\n\n")
		usedLines += 2
	}

	if m.providerFilterMode || m.providerFilter != "" {
		cursor := ""
		if m.providerFilterMode {
			cursor = "▌"
		}
		b.WriteString(m.theme.filterPrompt.Render("Filter: ") + m.providerFilter + cursor + "\n\n")
		usedLines += 2
	}

	visible := m.visibleProviderIndices()
	selectedCount := len(m.selectedProviders())

	reservedBottom := 0
	if len(m.unavailableProviders) > 0 {
		reservedBottom += 2
	}

	maxRows := max(3, bodyH-usedLines-reservedBottom-2)
	start, end := windowRange(m.providerCursor, len(visible), maxRows)

	meta := fmt.Sprintf("%d detected · %d selected", len(m.availableProviders), selectedCount)
	if len(visible) > maxRows {
		meta += fmt.Sprintf(" · showing %d–%d of %d", start+1, end, len(visible))
	}
	b.WriteString(m.theme.subtle.Render(meta) + "\n\n")

	// Dynamic column widths based on live terminal width.
	nameW := clampInt(iw/4, 20, 30)
	catW := 14
	verW := 11
	fixedPrefix := 2 + 3 + 1 + nameW + 1 + catW + 1 + verW
	noteW := iw - fixedPrefix - 4

	for row := start; row < end; row++ {
		idx := visible[row]
		item := m.availableProviders[idx]
		p := item.status.Provider
		det := item.status.Detection

		pointer := "  "
		if row == m.providerCursor {
			pointer = m.theme.cursor.Render("▸ ")
		}

		box := m.theme.uncheckedBox.Render("[ ]")
		if item.selected {
			box = m.theme.checkedBox.Render("[✓]")
		}

		name := padRight(truncate(p.Name(), nameW), nameW)
		if row == m.providerCursor {
			name = m.theme.selectedRow.Render(name)
		}

		cat := m.theme.providerTag.Render(padRight(truncate(string(p.Category()), catW), catW))
		ver := m.theme.subtle.Render(padRight(truncate(det.Version, verW), verW))

		line := fmt.Sprintf("%s%s %s %s %s", pointer, box, name, cat, ver)
		if det.Note != "" && noteW > 12 {
			line += "  " + m.theme.warningText.Render("· "+truncate(det.Note, noteW))
		}
		b.WriteString(line + "\n")
	}

	if len(visible) == 0 {
		b.WriteString(m.theme.subtle.Render("  No matching package managers.\n"))
	}

	if len(m.unavailableProviders) > 0 {
		names := make([]string, 0, len(m.unavailableProviders))
		for _, u := range m.unavailableProviders {
			names = append(names, u.Provider.ID())
		}
		b.WriteString("\n")
		b.WriteString(m.theme.subtle.Render(truncate("Not installed: "+strings.Join(names, ", "), iw)))
	}

	return strings.TrimRight(b.String(), "\n")
}

func (m Model) renderChecking(iw, bodyH int) string {
	var b strings.Builder
	nameW := clampInt(iw/3, 22, 32)
	maxErrW := max(24, iw-nameW-20)

	limit := min(len(m.checkStates), max(3, bodyH))
	for i := 0; i < limit; i++ {
		cs := m.checkStates[i]
		name := padRight(truncate(cs.provider.Name(), nameW), nameW)
		if !cs.done {
			b.WriteString(fmt.Sprintf("  %s %s %s\n", m.spinner.View(), name, m.theme.subtle.Render("checking...")))
			continue
		}
		dur := m.theme.subtle.Render(fmt.Sprintf("(%s)", cs.result.Duration.Round(100*time.Millisecond)))
		if cs.result.Error != "" {
			b.WriteString(fmt.Sprintf("  %s %s %s %s\n",
				m.theme.errorText.Render("✗"),
				name,
				m.theme.errorText.Render(truncate(cs.result.Error, maxErrW)),
				dur,
			))
		} else if len(cs.result.Updates) == 0 {
			b.WriteString(fmt.Sprintf("  %s %s %s %s\n",
				m.theme.successText.Render("✓"),
				name,
				m.theme.subtle.Render("up to date"),
				dur,
			))
		} else {
			label := fmt.Sprintf("%d update", len(cs.result.Updates))
			if len(cs.result.Updates) != 1 {
				label += "s"
			}
			b.WriteString(fmt.Sprintf("  %s %s %s %s\n",
				m.theme.successText.Render("✓"),
				name,
				m.theme.stepLabel.Render(label),
				dur,
			))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func (m Model) renderSelectUpdates(iw, bodyH int) string {
	var b strings.Builder

	if len(m.updates) == 0 {
		b.WriteString(m.theme.successText.Render("✓ Everything is up to date!"))
		if len(m.checkWarnings) > 0 {
			b.WriteString("\n\n")
			for _, w := range m.checkWarnings {
				b.WriteString(m.theme.warningText.Render("⚠ "+truncate(w, max(24, iw-2))) + "\n")
			}
		}
		if len(m.checkErrors) > 0 {
			b.WriteString("\n" + m.theme.warningText.Render("Some managers reported errors during scan:") + "\n")
			for _, ce := range m.checkErrors {
				b.WriteString(fmt.Sprintf("  • %s: %s\n", ce.ProviderName, truncate(ce.Error, max(24, iw-lipgloss.Width(ce.ProviderName)-8))))
			}
		}
		return strings.TrimRight(b.String(), "\n")
	}

	majorCnt, minorCnt, patchCnt := 0, 0, 0
	for _, it := range m.updates {
		switch it.update.Bump {
		case core.BumpMajor:
			majorCnt++
		case core.BumpMinor:
			minorCnt++
		case core.BumpPatch:
			patchCnt++
		}
	}
	selectedCnt := len(m.selectedUpdates())

	visible := m.visibleUpdateIndices()

	usedTop := 2 // stats line + blank line
	if len(m.checkWarnings) > 0 {
		usedTop += len(m.checkWarnings)
	}
	if len(m.checkErrors) > 0 {
		usedTop++
	}
	if m.updateFilterMode || m.updateFilter != "" {
		usedTop++
	}

	var inspectorStr string
	var inlineCallout string
	usedBottom := 0
	if m.statusBanner != "" {
		usedBottom += 2
	}
	if m.updateCursor >= 0 && m.updateCursor < len(visible) {
		focusedItem := m.updates[visible[m.updateCursor]]
		focused := focusedItem.effectiveUpdate()
		if m.showInspector {
			inspectorStr = m.renderInspector(focused, iw)
			usedBottom += lipgloss.Height(inspectorStr) + 1
		} else if focusedItem.mode != selectMinor && focused.Notes != nil && focused.Notes.HasBreaking && len(focused.Notes.Breaking) > 0 {
			inlineCallout = m.theme.breakingWarn.Render("⚠ Breaking note: "+truncate(focused.Notes.Breaking[0], max(30, iw-38))) +
				" " + m.theme.subtle.Render("(press i for details)")
			usedBottom += 2
		}
	}

	maxRows := max(3, bodyH-usedTop-usedBottom)
	start, end := windowRange(m.updateCursor, len(visible), maxRows)

	stats := fmt.Sprintf("%d updates (%d selected) · %d MAJOR · %d minor · %d patch",
		len(m.updates), selectedCnt, majorCnt, minorCnt, patchCnt)
	if len(visible) > maxRows {
		stats += fmt.Sprintf(" · showing %d–%d of %d", start+1, end, len(visible))
	}
	b.WriteString(m.theme.subtle.Render(stats) + "\n")

	if len(m.checkWarnings) > 0 {
		for _, w := range m.checkWarnings {
			b.WriteString(m.theme.warningText.Render("⚠ "+truncate(w, max(24, iw-2))) + "\n")
		}
	}

	if len(m.checkErrors) > 0 {
		names := make([]string, 0, len(m.checkErrors))
		for _, ce := range m.checkErrors {
			names = append(names, ce.ProviderID)
		}
		b.WriteString(m.theme.warningText.Render("Scan errors: "+strings.Join(names, ", ")) + "\n")
	}

	if m.updateFilterMode || m.updateFilter != "" {
		cursor := ""
		if m.updateFilterMode {
			cursor = "▌"
		}
		b.WriteString(m.theme.filterPrompt.Render("Filter: ") + m.updateFilter + cursor + "\n")
	}
	b.WriteString("\n")

	// Dynamic column widths reserving space for bump badge and optional note hint.
	provW := 13
	verSideW := clampInt((iw-68)/4, 9, 16)
	verColW := verSideW*2 + 3
	pkgW := clampInt(iw-provW-verColW-38, 14, 38)

	for row := start; row < end; row++ {
		idx := visible[row]
		item := m.updates[idx]
		u := item.effectiveUpdate()

		pointer := "  "
		if row == m.updateCursor {
			pointer = m.theme.cursor.Render("▸ ")
		}

		box := m.theme.uncheckedBox.Render("[ ]")
		switch item.mode {
		case selectFull:
			box = m.theme.checkedBox.Render("[✓]")
		case selectMinor:
			box = m.theme.badgeMinor.Render("[◐]")
		}

		provTag := m.theme.providerTag.Render(padRight(truncate(u.ProviderID, provW), provW))
		pkgName := padRight(truncate(u.Name, pkgW), pkgW)
		if row == m.updateCursor {
			pkgName = m.theme.selectedRow.Render(pkgName)
		}

		oldV := truncate(u.CurrentVersion, verSideW)
		newV := truncate(u.LatestVersion, verSideW)
		verPlainLen := lipgloss.Width(oldV) + 3 + lipgloss.Width(newV)
		verPad := ""
		if verColW > verPlainLen {
			verPad = strings.Repeat(" ", verColW-verPlainLen)
		}
		verDiff := m.theme.versionOld.Render(oldV) + " " + m.theme.arrow.Render("→") + " " + m.theme.versionNew.Render(newV) + verPad

		badge := m.theme.renderBumpBadge(u.Bump)

		rowStr := fmt.Sprintf("%s%s %s %s %s %s", pointer, box, provTag, pkgName, verDiff, badge)

		noteHint := ""
		if item.mode == selectMinor {
			noteHint = " " + m.theme.subtle.Render("(major: "+item.update.LatestVersion+")")
		} else if m.loadingNotes[notesCacheKey(u)] {
			noteHint = " " + m.theme.subtle.Render(m.spinner.View()+" notes")
		} else if u.Notes != nil && u.Notes.HasBreaking {
			noteHint = " " + m.theme.breakingWarn.Render("⚠ breaking")
		} else if u.NeedsSudo {
			noteHint = " " + m.theme.warningText.Render("sudo")
		}
		if noteHint != "" && lipgloss.Width(rowStr)+lipgloss.Width(noteHint) <= iw {
			rowStr += noteHint
		}

		b.WriteString(rowStr + "\n")
	}

	if len(visible) == 0 {
		b.WriteString(m.theme.subtle.Render("  No matching updates.\n"))
	}

	if inspectorStr != "" {
		b.WriteString("\n" + inspectorStr)
	} else if inlineCallout != "" {
		b.WriteString("\n" + inlineCallout)
	}

	if m.statusBanner != "" {
		style := m.theme.warningText
		if !m.statusIsError {
			style = m.theme.subtle
		}
		b.WriteString("\n\n" + style.Render(truncate(m.statusBanner, iw)))
	}

	return strings.TrimRight(b.String(), "\n")
}

func (m Model) renderInspector(u core.Update, iw int) string {
	var body strings.Builder
	contentW := max(40, iw-4)

	body.WriteString(m.theme.sectionHeader.Render(truncate(fmt.Sprintf("Release Notes · %s (%s → %s)", u.Name, u.CurrentVersion, u.LatestVersion), contentW)))
	body.WriteString("\n")
	cmdPreview := strings.Join(u.Command, " ")
	if u.NeedsSudo && cmdPreview != "" {
		cmdPreview = "sudo " + cmdPreview
	}
	body.WriteString(m.theme.subtle.Render(truncate("Command: "+cmdPreview, contentW)))
	body.WriteString("\n")

	if m.loadingNotes[notesCacheKey(u)] {
		body.WriteString("\n" + m.spinner.View() + " Fetching release notes from GitHub / registry...")
	} else if !m.opts.FetchNotes {
		body.WriteString("\n" + m.theme.subtle.Render("Release notes fetching is disabled (--no-notes)."))
	} else if u.Notes == nil {
		body.WriteString("\n" + m.theme.subtle.Render("Press i again or navigate to load release notes."))
	} else {
		if u.Notes.Source != "" {
			line := u.Notes.Source
			if u.Notes.URL != "" {
				line += " · " + u.Notes.URL
			}
			body.WriteString(m.theme.subtle.Render(truncate(line, contentW)) + "\n")
		}
		if u.Notes.Error != "" {
			body.WriteString("\n" + m.theme.subtle.Render(truncate("Info: "+u.Notes.Error, contentW)))
		} else {
			if len(u.Notes.Breaking) > 0 {
				body.WriteString("\n" + m.theme.breakingWarn.Render("⚠ Potential Breaking Changes:") + "\n")
				for _, line := range u.Notes.Breaking {
					body.WriteString("  • " + truncate(line, contentW-4) + "\n")
				}
			}
			if len(u.Notes.Summary) > 0 {
				body.WriteString("\n" + m.theme.sectionHeader.Render("Highlights:") + "\n")
				for _, line := range u.Notes.Summary {
					body.WriteString("  • " + truncate(line, contentW-4) + "\n")
				}
			}
			if len(u.Notes.Breaking) == 0 && len(u.Notes.Summary) == 0 {
				body.WriteString("\n" + m.theme.subtle.Render("Release published with no bullet-point summary."))
			}
		}
	}

	return m.theme.inspectorBox.Width(iw - 2).Render(strings.TrimRight(body.String(), "\n"))
}

func (m Model) renderUpgrading(iw, bodyH int) string {
	var b strings.Builder

	doneMap := make(map[int]core.UpgradeResult, len(m.results))
	for i, r := range m.results {
		doneMap[i] = r
	}

	maxQueueRows := min(len(m.upgradeQueue), max(4, bodyH/2))
	start, end := windowRange(m.upgradeIndex, len(m.upgradeQueue), maxQueueRows)

	pkgW := clampInt(iw/4, 16, 32)
	verW := clampInt((iw-pkgW-32)/2, 8, 16)
	for i := start; i < end; i++ {
		upd := m.upgradeQueue[i]
		label := fmt.Sprintf("%s %s %s → %s",
			padRight(truncate(upd.ProviderID, 13), 13),
			padRight(truncate(upd.Name, pkgW), pkgW),
			truncate(upd.CurrentVersion, verW),
			truncate(upd.LatestVersion, verW),
		)
		if res, ok := doneMap[i]; ok {
			if res.Success {
				b.WriteString(fmt.Sprintf("  %s %s %s\n",
					m.theme.successText.Render("✓"),
					label,
					m.theme.subtle.Render(fmt.Sprintf("(%s)", res.Duration.Round(100*time.Millisecond))),
				))
			} else {
				b.WriteString(fmt.Sprintf("  %s %s %s\n",
					m.theme.errorText.Render("✗"),
					label,
					m.theme.errorText.Render("failed"),
				))
			}
		} else if i == m.upgradeIndex {
			b.WriteString(fmt.Sprintf("  %s %s\n", m.spinner.View(), m.theme.selectedRow.Render(label)))
		} else {
			b.WriteString(fmt.Sprintf("  %s %s\n", m.theme.subtle.Render("·"), m.theme.subtle.Render(label)))
		}
	}

	if len(m.upgradeLogs) > 0 {
		availLogLines := max(4, bodyH-(end-start)-4)
		logStart := 0
		if len(m.upgradeLogs) > availLogLines {
			logStart = len(m.upgradeLogs) - availLogLines
		}
		lines := make([]string, 0, len(m.upgradeLogs)-logStart)
		for _, l := range m.upgradeLogs[logStart:] {
			lines = append(lines, truncate(l, iw-6))
		}
		b.WriteString("\n")
		b.WriteString(m.theme.logBox.Width(iw - 2).Render(strings.Join(lines, "\n")))
	}

	return strings.TrimRight(b.String(), "\n")
}

func (m Model) renderSummary(iw, bodyH int) string {
	var b strings.Builder

	succeeded, failed := 0, 0
	for _, r := range m.results {
		if r.Success {
			succeeded++
		} else {
			failed++
		}
	}

	bannerText := fmt.Sprintf("%s  %d succeeded   %s  %d failed   ·   total %s",
		m.theme.successText.Render("✓"), succeeded,
		m.theme.errorText.Render("✗"), failed,
		m.totalDuration.Round(100*time.Millisecond),
	)
	if m.opts.DryRun {
		bannerText = "DRY RUN COMPLETE · " + bannerText
	}
	banner := m.theme.summaryBanner.Render(bannerText)
	b.WriteString(banner + "\n\n")

	pruneActs, wipeActs := provider.SplitCleanupActions(m.cleanupActions())
	tipLines := formatCleanupTipLines(
		pruneActs,
		wipeActs,
		m.cleanupPruneDone || (m.cleanupErr && m.cleanupPruneErr),
		m.cleanupWipeDone || (m.cleanupErr && m.cleanupWipeErr),
	)
	used := lipgloss.Height(banner) + 2
	if m.cleanupRunning {
		used += 2
	} else {
		if m.cleanupMessage != "" {
			used += 2
		}
		if len(tipLines) > 0 {
			used += len(tipLines) + 1
		}
	}
	if m.opts.HistoryStore != nil && m.opts.HistoryStore.Path != "" && !m.opts.DryRun {
		used += 2
	}

	var errBox string
	if m.showSummaryErr && m.summaryCursor >= 0 && m.summaryCursor < len(m.results) {
		sel := m.results[m.summaryCursor]
		out := sel.Output
		if out == "" {
			out = sel.Error
		}
		if out == "" {
			out = "(no command output captured)"
		}
		maxOutLines := max(3, min(10, bodyH/3))
		cappedOut := capOutputLines(out, maxOutLines, iw-6)
		errBox = m.theme.logBox.Width(iw - 2).Render(
			m.theme.sectionHeader.Render(truncate("$ "+sel.Command, iw-6)) + "\n" + cappedOut,
		)
		used += lipgloss.Height(errBox) + 1
	}

	maxRows := max(3, bodyH-used)
	start, end := windowRange(m.summaryCursor, len(m.results), maxRows)
	pkgW := clampInt(iw/4, 16, 32)
	verW := clampInt((iw-pkgW-40)/2, 8, 16)

	for i := start; i < end; i++ {
		r := m.results[i]
		pointer := "  "
		if i == m.summaryCursor {
			pointer = m.theme.cursor.Render("▸ ")
		}
		icon := m.theme.successText.Render("✓")
		if !r.Success {
			icon = m.theme.errorText.Render("✗")
		}
		row := fmt.Sprintf("%s%s %s %s %s → %s  %s",
			pointer,
			icon,
			padRight(truncate(r.Update.ProviderID, 13), 13),
			padRight(truncate(r.Update.Name, pkgW), pkgW),
			truncate(r.Update.CurrentVersion, verW),
			truncate(r.Update.LatestVersion, verW),
			m.theme.subtle.Render(fmt.Sprintf("(%s)", r.Duration.Round(100*time.Millisecond))),
		)
		if !r.Success && r.Error != "" {
			rem := iw - lipgloss.Width(row) - 2
			if rem > 10 {
				row += "  " + m.theme.errorText.Render(truncate(r.Error, rem))
			}
		}
		b.WriteString(row + "\n")
	}

	if errBox != "" {
		b.WriteString("\n" + errBox + "\n")
	}

	if m.cleanupRunning {
		b.WriteString("\n" + m.spinner.View() + " Cleaning package caches...\n")
	} else {
		if m.cleanupMessage != "" {
			style := m.theme.successText
			if m.cleanupErr {
				style = m.theme.errorText
			}
			retrySuffix := ""
			if m.cleanupErr {
				canRetryPrune := len(pruneActs) > 0 && !m.cleanupPruneDone && m.cleanupPruneErr
				canRetryWipe := len(wipeActs) > 0 && !m.cleanupWipeDone && m.cleanupWipeErr
				switch {
				case canRetryPrune && canRetryWipe:
					retrySuffix = " (press c or C to retry)"
				case canRetryPrune:
					retrySuffix = " (press c to retry)"
				case canRetryWipe:
					retrySuffix = " (press C to retry)"
				}
			}
			maxMsgW := max(16, iw-lipgloss.Width(retrySuffix))
			b.WriteString("\n" + style.Render(truncate(m.cleanupMessage, maxMsgW)+retrySuffix) + "\n")
		}
		if len(tipLines) > 0 {
			b.WriteString("\n")
			for _, line := range tipLines {
				b.WriteString(m.theme.warningText.Render(truncate(line, iw)) + "\n")
			}
		}
	}

	if m.opts.HistoryStore != nil && m.opts.HistoryStore.Path != "" && !m.opts.DryRun {
		b.WriteString("\n" + m.theme.subtle.Render(truncate("History logged to "+m.opts.HistoryStore.Path, iw)))
	}

	return strings.TrimRight(b.String(), "\n")
}

func formatCleanupTipLines(pruneActs, wipeActs []provider.CleanupAction, pruneDone, wipeDone bool) []string {
	joinLabels := func(acts []provider.CleanupAction) string {
		out := make([]string, 0, len(acts))
		for _, a := range acts {
			out = append(out, a.Label)
		}
		return strings.Join(out, ", ")
	}
	joinIDs := func(acts []provider.CleanupAction) string {
		out := make([]string, 0, len(acts))
		for _, a := range acts {
			out = append(out, a.ID)
		}
		return strings.Join(out, ", ")
	}
	var lines []string
	showPrune := len(pruneActs) > 0 && !pruneDone
	showWipe := len(wipeActs) > 0 && !wipeDone
	if showPrune {
		lines = append(lines, fmt.Sprintf("Cache: [c] prune old (%s)", joinLabels(pruneActs)))
	}
	if showWipe {
		if showPrune {
			lines = append(lines, fmt.Sprintf("       [C] full wipe all incl. %s (next install re-downloads)", joinIDs(wipeActs)))
		} else {
			lines = append(lines, fmt.Sprintf("Cache: [C] full wipe %s (next install re-downloads)", joinIDs(wipeActs)))
		}
	}
	return lines
}

func capOutputLines(s string, maxLines, maxWidth int) string {
	rawLines := strings.Split(ansi.Strip(s), "\n")
	if len(rawLines) > maxLines {
		rawLines = rawLines[len(rawLines)-maxLines:]
	}
	out := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		out = append(out, truncate(l, maxWidth))
	}
	return strings.Join(out, "\n")
}

func windowRange(cursor, total, maxRows int) (int, int) {
	if total <= maxRows {
		return 0, total
	}
	start := cursor - maxRows/2
	if start < 0 {
		start = 0
	}
	end := start + maxRows
	if end > total {
		end = total
		start = end - maxRows
	}
	return start, end
}

// truncate normalizes line breaks and truncates s to at most maxW display cells
// without splitting multi-byte UTF-8 runes.
func truncate(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if strings.ContainsAny(s, "\r\n") {
		s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
	}
	if lipgloss.Width(s) <= maxW {
		return s
	}
	if maxW == 1 {
		return "…"
	}
	var b strings.Builder
	curW := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if curW+rw > maxW-1 {
			break
		}
		b.WriteRune(r)
		curW += rw
	}
	b.WriteRune('…')
	return b.String()
}

// padRight pads s with trailing spaces to reach width display cells.
func padRight(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
