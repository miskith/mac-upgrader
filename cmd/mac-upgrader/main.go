package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/miskith/mac-upgrader/internal/config"
	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/history"
	"github.com/miskith/mac-upgrader/internal/notes"
	"github.com/miskith/mac-upgrader/internal/provider"
	"github.com/miskith/mac-upgrader/internal/selfinstall"
	"github.com/miskith/mac-upgrader/internal/selfupdate"
	"github.com/miskith/mac-upgrader/internal/tui"
)

var (
	version = "dev"
	commit  = "dev"
	date    = "unknown"
)

func main() {
	var (
		onlyFlag        string
		excludeFlag     string
		configPath      string
		checkOnly       bool
		dryRun          bool
		jsonOut         bool
		noNotes         bool
		greedyCasks     bool
		noBrewUpdate    bool
		showHistory     bool
		listManagers    bool
		installGlobal   bool
		uninstallGlobal bool
		selfUpdateFlag  bool
		showVersion     bool
		concurrencyFlag int
	)

	flag.StringVar(&onlyFlag, "only", "", "Comma-separated list of manager IDs to include (e.g. brew-formula,uv,npm)")
	flag.StringVar(&excludeFlag, "exclude", "", "Comma-separated list of manager IDs to skip")
	flag.StringVar(&configPath, "config", config.DefaultPath(), "Path to config.toml")
	flag.BoolVar(&checkOnly, "check-only", false, "Check for updates and print a summary table without upgrading")
	flag.BoolVar(&dryRun, "dry-run", false, "Preview upgrade commands without executing them")
	flag.BoolVar(&jsonOut, "json", false, "Output check results as JSON (implies --check-only)")
	flag.BoolVar(&noNotes, "no-notes", false, "Disable fetching GitHub/registry release notes")
	flag.BoolVar(&greedyCasks, "greedy-casks", false, "Include auto-updating Homebrew casks")
	flag.BoolVar(&noBrewUpdate, "no-brew-update", false, "Skip running `brew update` before checking Homebrew")
	flag.BoolVar(&showHistory, "history", false, "Display recent upgrade history and exit")
	flag.BoolVar(&listManagers, "list-managers", false, "List all supported package managers and detection status")
	flag.BoolVar(&installGlobal, "install-global", false, "Install global `mac-upgrader` command (symlink on PATH or shell alias) and exit")
	flag.BoolVar(&uninstallGlobal, "uninstall-global", false, "Remove previously installed global command/alias and exit")
	flag.BoolVar(&selfUpdateFlag, "self-update", false, "Check GitHub Releases and update the mac-upgrader binary in place")
	flag.BoolVar(&showVersion, "version", false, "Print version information and exit")
	flag.IntVar(&concurrencyFlag, "concurrency", 0, "Maximum concurrent update checks (default from config or 6)")
	flag.Parse()

	if showVersion {
		fmt.Printf("mac-upgrader %s (commit %s, built %s)\n", version, commit, date)
		return
	}

	if installGlobal {
		st := selfinstall.Check()
		msg, err := selfinstall.Install(st)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error installing global command: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(msg)
		return
	}

	if uninstallGlobal {
		msg, err := selfinstall.Uninstall()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error removing global command: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(msg)
		return
	}

	if selfUpdateFlag {
		if err := runSelfUpdate(dryRun); err != nil {
			fmt.Fprintf(os.Stderr, "self-update failed: %v\n", err)
			os.Exit(1)
		}
		return
	}

	histStore := history.NewStore(history.DefaultPath())
	if showHistory {
		if err := printHistory(histStore); err != nil {
			fmt.Fprintf(os.Stderr, "error reading history: %v\n", err)
			os.Exit(1)
		}
		return
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not load config %s: %v\n", configPath, err)
	}

	if greedyCasks {
		cfg.GreedyCasks = true
	}
	if noBrewUpdate {
		cfg.BrewUpdate = false
	}
	if noNotes {
		cfg.FetchNotes = false
	}
	if concurrencyFlag > 0 {
		cfg.Concurrency = concurrencyFlag
	}

	only := splitCSV(onlyFlag)
	exclude := resolveEffectiveExcludes(only, cfg.Exclude, splitCSV(excludeFlag))

	runner := detect.NewOSRunner()

	// Resolve GitHub token only when release notes or GitHub-backed providers may use it.
	githubToken := ""
	if !listManagers && (cfg.FetchNotes || needsGitHubAPI(only, exclude)) {
		githubToken = resolveGitHubToken(runner)
	}

	httpClient := provider.NewHTTPClient(githubToken)
	allProviders := provider.DefaultProviders(runner, httpClient)
	if execPath, epErr := os.Executable(); epErr == nil && execPath != "" {
		allProviders = append([]core.Provider{provider.NewSelfProvider(runner, httpClient, version, execPath)}, allProviders...)
	}
	providers := provider.FilterProviders(allProviders, only, exclude)

	if listManagers {
		runListManagers(providers, cfg.Concurrency, jsonOut)
		return
	}

	checkOpts := core.CheckOptions{
		GreedyCasks:    cfg.GreedyCasks,
		SkipBrewUpdate: !cfg.BrewUpdate,
	}
	notesFetcher := notes.NewFetcher(httpClient, githubToken)

	if checkOnly || jsonOut {
		runCheckOnly(providers, checkOpts, cfg.Pin, cfg.Concurrency, cfg.FetchNotes, notesFetcher, jsonOut)
		return
	}

	installStatus := selfinstall.Check()

	displayVersion := version
	if displayVersion != "" && displayVersion != "dev" && !strings.HasPrefix(displayVersion, "v") {
		displayVersion = "v" + displayVersion
	}

	model := tui.NewModel(tui.Options{
		Providers:     providers,
		Runner:        runner,
		NotesFetcher:  notesFetcher,
		HistoryStore:  histStore,
		InstallStatus: &installStatus,
		CheckOpts:     checkOpts,
		Pinned:        cfg.Pin,
		DryRun:        dryRun,
		FetchNotes:    cfg.FetchNotes,
		Concurrency:   cfg.Concurrency,
		Version:       displayVersion,
	})

	prog := tea.NewProgram(model, tea.WithAltScreen())
	if _, err := prog.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "mac-upgrader error: %v\n", err)
		os.Exit(1)
	}
}

