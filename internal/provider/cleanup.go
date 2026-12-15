package provider

import "github.com/miskith/mac-upgrader/internal/core"

// CleanupAction represents an optional post-upgrade cache cleanup command.
type CleanupAction struct {
	ID      string
	Label   string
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
			add(CleanupAction{ID: "brew", Label: "brew cleanup", Command: []string{"brew", "cleanup"}})
		case "uv":
			add(CleanupAction{ID: "uv", Label: "uv cache prune", Command: []string{"uv", "cache", "prune"}})
		case "npm":
			add(CleanupAction{ID: "npm", Label: "npm cache clean --force", Command: []string{"npm", "cache", "clean", "--force"}})
		case "pnpm":
			add(CleanupAction{ID: "pnpm", Label: "pnpm store prune", Command: []string{"pnpm", "store", "prune"}})
		case "yarn":
			add(CleanupAction{ID: "yarn", Label: "yarn cache clean", Command: []string{"yarn", "cache", "clean"}})
		case "composer":
			add(CleanupAction{ID: "composer", Label: "composer clear-cache", Command: []string{"composer", "clear-cache"}})
		}
	}
	return actions
}
