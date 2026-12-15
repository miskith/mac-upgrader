package tui

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/miskith/mac-upgrader/internal/core"
)

type theme struct {
	appTitle      lipgloss.Style
	stepLabel     lipgloss.Style
	dryRunBadge   lipgloss.Style
	divider       lipgloss.Style
	sectionHeader lipgloss.Style
	subtle        lipgloss.Style
	cursor        lipgloss.Style
	selectedRow   lipgloss.Style
	checkedBox    lipgloss.Style
	uncheckedBox  lipgloss.Style
	providerTag   lipgloss.Style
	versionOld    lipgloss.Style
	versionNew    lipgloss.Style
	arrow         lipgloss.Style
	badgeMajor    lipgloss.Style
	badgeMinor    lipgloss.Style
	badgePatch    lipgloss.Style
	badgeUnknown  lipgloss.Style
	breakingWarn  lipgloss.Style
	successText   lipgloss.Style
	errorText     lipgloss.Style
	warningText   lipgloss.Style
	inspectorBox  lipgloss.Style
	promptBox     lipgloss.Style
	logBox        lipgloss.Style
	helpBar       lipgloss.Style
	filterPrompt  lipgloss.Style
	summaryBanner lipgloss.Style
}

func defaultTheme() theme {
	accent := lipgloss.AdaptiveColor{Light: "#4F46E5", Dark: "#818CF8"}
	muted := lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#9CA3AF"}
	border := lipgloss.AdaptiveColor{Light: "#D1D5DB", Dark: "#374151"}
	green := lipgloss.AdaptiveColor{Light: "#059669", Dark: "#34D399"}
	red := lipgloss.AdaptiveColor{Light: "#DC2626", Dark: "#F87171"}
	amber := lipgloss.AdaptiveColor{Light: "#D97706", Dark: "#FBBF24"}
	cyan := lipgloss.AdaptiveColor{Light: "#0284C7", Dark: "#38BDF8"}

	return theme{
		appTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(accent).
			Padding(0, 1),
		stepLabel: lipgloss.NewStyle().
			Bold(true).
			Foreground(accent),
		dryRunBadge: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#111827")).
			Background(amber).
			Padding(0, 1),
		divider: lipgloss.NewStyle().
			Foreground(border),
		sectionHeader: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.AdaptiveColor{Light: "#111827", Dark: "#F3F4F6"}),
		subtle: lipgloss.NewStyle().
			Foreground(muted),
		cursor: lipgloss.NewStyle().
			Bold(true).
			Foreground(accent),
		selectedRow: lipgloss.NewStyle().
			Bold(true),
		checkedBox: lipgloss.NewStyle().
			Bold(true).
			Foreground(green),
		uncheckedBox: lipgloss.NewStyle().
			Foreground(muted),
		providerTag: lipgloss.NewStyle().
			Foreground(cyan),
		versionOld: lipgloss.NewStyle().
			Foreground(muted),
		versionNew: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.AdaptiveColor{Light: "#111827", Dark: "#F9FAFB"}),
		arrow: lipgloss.NewStyle().
			Foreground(muted),
		badgeMajor: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(red).
			Padding(0, 1),
		badgeMinor: lipgloss.NewStyle().
			Bold(true).
			Foreground(cyan),
		badgePatch: lipgloss.NewStyle().
			Foreground(green),
		badgeUnknown: lipgloss.NewStyle().
			Foreground(muted),
		breakingWarn: lipgloss.NewStyle().
			Bold(true).
			Foreground(amber),
		successText: lipgloss.NewStyle().
			Bold(true).
			Foreground(green),
		errorText: lipgloss.NewStyle().
			Bold(true).
			Foreground(red),
		warningText: lipgloss.NewStyle().
			Foreground(amber),
		inspectorBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(accent).
			Padding(0, 1),
		promptBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(accent).
			Padding(1, 2),
		logBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(border).
			Padding(0, 1),
		helpBar: lipgloss.NewStyle().
			Foreground(muted),
		filterPrompt: lipgloss.NewStyle().
			Bold(true).
			Foreground(amber),
		summaryBanner: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(green).
			Padding(0, 2),
	}
}

func (t theme) renderBumpBadge(b core.BumpType) string {
	switch b {
	case core.BumpMajor:
		return t.badgeMajor.Render("MAJOR")
	case core.BumpMinor:
		return t.badgeMinor.Render("[minor]")
	case core.BumpPatch:
		return t.badgePatch.Render("[patch]")
	default:
		return t.badgeUnknown.Render("[update]")
	}
}
