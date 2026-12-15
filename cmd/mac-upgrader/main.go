package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/miskith/mac-upgrader/internal/config"
	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/history"
	"github.com/miskith/mac-upgrader/internal/notes"
	"github.com/miskith/mac-upgrader/internal/provider"
	"github.com/miskith/mac-upgrader/internal/selfinstall"
	"github.com/miskith/mac-upgrader/internal/tui"
)

var (
	version = "0.1.0"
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
		showHistory     bool
		listManagers    bool
		installGlobal   bool
		uninstallGlobal bool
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
	flag.BoolVar(&showHistory, "history", false, "Display recent upgrade history and exit")
	flag.BoolVar(&listManagers, "list-managers", false, "List all supported package managers and detection status")
	flag.BoolVar(&installGlobal, "install-global", false, "Install global `mac-updater` command (symlink on PATH or shell alias) and exit")
	flag.BoolVar(&uninstallGlobal, "uninstall-global", false, "Remove previously installed global command/alias and exit")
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
	if noNotes {
		cfg.FetchNotes = false
	}
	if concurrencyFlag > 0 {
		cfg.Concurrency = concurrencyFlag
	}

	only := splitCSV(onlyFlag)
	exclude := append([]string{}, cfg.Exclude...)
	exclude = append(exclude, splitCSV(excludeFlag)...)

	runner := detect.NewOSRunner()
	httpClient := provider.DefaultHTTPClient()
	allProviders := provider.DefaultProviders(runner, httpClient)
	providers := provider.FilterProviders(allProviders, only, exclude)

	if listManagers {
		runListManagers(providers, cfg.Concurrency, jsonOut)
		return
	}

	checkOpts := core.CheckOptions{GreedyCasks: cfg.GreedyCasks}
	githubToken := resolveGitHubToken(runner)
	notesFetcher := notes.NewFetcher(httpClient, githubToken)

	if checkOnly || jsonOut {
		runCheckOnly(providers, checkOpts, cfg.Pin, cfg.Concurrency, cfg.FetchNotes, notesFetcher, jsonOut)
		return
	}

	installStatus := selfinstall.Check()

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
		Version:       "v" + strings.TrimPrefix(version, "v"),
	})

	prog := tea.NewProgram(model, tea.WithAltScreen())
	if _, err := prog.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "mac-upgrader error: %v\n", err)
		os.Exit(1)
	}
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
			if s.Provider.ID() == "flutter" && s.Detection.BrewManaged {
				continue
			}
			available = append(available, s.Provider)
		}
	}

	results := provider.CheckAll(ctx, available, opts, concurrency, nil)
	for i := range results {
		results[i].Updates = provider.FilterPinnedUpdates(results[i].Updates, pins)
		if fetchNotes && fetcher != nil {
			for j := range results[i].Updates {
				if results[i].Updates[j].Bump == core.BumpMajor {
					results[i].Updates[j].Notes = fetcher.Fetch(ctx, results[i].Updates[j])
				}
			}
		}
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(results)
		return
	}

	total := 0
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "MANAGER\tPACKAGE\tCURRENT\tLATEST\tBUMP\tNOTE")
	for _, r := range results {
		if r.Error != "" {
			fmt.Fprintf(os.Stderr, "warning: %s check failed: %s\n", r.ProviderName, r.Error)
			continue
		}
		for _, u := range r.Updates {
			total++
			note := ""
			if u.Notes != nil && u.Notes.HasBreaking && len(u.Notes.Breaking) > 0 {
				note = "BREAKING: " + u.Notes.Breaking[0]
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
				u.ProviderID, u.Name, u.CurrentVersion, u.LatestVersion, strings.ToUpper(string(u.Bump)), note)
		}
	}
	_ = tw.Flush()
	if total == 0 {
		fmt.Println("Everything is up to date.")
	} else {
		fmt.Printf("\nFound %d available update(s).\n", total)
	}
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
	// Optional fallback to authenticated gh CLI if installed.
	if _, err := runner.LookPath("gh"); err == nil {
		if res, err := runner.Run(context.Background(), "gh", "auth", "token"); err == nil {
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
