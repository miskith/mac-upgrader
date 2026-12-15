package selfinstall

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	PrimaryCommandName  = "mac-updater"
	FallbackCommandName = "mac-upgrader"
	aliasMarker         = "# added by mac-upgrader"
)

// Method describes how the global command will be (or is) installed.
type Method string

const (
	MethodSymlink Method = "symlink"
	MethodAlias   Method = "alias"
)

// Status describes the current global installation state and recommended install plan.
type Status struct {
	Installed        bool   // true if already reachable globally as mac-updater or mac-upgrader
	InstalledCommand string // command name already installed
	InstalledPath    string // symlink target or rc file path
	Dismissed        bool   // true if user chose "Don't ask again"
	IsTempBinary     bool   // true when running via `go run` temporary binary

	SuggestedName string // mac-updater unless colliding, then mac-upgrader
	CollisionNote string // non-empty if PrimaryCommandName belongs to another program
	Method        Method // MethodSymlink or MethodAlias
	TargetPath    string // symlink path or shell rc file path
	ExecPath      string // resolved absolute path to current binary
}

// Config allows overriding paths and environment in tests.
type Config struct {
	ExecPath string
	HomeDir  string
	PathEnv  string
	ShellEnv string
	StateDir string
	LookPath func(string) (string, error)
	TempDir  string
}

func defaultConfig() Config {
	execPath, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(execPath); err == nil {
		execPath = resolved
	}
	home, _ := os.UserHomeDir()
	stateRoot := strings.TrimSpace(os.Getenv("XDG_STATE_HOME"))
	if stateRoot == "" && home != "" {
		stateRoot = filepath.Join(home, ".local", "state")
	}
	stateDir := ""
	if stateRoot != "" {
		stateDir = filepath.Join(stateRoot, "mac-upgrader")
	}
	return Config{
		ExecPath: execPath,
		HomeDir:  home,
		PathEnv:  os.Getenv("PATH"),
		ShellEnv: os.Getenv("SHELL"),
		StateDir: stateDir,
		LookPath: exec.LookPath,
		TempDir:  os.TempDir(),
	}
}

// Check inspects the current environment using OS defaults.
func Check() Status {
	return CheckWithConfig(defaultConfig())
}

// CheckWithConfig inspects global install status using the provided Config.
func CheckWithConfig(cfg Config) Status {
	st := Status{
		ExecPath:      cfg.ExecPath,
		SuggestedName: PrimaryCommandName,
	}

	if cfg.ExecPath == "" || isTempExecutable(cfg.ExecPath, cfg.TempDir) {
		st.IsTempBinary = true
		return st
	}

	if cfg.StateDir != "" {
		if _, err := os.Stat(dismissFilePath(cfg.StateDir)); err == nil {
			st.Dismissed = true
		}
	}

	// Check if PrimaryCommandName or FallbackCommandName is already on PATH.
	primaryConflict := ""
	for _, cmdName := range []string{PrimaryCommandName, FallbackCommandName} {
		found, err := cfg.LookPath(cmdName)
		if err != nil || found == "" {
			continue
		}
		if sameExecutable(found, cfg.ExecPath) {
			st.Installed = true
			st.InstalledCommand = cmdName
			st.InstalledPath = found
			if info, statErr := os.Lstat(found); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
				st.Method = MethodSymlink
			}
			return st
		}
		if cmdName == PrimaryCommandName {
			primaryConflict = found
		}
	}

	// Check if already registered via shell alias in ~/.zshrc or ~/.bashrc.
	for _, rc := range candidateRCFiles(cfg.HomeDir, cfg.ShellEnv) {
		if cmdName, ok := findExistingAlias(rc, cfg.ExecPath); ok {
			st.Installed = true
			st.InstalledCommand = cmdName
			st.InstalledPath = rc
			st.Method = MethodAlias
			return st
		}
	}

	// Handle potential collision on primary command name.
	if primaryConflict != "" {
		st.CollisionNote = fmt.Sprintf("%s already exists at %s; offering %s instead", PrimaryCommandName, primaryConflict, FallbackCommandName)
		st.SuggestedName = FallbackCommandName
		if fallbackPath, err := cfg.LookPath(FallbackCommandName); err == nil && fallbackPath != "" && !sameExecutable(fallbackPath, cfg.ExecPath) {
			st.CollisionNote = fmt.Sprintf("both %s and %s already exist on PATH", PrimaryCommandName, FallbackCommandName)
			st.SuggestedName = ""
			return st
		}
	}

	// Choose best writable PATH directory for symlink; fall back to shell alias.
	if binDir := chooseWritablePathDir(cfg.PathEnv, cfg.HomeDir); binDir != "" {
		st.Method = MethodSymlink
		st.TargetPath = filepath.Join(binDir, st.SuggestedName)
	} else if rc := preferredRCFile(cfg.HomeDir, cfg.ShellEnv); rc != "" {
		st.Method = MethodAlias
		st.TargetPath = rc
	}

	return st
}