// resolveEffectiveExcludes lets explicit CLI --only override config.toml exclude,
// while still honoring an explicit CLI --exclude flag.
func resolveEffectiveExcludes(only, cfgExclude, cliExclude []string) []string {
	if len(only) > 0 {
		return cliExclude
	}
	out := make([]string, 0, len(cfgExclude)+len(cliExclude))
	out = append(out, cfgExclude...)
	out = append(out, cliExclude...)
	return out
}

func needsGitHubAPI(only, exclude []string) bool {
	if len(only) > 0 {
		for _, id := range only {
			switch strings.ToLower(id) {
			case "bun", "gh", "mac-upgrader":
				return true
			}
		}
		return false
	}
	excluded := make(map[string]bool, len(exclude))
	for _, id := range exclude {
		excluded[strings.ToLower(id)] = true
	}
	return !excluded["bun"] || !excluded["gh"] || !excluded["mac-upgrader"]
}

func runSelfUpdate(dryRun bool) error {
	runner := detect.NewOSRunner()
	execPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	githubToken := resolveGitHubToken(runner)
	client := provider.NewHTTPClient(githubToken)
	client.Timeout = 2 * time.Minute

	updater := selfupdate.NewUpdater(client, runner)
	if ok, reason := updater.CanSelfUpdate(execPath, version); !ok {
		return fmt.Errorf("%s", reason)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	info, err := updater.Check(ctx, version)
	if err != nil {
		return err
	}
	if !info.HasUpdate {
		fmt.Printf("mac-upgrader v%s is already up to date.\n", info.CurrentVersion)
		return nil
	}
	if err := selfupdate.ValidateRelease(info); err != nil {
		return err
	}
	if dryRun {
		fmt.Printf("[dry-run] would update mac-upgrader v%s → v%s from %s\n", info.CurrentVersion, info.LatestVersion, info.AssetURL)
		return nil
	}
	return updater.Apply(ctx, info, execPath, func(format string, args ...any) {
		fmt.Printf(format+"\n", args...)
	})
}

func runListManagers(providers []core.Provider, concurrency int, jsonOut bool) {
	statuses := provider.DetectAll(context.Background(), providers, concurrency)
	if jsonOut {
		type row struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Category    string `json:"category"`
			Available   bool   `json:"available"`
			Version     string `json:"version,omitempty"`
			BinaryPath  string `json:"binary_path,omitempty"`
			BrewManaged bool   `json:"brew_managed,omitempty"`
			NeedsSudo   bool   `json:"needs_sudo,omitempty"`
			Note        string `json:"note,omitempty"`
		}
		out := make([]row, 0, len(statuses))
		for _, s := range statuses {
			out = append(out, row{
				ID:          s.Provider.ID(),
				Name:        s.Provider.Name(),
				Category:    string(s.Provider.Category()),
				Available:   s.Detection.Available,
				Version:     s.Detection.Version,
				BinaryPath:  s.Detection.BinaryPath,
				BrewManaged: s.Detection.BrewManaged,
				NeedsSudo:   s.Detection.NeedsSudo,
				Note:        s.Detection.Note,
			})
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
		return
	}

	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tCATEGORY\tSTATUS\tVERSION\tNOTE")
	for _, s := range statuses {
		status := "missing"
		if s.Detection.Available {
			status = "installed"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			s.Provider.ID(),
			s.Provider.Name(),
			s.Provider.Category(),
			status,
			s.Detection.Version,
			s.Detection.Note,
		)
	}
	_ = tw.Flush()
}

func runCheckOnly(
	providers []core.Provider,
	opts core.CheckOptions,
	pins []string,
	concurrency int,
	fetchNotes bool,
	fetcher *notes.Fetcher,
	jsonOut bool,
) {
	ctx := context.Background()
	statuses := provider.DetectAll(ctx, providers, concurrency)
	var available []core.Provider
	for _, s := range statuses {
		if s.Detection.Available {
			available = append(available, s.Provider)
		}
	}

	results := provider.CheckAll(ctx, available, opts, concurrency, nil)
	for i := range results {
		results[i].Updates = provider.FilterPinnedUpdates(results[i].Updates, pins)
		sort.Slice(results[i].Updates, func(a, b int) bool {
			return strings.ToLower(results[i].Updates[a].Name) < strings.ToLower(results[i].Updates[b].Name)
		})
	}

	if fetchNotes && fetcher != nil {
		var wg sync.WaitGroup
		sem := make(chan struct{}, max(1, concurrency))
		for i := range results {
			for j := range results[i].Updates {
				if results[i].Updates[j].Bump != core.BumpMajor {
					continue
				}
				wg.Add(1)
				go func(ri, uj int) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					noteCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
					defer cancel()
					results[ri].Updates[uj].Notes = fetcher.Fetch(noteCtx, results[ri].Updates[uj])
				}(i, j)
			}
		}
		wg.Wait()
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(results)
		return
	}

	var rows []core.Update
	failed := 0
	seenWarn := make(map[string]bool)
	for _, r := range results {
		if r.Warning != "" && !seenWarn[r.Warning] {
			seenWarn[r.Warning] = true
			fmt.Fprintf(os.Stderr, "warning: %s\n", r.Warning)
		}
		if r.Error != "" {
			failed++
			fmt.Fprintf(os.Stderr, "warning: %s check failed: %s\n", r.ProviderName, r.Error)
			continue
		}
		rows = append(rows, r.Updates...)
	}

	if len(rows) == 0 {
		if failed > 0 {
			fmt.Fprintf(os.Stderr, "No updates found (%d manager check(s) failed).\n", failed)
			if failed == len(results) {
				os.Exit(1)
			}
			return
		}
		fmt.Println("Everything is up to date.")
		return
	}

	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "MANAGER\tPACKAGE\tCURRENT\tLATEST\tBUMP\tNOTE")
	for _, u := range rows {
		note := ""
		if u.Notes != nil && u.Notes.HasBreaking && len(u.Notes.Breaking) > 0 {
			note = "BREAKING: " + u.Notes.Breaking[0]
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			u.ProviderID, u.Name, u.CurrentVersion, u.LatestVersion, strings.ToUpper(string(u.Bump)), note)
	}
	_ = tw.Flush()
	fmt.Printf("\nFound %d available update(s).\n", len(rows))
}

func printHistory(store *history.Store) error {
	entries, err := store.ReadRecent(30)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Println("No upgrade history recorded yet.")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "TIMESTAMP\tMANAGER\tPACKAGE\tVERSION\tSTATUS")
	for _, e := range entries {
		status := "ok"
		if !e.Success {
			status = "failed"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s -> %s\t%s\n",
			e.Timestamp.Local().Format("2006-01-02 15:04"),
			e.ProviderID,
			e.Package,
			e.CurrentVersion,
			e.LatestVersion,
			status,
		)
	}
	return tw.Flush()
}

func resolveGitHubToken(runner detect.Runner) string {
	for _, key := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if v := strings.TrimSpace(runner.Env(key)); v != "" {
			return v
		}
	}
	if _, err := runner.LookPath("gh"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if res, err := runner.Run(ctx, "gh", "auth", "token"); err == nil {
			return detect.FirstLine(res.Stdout)
		}
	}
	return ""
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
