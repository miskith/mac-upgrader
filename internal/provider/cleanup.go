package provider

import "github.com/miskith/mac-upgrader/internal/core"

// CleanupMode distinguishes safe stale-entry pruning from full cache wipes.
type CleanupMode string

const (
	// CleanupPrune removes only old or unreferenced cache artifacts.
	CleanupPrune CleanupMode = "prune"
	// CleanupFullWipe clears the entire package cache (next install re-downloads).
	CleanupFullWipe CleanupMode = "wipe"
)

// CleanupAction represents an optional post-upgrade cache cleanup command.
type CleanupAction struct {
	ID      string
	Label   string
	Mode    CleanupMode
	Command []string
}

// CleanupActions returns deduplicated cache cleanup commands for package managers
// that completed at least one non-dry-run upgrade successfully.
func CleanupActions(results []core.UpgradeResult) []CleanupAction {
	seen := make(map[string]bool)
	var actions []CleanupAction

	add := func(act CleanupAction) {
		if seen[act.ID] {
			return
		}
		seen[act.ID] = true
		actions = append(actions, act)
	}

	for _, r := range results {
		if !r.Success || r.DryRun {
			continue
		}
		switch r.Update.ProviderID {
		case "brew-formula", "brew-cask":
			add(CleanupAction{ID: "brew", Label: "brew cleanup", Mode: CleanupPrune, Command: []string{"brew", "cleanup"}})
		case "uv":
			add(CleanupAction{ID: "uv", Label: "uv cache prune", Mode: CleanupPrune, Command: []string{"uv", "cache", "prune"}})
		case "pnpm":
			add(CleanupAction{ID: "pnpm", Label: "pnpm store prune", Mode: CleanupPrune, Command: []string{"pnpm", "store", "prune"}})
		case "npm":
			add(CleanupAction{ID: "npm", Label: "npm cache clean --force", Mode: CleanupFullWipe, Command: []string{"npm", "cache", "clean", "--force"}})
		case "yarn":
			add(CleanupAction{ID: "yarn", Label: "yarn cache clean", Mode: CleanupFullWipe, Command: []string{"yarn", "cache", "clean"}})
		case "composer":
			add(CleanupAction{ID: "composer", Label: "composer clear-cache", Mode: CleanupFullWipe, Command: []string{"composer", "clear-cache"}})
		}
	}
	return actions
}

// SplitCleanupActions partitions cleanup actions into safe prune commands
// and full cache wipe commands.
func SplitCleanupActions(actions []CleanupAction) (prune, fullWipe []CleanupAction) {
	for _, a := range actions {
		if a.Mode == CleanupFullWipe {
			fullWipe = append(fullWipe, a)
		} else {
			prune = append(prune, a)
		}
	}
	return prune, fullWipe
}