// ShouldPrompt returns true when the first-run interactive install prompt should be shown.
func (s Status) ShouldPrompt() bool {
	return !s.Installed && !s.Dismissed && !s.IsTempBinary && s.SuggestedName != "" && s.TargetPath != ""
}

// Install creates the global symlink (or shell alias fallback) described by st.
func Install(st Status) (string, error) {
	if st.IsTempBinary {
		return "", fmt.Errorf("cannot install temporary `go run` binary; build with `make build` first")
	}
	if st.Installed {
		return fmt.Sprintf("Already installed as %s (%s)", st.InstalledCommand, st.InstalledPath), nil
	}
	if st.SuggestedName == "" || st.TargetPath == "" {
		return "", fmt.Errorf("no safe global install target available (%s)", st.CollisionNote)
	}

	switch st.Method {
	case MethodSymlink:
		if err := os.MkdirAll(filepath.Dir(st.TargetPath), 0o755); err != nil {
			return "", fmt.Errorf("create target directory: %w", err)
		}
		if info, err := os.Lstat(st.TargetPath); err == nil {
			if info.Mode()&os.ModeSymlink != 0 && sameExecutable(st.TargetPath, st.ExecPath) {
				return fmt.Sprintf("Already linked at %s", st.TargetPath), nil
			}
			return "", fmt.Errorf("refusing to overwrite existing file at %s", st.TargetPath)
		}
		if err := os.Symlink(st.ExecPath, st.TargetPath); err != nil {
			return "", fmt.Errorf("create symlink %s: %w", st.TargetPath, err)
		}
		return fmt.Sprintf("Installed `%s` → %s (ready to use immediately)", st.SuggestedName, st.TargetPath), nil

	case MethodAlias:
		aliasLine := fmt.Sprintf("alias %s='%s' %s\n", st.SuggestedName, escapeSingleQuotes(st.ExecPath), aliasMarker)
		f, err := os.OpenFile(st.TargetPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return "", fmt.Errorf("update %s: %w", st.TargetPath, err)
		}
		defer f.Close()
		if _, err := f.WriteString("\n" + aliasLine); err != nil {
			return "", fmt.Errorf("write alias to %s: %w", st.TargetPath, err)
		}
		return fmt.Sprintf("Added alias `%s` to %s (restart shell or run `source %s`)", st.SuggestedName, st.TargetPath, st.TargetPath), nil

	default:
		return "", fmt.Errorf("unsupported install method: %s", st.Method)
	}
}

// Uninstall removes a previously installed symlink or shell alias pointing to this binary.
func Uninstall() (string, error) {
	return UninstallWithConfig(defaultConfig())
}

// UninstallWithConfig removes a global installation using the provided Config.
func UninstallWithConfig(cfg Config) (string, error) {
	st := CheckWithConfig(cfg)
	if !st.Installed {
		return "No global installation found.", nil
	}

	if st.Method == MethodSymlink {
		if err := os.Remove(st.InstalledPath); err != nil {
			return "", fmt.Errorf("remove symlink %s: %w", st.InstalledPath, err)
		}
		return fmt.Sprintf("Removed global symlink %s", st.InstalledPath), nil
	}
	if st.Method != MethodAlias {
		return "", fmt.Errorf("%s is not a mac-upgrader managed symlink or alias", st.InstalledPath)
	}

	info, err := os.Lstat(st.InstalledPath)
	perm := os.FileMode(0o644)
	if err == nil && info != nil {
		perm = info.Mode().Perm()
	}

	data, err := os.ReadFile(st.InstalledPath)
	if err != nil {
		return "", err
	}
	escaped := escapeSingleQuotes(cfg.ExecPath)
	var kept []string
	removed := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, aliasMarker) && (strings.Contains(line, escaped) || strings.Contains(line, cfg.ExecPath)) {
			removed = true
			continue
		}
		kept = append(kept, line)
	}
	if !removed {
		return "", fmt.Errorf("%s is not a mac-upgrader managed symlink or alias", st.InstalledPath)
	}
	if err := os.WriteFile(st.InstalledPath, []byte(strings.Join(kept, "\n")), perm); err != nil {
		return "", err
	}
	return fmt.Sprintf("Removed alias from %s", st.InstalledPath), nil
}

