package core

import (
	"context"
	"time"
)

// BumpType classifies the magnitude of a version upgrade.
type BumpType string

const (
	BumpUnknown BumpType = "unknown"
	BumpPatch   BumpType = "patch"
	BumpMinor   BumpType = "minor"
	BumpMajor   BumpType = "major"
)

// Category groups related package managers in the UI and listings.
type Category string

const (
	CategorySystem     Category = "System"
	CategoryPython     Category = "Python"
	CategoryJavaScript Category = "JavaScript"
	CategoryMobile     Category = "Mobile & Dart"
	CategoryLanguage   Category = "Languages"
	CategoryToolchain  Category = "Toolchains"
	CategoryCLI        Category = "CLI Plugins"
)

// Detection describes whether a package manager is present on the host system.
type Detection struct {
	Available   bool   `json:"available"`
	BinaryPath  string `json:"binary_path,omitempty"`
	Version     string `json:"version,omitempty"`
	BrewManaged bool   `json:"brew_managed,omitempty"`
	NeedsSudo   bool   `json:"needs_sudo,omitempty"`
	Note        string `json:"note,omitempty"`
}

// CheckOptions configures how providers scan for outdated packages.
type CheckOptions struct {
	GreedyCasks    bool
	SkipBrewUpdate bool
}

// ReleaseNotes holds fetched changelog and breaking-change metadata for an update.
type ReleaseNotes struct {
	Source      string    `json:"source,omitempty"`
	URL         string    `json:"url,omitempty"`
	Summary     []string  `json:"summary,omitempty"`
	Breaking    []string  `json:"breaking,omitempty"`
	HasBreaking bool      `json:"has_breaking"`
	FetchedAt   time.Time `json:"fetched_at,omitempty"`
	Error       string    `json:"error,omitempty"`
}

// Update represents a single outdated package or toolchain discovered by a provider.
type Update struct {
	ProviderID     string            `json:"provider_id"`
	ProviderName   string            `json:"provider_name"`
	Name           string            `json:"name"`
	TargetID       string            `json:"target_id,omitempty"`
	CurrentVersion string            `json:"current_version"`
	LatestVersion  string            `json:"latest_version"`
	SafeVersion    string            `json:"safe_version,omitempty"` // optional highest minor/patch within current major
	Bump           BumpType          `json:"bump"`
	NeedsSudo      bool              `json:"needs_sudo,omitempty"`
	Homepage       string            `json:"homepage,omitempty"`
	RepoURL        string            `json:"repo_url,omitempty"`
	Metadata       map[string]string `json:"metadata,omitempty"`
	Command        []string          `json:"command,omitempty"`
	SafeCommand    []string          `json:"safe_command,omitempty"`
	Notes          *ReleaseNotes     `json:"notes,omitempty"`
}

// HasSafeAlternative reports whether this major update also has a known minor/patch target.
func (u Update) HasSafeAlternative() bool {
	return u.Bump == BumpMajor &&
		u.SafeVersion != "" &&
		u.SafeVersion != u.CurrentVersion &&
		u.SafeVersion != u.LatestVersion &&
		len(u.SafeCommand) > 0
}

// Key uniquely identifies an update across providers.
func (u Update) Key() string {
	id := u.Name
	if u.TargetID != "" {
		id = u.TargetID
	}
	return u.ProviderID + ":" + id
}

// UpgradeResult records the outcome of upgrading a single Update item.
type UpgradeResult struct {
	Update   Update        `json:"update"`
	Success  bool          `json:"success"`
	DryRun   bool          `json:"dry_run,omitempty"`
	Command  string        `json:"command"`
	Output   string        `json:"output,omitempty"`
	Error    string        `json:"error,omitempty"`
	Duration time.Duration `json:"duration"`
}

// ProviderStatus pairs a provider with its detection result.
type ProviderStatus struct {
	Provider  Provider
	Detection Detection
}

// CheckResult holds the updates (or error/warning) produced by checking one provider.
type CheckResult struct {
	ProviderID   string        `json:"provider_id"`
	ProviderName string        `json:"provider_name"`
	Updates      []Update      `json:"updates"`
	Warning      string        `json:"warning,omitempty"`
	Error        string        `json:"error,omitempty"`
	Duration     time.Duration `json:"duration"`
}

// Provider defines the contract every package manager backend implements.
type Provider interface {
	ID() string
	Name() string
	Category() Category
	Detect(ctx context.Context) Detection
	CheckUpdates(ctx context.Context, opts CheckOptions) ([]Update, error)
	UpgradeCommand(upd Update) []string
}
