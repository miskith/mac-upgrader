package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/miskith/mac-upgrader/internal/core"
)

func (m Model) View() string {
	var b strings.Builder

	b.WriteString(m.renderHeader())
	b.WriteString("\n\n")

	switch m.screen {
	case ScreenDetecting:
		b.WriteString(m.renderDetecting())
	case ScreenSelectProviders:
		b.WriteString(m.renderSelectProviders())
	case ScreenChecking:
		b.WriteString(m.renderChecking())
	case ScreenSelectUpdates:
		b.WriteString(m.renderSelectUpdates())
	case ScreenUpgrading:
		b.WriteString(m.renderUpgrading())
	case ScreenSummary:
		b.WriteString(m.renderSummary())
	}

	return lipgloss.NewStyle().Padding(1, 2).Render(b.String())
}

func (m Model) renderHeader() string {
	title := m.theme.appTitle.Render("mac-upgrader")
	if m.opts.Version != "" {
		title += " " + m.theme.subtle.Render(m.opts.Version)
	}
	if m.opts.DryRun {
		title += " " + m.theme.dryRunBadge.Render("DRY RUN")
	}

	var step string
	switch m.screen {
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

	return title + "   " + m.theme.stepLabel.Render(step)
}

func (m Model) renderDetecting() string {
	return fmt.Sprintf("%s Scanning macOS for installed package managers and toolchains...\n\n%s",
		m.spinner.View(),
		m.theme.helpBar.Render("q quit"),
	)
}

func (m Model) renderSelectProviders() string {
	var b strings.Builder

	if len(m.availableProviders) == 0 {
		b.WriteString(m.theme.warningText.Render("No supported package managers were detected on this machine."))
		b.WriteString("\n\n")
		b.WriteString(m.theme.helpBar.Render("q quit"))
		return b.String()
	}

	if m.providerFilterMode || m.providerFilter != "" {
		cursor := ""
		if m.providerFilterMode {
			cursor = "▌"
		}
		b.WriteString(m.theme.filterPrompt.Render("Filter: ") + m.providerFilter + cursor + "\n\n")
	}

	visible := m.visibleProviderIndices()
	selectedCount := len(m.selectedProviders())
	b.WriteString(m.theme.subtle.Render(fmt.Sprintf("%d detected · %d selected", len(m.availableProviders), selectedCount)))
	b.WriteString("\n\n")

	maxRows := m.maxListRows(12)
	start, end := windowRange(m.providerCursor, len(visible), maxRows)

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

		name := fmt.Sprintf("%-24s", p.Name())
		if row == m.providerCursor {
			name = m.theme.selectedRow.Render(name)
		}

		cat := m.theme.providerTag.Render(fmt.Sprintf("%-13s", string(p.Category())))
		ver := m.theme.subtle.Render(fmt.Sprintf("%-10s", truncate(det.Version, 10)))

		line := fmt.Sprintf("%s%s %s %s %s", pointer, box, name, cat, ver)
		if det.Note != "" {
			line += "  " + m.theme.warningText.Render("· "+det.Note)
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
		b.WriteString(m.theme.subtle.Render("Not installed: " + strings.Join(names, ", ")))
		b.WriteString("\n")
	}

	if m.statusBanner != "" {
		b.WriteString("\n" + m.theme.warningText.Render(m.statusBanner) + "\n")
	}

	b.WriteString(m.theme.helpBar.Render("↑/↓ move · space toggle · a all/none · / filter · enter check updates · q quit"))
	return b.String()
}

func (m Model) renderChecking() string {
	var b strings.Builder
	for _, cs := range m.checkStates {
		name := fmt.Sprintf("%-24s", cs.provider.Name())
		if !cs.done {
			b.WriteString(fmt.Sprintf("  %s %s %s\n", m.spinner.View(), name, m.theme.subtle.Render("checking...")))
			continue
		}
		dur := m.theme.subtle.Render(fmt.Sprintf("(%s)", cs.result.Duration.Round(100*time.Millisecond)))
		if cs.result.Error != "" {
			b.WriteString(fmt.Sprintf("  %s %s %s %s\n",
				m.theme.errorText.Render("✗"),
				name,
				m.theme.errorText.Render(truncate(cs.result.Error, 56)),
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

	b.WriteString("\n")
	b.WriteString(m.theme.helpBar.Render("Running update checks concurrently · q quit"))
	return b.String()
}

func (m Model) renderSelectUpdates() string {
	var b strings.Builder

	if len(m.updates) == 0 {
		b.WriteString(m.theme.successText.Render("✓ Everything is up to date!"))
		b.WriteString("\n")
		if len(m.checkErrors) > 0 {
			b.WriteString("\n" + m.theme.warningText.Render("Some managers reported errors during scan:") + "\n")
			for _, ce := range m.checkErrors {
				b.WriteString(fmt.Sprintf("  • %s: %s\n", ce.ProviderName, ce.Error))
			}
		}
		b.WriteString("\n")
		b.WriteString(m.theme.helpBar.Render("b back to managers · enter/q quit"))
		return b.String()
	}

	// Count bump breakdown.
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
	stats := fmt.Sprintf("%d updates (%d selected) · %d MAJOR · %d minor · %d patch",
		len(m.updates), selectedCnt, majorCnt, minorCnt, patchCnt)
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

	visible := m.visibleUpdateIndices()
	reserved := 11
	if m.showInspector {
		reserved = 21
	}
	maxRows := m.maxListRows(reserved)
	start, end := windowRange(m.updateCursor, len(visible), maxRows)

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

		provTag := m.theme.providerTag.Render(fmt.Sprintf("%-12s", truncate(u.ProviderID, 12)))
		pkgName := fmt.Sprintf("%-24s", truncate(u.Name, 24))
		if row == m.updateCursor {
			pkgName = m.theme.selectedRow.Render(pkgName)
		}

		verDiff := fmt.Sprintf("%s %s %s",
			m.theme.versionOld.Render(truncate(u.CurrentVersion, 14)),
			m.theme.arrow.Render("→"),
			m.theme.versionNew.Render(truncate(u.LatestVersion, 14)),
		)

		badge := m.theme.renderBumpBadge(u.Bump)

		noteHint := ""
		if m.loadingNotes[u.Key()] {
			noteHint = " " + m.theme.subtle.Render(m.spinner.View()+" notes")
		} else if u.Notes != nil && u.Notes.HasBreaking {
			noteHint = " " + m.theme.breakingWarn.Render("⚠ breaking")
		}

		b.WriteString(fmt.Sprintf("%s%s %s %s %-34s %s%s\n", pointer, box, provTag, pkgName, verDiff, badge, noteHint))
	}

	if len(visible) == 0 {
		b.WriteString(m.theme.subtle.Render("  No matching updates.\n"))
	}

	// Render inline breaking-change callout or full inspector panel for focused item.
	if m.updateCursor >= 0 && m.updateCursor < len(visible) {
		focused := m.updates[visible[m.updateCursor]].update
		if m.showInspector {
			b.WriteString("\n" + m.renderInspector(focused) + "\n")
		} else if focused.Notes != nil && focused.Notes.HasBreaking && len(focused.Notes.Breaking) > 0 {
			b.WriteString("\n" + m.theme.breakingWarn.Render("⚠ Breaking note: "+truncate(focused.Notes.Breaking[0], maxInt(40, m.width-26))) + " " + m.theme.subtle.Render("(press i for details)") + "\n")
		}
	}

	if m.statusBanner != "" {
		b.WriteString("\n" + m.theme.warningText.Render(m.statusBanner) + "\n")
	}

	b.WriteString(m.theme.helpBar.Render("↑/↓ move · space toggle · a all · m non-major · i release notes · / filter · b back · enter upgrade · q quit"))
	return b.String()
}

func (m Model) renderInspector(u core.Update) string {
	var body strings.Builder
	maxW := maxInt(50, m.width-10)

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
			body.WriteString(m.theme.subtle.Render(truncate(line, maxW-4)) + "\n")
		}
		if u.Notes.Error != "" {
			body.WriteString("\n" + m.theme.subtle.Render("Info: "+u.Notes.Error))
		} else {
			if len(u.Notes.Breaking) > 0 {
				body.WriteString("\n" + m.theme.breakingWarn.Render("⚠ Potential Breaking Changes:") + "\n")
				for _, line := range u.Notes.Breaking {
					body.WriteString("  • " + truncate(line, maxW-8) + "\n")
				}
			}
			if len(u.Notes.Summary) > 0 {
				body.WriteString("\n" + m.theme.sectionHeader.Render("Highlights:") + "\n")
				for _, line := range u.Notes.Summary {
					body.WriteString("  • " + truncate(line, maxW-8) + "\n")
				}
			}
			if len(u.Notes.Breaking) == 0 && len(u.Notes.Summary) == 0 {
				body.WriteString("\n" + m.theme.subtle.Render("Release published with no bullet-point summary."))
			}
		}
	}

	return m.theme.inspectorBox.Width(minInt(maxW, 108)).Render(strings.TrimRight(body.String(), "\n"))
}

func (m Model) renderUpgrading() string {
	var b strings.Builder

	doneMap := make(map[int]core.UpgradeResult, len(m.results))
	for i, r := range m.results {
		doneMap[i] = r
	}

	for i, upd := range m.upgradeQueue {
		label := fmt.Sprintf("%-12s %-24s %s → %s",
			truncate(upd.ProviderID, 12),
			truncate(upd.Name, 24),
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
		maxW := maxInt(50, m.width-10)
		lines := make([]string, 0, len(m.upgradeLogs))
		for _, l := range m.upgradeLogs {
			lines = append(lines, truncate(l, maxW-4))
		}
		b.WriteString("\n")
		b.WriteString(m.theme.logBox.Width(minInt(maxW, 108)).Render(strings.Join(lines, "\n")))
		b.WriteString("\n")
	}

	b.WriteString(m.theme.helpBar.Render("Upgrading selected packages sequentially · ctrl+c abort"))
	return b.String()
}

func (m Model) renderSummary() string {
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
	b.WriteString(m.theme.summaryBanner.Render(bannerText) + "\n\n")

	for i, r := range m.results {
		pointer := "  "
		if i == m.summaryCursor {
			pointer = m.theme.cursor.Render("▸ ")
		}
		icon := m.theme.successText.Render("✓")
		if !r.Success {
			icon = m.theme.errorText.Render("✗")
		}
		row := fmt.Sprintf("%s%s %-12s %-24s %s → %s  %s",
			pointer,
			icon,
			truncate(r.Update.ProviderID, 12),
			truncate(r.Update.Name, 24),
			r.Update.CurrentVersion,
			r.Update.LatestVersion,
			m.theme.subtle.Render(fmt.Sprintf("(%s)", r.Duration.Round(100*time.Millisecond))),
		)
		if !r.Success && r.Error != "" {
			row += "  " + m.theme.errorText.Render(truncate(r.Error, 32))
		}
		b.WriteString(row + "\n")
	}

	if m.showSummaryErr && m.summaryCursor >= 0 && m.summaryCursor < len(m.results) {
		sel := m.results[m.summaryCursor]
		out := sel.Output
		if out == "" {
			out = sel.Error
		}
		if out == "" {
			out = "(no command output captured)"
		}
		maxW := maxInt(50, m.width-10)
		b.WriteString("\n" + m.theme.logBox.Width(minInt(maxW, 108)).Render(
			m.theme.sectionHeader.Render("$ "+sel.Command)+"\n"+truncate(out, 600),
		) + "\n")
	}

	if m.cleanupRunning {
		b.WriteString("\n" + m.spinner.View() + " Running brew cleanup...\n")
	} else if m.cleanupMessage != "" {
		b.WriteString("\n" + m.theme.successText.Render(m.cleanupMessage) + "\n")
	}

	if m.opts.HistoryStore != nil && m.opts.HistoryStore.Path != "" && !m.opts.DryRun {
		b.WriteString("\n" + m.theme.subtle.Render("History logged to "+m.opts.HistoryStore.Path) + "\n")
	}

	help := "↑/↓ select · i inspect output · r rescan · enter/q quit"
	if m.hasBrewSuccess() && !m.opts.DryRun && m.cleanupMessage == "" {
		help = "c run brew cleanup · " + help
	}
	b.WriteString(m.theme.helpBar.Render(help))
	return b.String()
}

func (m Model) maxListRows(reserved int) int {
	rows := m.height - reserved
	if rows < 5 {
		return 5
	}
	if rows > 22 {
		return 22
	}
	return rows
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