// Dismiss records that the user opted out of future first-run install prompts.
func Dismiss() error {
	return DismissWithConfig(defaultConfig())
}

// DismissWithConfig records dismissal in cfg.StateDir.
func DismissWithConfig(cfg Config) error {
	if cfg.StateDir == "" {
		return nil
	}
	if err := os.MkdirAll(cfg.StateDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(dismissFilePath(cfg.StateDir), []byte("dismissed\n"), 0o644)
}

func escapeSingleQuotes(s string) string {
	return strings.ReplaceAll(s, "'", `'\''`)
}

func dismissFilePath(stateDir string) string {
	return filepath.Join(stateDir, "install_prompt_dismissed")
}

func isTempExecutable(execPath, tempDir string) bool {
	clean := filepath.Clean(execPath)
	if strings.Contains(clean, string(filepath.Separator)+"go-build") {
		return true
	}
	if tempDir != "" {
		t := filepath.Clean(tempDir)
		if strings.HasPrefix(clean, t+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func sameExecutable(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ra, err1 := filepath.EvalSymlinks(a)
	if err1 != nil {
		ra = a
	}
	rb, err2 := filepath.EvalSymlinks(b)
	if err2 != nil {
		rb = b
	}
	return filepath.Clean(ra) == filepath.Clean(rb)
}

// chooseWritablePathDir selects the cleanest user-writable directory already in PATH.
// Prefers ~/.local/bin and ~/bin over Homebrew/system directories to avoid `brew doctor` warnings.
func chooseWritablePathDir(pathEnv, homeDir string) string {
	pathDirs := filepath.SplitList(pathEnv)
	inPath := make(map[string]bool, len(pathDirs))
	for _, d := range pathDirs {
		if d != "" {
			inPath[filepath.Clean(d)] = true
		}
	}

	preferred := []string{}
	if homeDir != "" {
		preferred = append(preferred,
			filepath.Join(homeDir, ".local", "bin"),
			filepath.Join(homeDir, "bin"),
		)
	}
	preferred = append(preferred,
		"/usr/local/bin",
		"/opt/homebrew/bin",
	)

	for _, dir := range preferred {
		clean := filepath.Clean(dir)
		if !inPath[clean] {
			continue
		}
		if isDirWritable(clean) {
			return clean
		}
	}
	return ""
}

func isDirWritable(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	tmp, err := os.CreateTemp(dir, ".mac-upgrader-probe-*")
	if err != nil {
		return false
	}
	name := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(name)
	return true
}

func preferredRCFile(homeDir, shellEnv string) string {
	if homeDir == "" {
		return ""
	}
	if strings.Contains(strings.ToLower(shellEnv), "bash") {
		return filepath.Join(homeDir, ".bashrc")
	}
	return filepath.Join(homeDir, ".zshrc")
}

func candidateRCFiles(homeDir, shellEnv string) []string {
	if homeDir == "" {
		return nil
	}
	primary := preferredRCFile(homeDir, shellEnv)
	files := []string{primary}
	for _, other := range []string{filepath.Join(homeDir, ".zshrc"), filepath.Join(homeDir, ".bashrc"), filepath.Join(homeDir, ".bash_profile")} {
		if other != primary {
			files = append(files, other)
		}
	}
	return files
}

func findExistingAlias(rcPath, execPath string) (string, bool) {
	data, err := os.ReadFile(rcPath)
	if err != nil {
		return "", false
	}
	escaped := escapeSingleQuotes(execPath)
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "alias ") {
			continue
		}
		for _, cmd := range []string{PrimaryCommandName, FallbackCommandName} {
			if strings.HasPrefix(trimmed, "alias "+cmd+"=") && (strings.Contains(trimmed, escaped) || strings.Contains(trimmed, execPath)) {
				return cmd, true
			}
		}
	}
	return "", false
}
