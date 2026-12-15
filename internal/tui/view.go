package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/selfinstall"
)

const (
	padX = 2
	padY = 1
)

func (m Model) innerWidth() int {
	w := m.width - padX*2
	if w < 44 {
		return 44
	}
	return w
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
	bodyH := m.height - padY*2 - headerH - helpH - 2 // 1 blank line above body, 1 above footer
	if bodyH < 5 {
		bodyH = 5
	}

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
		Width(maxInt(m.width, iw+padX*2)).
		Height(maxInt(m.height, headerH+bodyH+helpH+padY*2+2)).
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
		step = fmt.Sprintf("Upgrading (%d/%d)", minInt(m.upgradeIndex+1, len(m.upgradeQueue)), len(m.upgradeQueue))
	case ScreenSummary:
		step = "Upgrade Summary"
	}

	right := m.theme.stepLabel.Render(step)
	gap := iw - lipgloss.Width(left) - lipgloss.Width(right)
	var topLine string
	if gap >= 2 {
		topLine = left + strings.Repeat(" ", gap) + right
	} else {
		topLine = left + "  " + right
	}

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
			text = "↑/↓ move · space toggle · a all · m non-major · i release notes · / filter · b back · enter upgrade · q quit"
		}
	case ScreenUpgrading:
		text = "Upgrading selected packages sequentially · ctrl+c abort"
	case ScreenSummary:
		text = "↑/↓ select · i inspect output · r rescan · enter/q quit"
		if m.hasBrewSuccess() && !m.opts.DryRun && m.cleanupMessage == "" {
			text = "c run brew cleanup · " + text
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

	if st.CollisionNote != "" {
		card.WriteString(m.theme.warningText.Render("Note: "+st.CollisionNote) + "\n\n")
	}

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

	boxW := minInt(iw, maxInt(64, iw-4))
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

	maxRows := maxInt(3, bodyH-usedLines-reservedBottom-2)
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

		name := fmt.Sprintf("%-*s", nameW, truncate(p.Name(), nameW))
		if row == m.providerCursor {
			name = m.theme.selectedRow.Render(name)
		}

		cat := m.theme.providerTag.Render(fmt.Sprintf("%-*s", catW, truncate(string(p.Category()), catW)))
		ver := m.theme.subtle.Render(fmt.Sprintf("%-*s", verW, truncate(det.Version, verW)))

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
	maxErrW := maxInt(24, iw-nameW-20)

	limit := minInt(len(m.checkStates), maxInt(3, bodyH))
	for i := 0; i < limit; i++ {
		cs := m.checkStates[i]
		name := fmt.Sprintf("%-*s", nameW, truncate(cs.provider.Name(), nameW))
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
		if len(m.checkErrors) > 0 {
			b.WriteString("\n\n" + m.theme.warningText.Render("Some managers reported errors during scan:") + "\n")
			for _, ce := range m.checkErrors {
				b.WriteString(fmt.Sprintf("  • %s: %s\n", ce.ProviderName, truncate(ce.Error, maxInt(24, iw-len(ce.ProviderName)-8))))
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
		focused := m.updates[visible[m.updateCursor]].update
		if m.showInspector {
			inspectorStr = m.renderInspector(focused, iw)
			usedBottom += lipgloss.Height(inspectorStr) + 1
		} else if focused.Notes != nil && focused.Notes.HasBreaking && len(focused.Notes.Breaking) > 0 {
			inlineCallout = m.theme.breakingWarn.Render("⚠ Breaking note: "+truncate(focused.Notes.Breaking[0], maxInt(30, iw-38))) +
				" " + m.theme.subtle.Render("(press i for details)")
			usedBottom += 2
		}
	}

	maxRows := maxInt(3, bodyH-usedTop-usedBottom)
	start, end := windowRange(m.updateCursor, len(visible), maxRows)

	stats := fmt.Sprintf("%d updates (%d selected) · %d MAJOR · %d minor · %d patch",
		len(m.updates), selectedCnt, majorCnt, minorCnt, patchCnt)
	if len(visible) > maxRows {
		stats += fmt.Sprintf(" · showing %d–%d of %d", start+1, end, len(visible))
	}
	b.WriteString(m.theme.subtle.Render(stats) + "\n")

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

	// Dynamic column widths scaling cleanly with terminal width.
	provW := 13
	verSideW := clampInt((iw-56)/4, 10, 18)
	verColW := verSideW*2 + 3
	pkgW := clampInt(iw-provW-verColW-30, 16, 40)

	for row := start; row < end; row++ {
		idx := visible[row]
		item := m.updates[idx]
		u := item.update

		pointer := "  "
		if row == m.updateCursor {
			pointer = m.theme.cursor.Render("▸ ")
		}

		box := m.theme.uncheckedBox.Render("[ ]")
		if item.selected {
			box = m.theme.checkedBox.Render("[✓]")
		}

		provTag := m.theme.providerTag.Render(fmt.Sprintf("%-*s", provW, truncate(u.ProviderID, provW)))
		pkgName := fmt.Sprintf("%-*s", pkgW, truncate(u.Name, pkgW))
		if row == m.updateCursor {
			pkgName = m.theme.selectedRow.Render(pkgName)
		}

		oldV := truncate(u.CurrentVersion, verSideW)
		newV := truncate(u.LatestVersion, verSideW)
		verPlainLen := len(oldV) + 3 + len(newV)
		verPad := ""
		if verColW > verPlainLen {
			verPad = strings.Repeat(" ", verColW-verPlainLen)
		}
		verDiff := m.theme.versionOld.Render(oldV) + " " + m.theme.arrow.Render("→") + " " + m.theme.versionNew.Render(newV) + verPad

		badge := m.theme.renderBumpBadge(u.Bump)

		noteHint := ""
		if m.loadingNotes[u.Key()] {
			noteHint = " " + m.theme.subtle.Render(m.spinner.View()+" notes")
		} else if u.Notes != nil && u.Notes.HasBreaking {
			noteHint = " " + m.theme.breakingWarn.Render("⚠ breaking")
		}

		b.WriteString(fmt.Sprintf("%s%s %s %s %s %s%s\n", pointer, box, provTag, pkgName, verDiff, badge, noteHint))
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
	contentW := maxInt(40, iw-4)

	body.WriteString(m.theme.sectionHeader.Render(fmt.Sprintf("Release Notes · %s (%s → %s)", u.Name, u.CurrentVersion, u.LatestVersion)))
	body.WriteString("\n")
	body.WriteString(m.theme.subtle.Render("Command: " + strings.Join(u.Command, " ")))
	body.WriteString("\n")

	if m.loadingNotes[u.Key()] {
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
			body.WriteString("\n" + m.theme.subtle.Render("Info: "+u.Notes.Error))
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

	// Reserve roughly half of body height for queue, rest for live log stream.
	maxQueueRows := minInt(len(m.upgradeQueue), maxInt(4, bodyH/2))
	start, end := windowRange(m.upgradeIndex, len(m.upgradeQueue), maxQueueRows)

	pkgW := clampInt(iw/4, 18, 34)
	for i := start; i < end; i++ {
		upd := m.upgradeQueue[i]
		label := fmt.Sprintf("%-13s %-*s %s → %s",
			truncate(upd.ProviderID, 13),
			pkgW, truncate(upd.Name, pkgW),
			upd.CurrentVersion,
			upd.LatestVersion,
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
		availLogLines := maxInt(4, bodyH-(end-start)-4)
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

	used := lipgloss.Height(banner) + 2
	if m.cleanupRunning || m.cleanupMessage != "" {
		used += 2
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
		errBox = m.theme.logBox.Width(iw - 2).Render(
			m.theme.sectionHeader.Render("$ "+sel.Command) + "\n" + truncate(out, maxInt(240, iw*6)),
		)
		used += lipgloss.Height(errBox) + 1
	}

	maxRows := maxInt(3, bodyH-used)
	start, end := windowRange(m.summaryCursor, len(m.results), maxRows)
	pkgW := clampInt(iw/4, 18, 34)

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
		row := fmt.Sprintf("%s%s %-13s %-*s %s → %s  %s",
			pointer,
			icon,
			truncate(r.Update.ProviderID, 13),
			pkgW, truncate(r.Update.Name, pkgW),
			r.Update.CurrentVersion,
			r.Update.LatestVersion,
			m.theme.subtle.Render(fmt.Sprintf("(%s)", r.Duration.Round(100*time.Millisecond))),
		)
		if !r.Success && r.Error != "" {
			row += "  " + m.theme.errorText.Render(truncate(r.Error, maxInt(20, iw-pkgW-48)))
		}
		b.WriteString(row + "\n")
	}

	if errBox != "" {
		b.WriteString("\n" + errBox + "\n")
	}

	if m.cleanupRunning {
		b.WriteString("\n" + m.spinner.View() + " Running brew cleanup...\n")
	} else if m.cleanupMessage != "" {
		b.WriteString("\n" + m.theme.successText.Render(m.cleanupMessage) + "\n")
	}

	if m.opts.HistoryStore != nil && m.opts.HistoryStore.Path != "" && !m.opts.DryRun {
		b.WriteString("\n" + m.theme.subtle.Render("History logged to "+m.opts.HistoryStore.Path))
	}

	return strings.TrimRight(b.String(), "\n")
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

func truncate(s string, max int) string {
	if max <= 3 || len(s) <= max {
		return s
	}
	return s[:max-1] + "…"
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

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
