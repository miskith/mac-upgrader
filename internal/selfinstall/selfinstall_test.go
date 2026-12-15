package selfinstall

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckAndInstallSymlink(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	localBin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(localBin, 0o755); err != nil {
		t.Fatal(err)
	}
	execPath := filepath.Join(tmp, "bin", "mac-upgrader")
	if err := os.MkdirAll(filepath.Dir(execPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(execPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := Config{
		ExecPath: execPath,
		HomeDir:  home,
		PathEnv:  localBin + ":/usr/bin",
		ShellEnv: "/bin/zsh",
		StateDir: filepath.Join(tmp, "state"),
		LookPath: func(name string) (string, error) {
			p := filepath.Join(localBin, name)
			if _, err := os.Stat(p); err == nil {
				return p, nil
			}
			return "", errors.New("not found")
		},
		TempDir: "/some/other/tmp",
	}

	st := CheckWithConfig(cfg)
	if !st.ShouldPrompt() {
		t.Fatalf("expected ShouldPrompt=true, got %+v", st)
	}
	if st.SuggestedName != PrimaryCommandName || st.Method != MethodSymlink {
		t.Fatalf("unexpected plan: %+v", st)
	}
	if st.TargetPath != filepath.Join(localBin, PrimaryCommandName) {
		t.Fatalf("expected symlink in ~/.local/bin, got %s", st.TargetPath)
	}

	if _, err := Install(st); err != nil {
		t.Fatalf("Install failed: %v", err)
	}

	after := CheckWithConfig(cfg)
	if !after.Installed || after.InstalledCommand != PrimaryCommandName || after.ShouldPrompt() {
		t.Fatalf("expected Installed=true after Install, got %+v", after)
	}

	if _, err := UninstallWithConfig(cfg); err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	afterUninstall := CheckWithConfig(cfg)
	if afterUninstall.Installed {
		t.Fatalf("expected Installed=false after Uninstall, got %+v", afterUninstall)
	}
}

func TestCollisionDisablesAutoInstall(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	localBin := filepath.Join(home, ".local", "bin")
	_ = os.MkdirAll(localBin, 0o755)
	execPath := filepath.Join(tmp, "mac-upgrader")
	_ = os.WriteFile(execPath, []byte("x"), 0o755)
	otherBin := filepath.Join(tmp, "other-upgrader")
	_ = os.WriteFile(otherBin, []byte("y"), 0o755)

	cfg := Config{
		ExecPath: execPath,
		HomeDir:  home,
		PathEnv:  localBin,
		ShellEnv: "/bin/zsh",
		StateDir: filepath.Join(tmp, "state"),
		LookPath: func(name string) (string, error) {
			if name == PrimaryCommandName {
				return otherBin, nil
			}
			return "", errors.New("not found")
		},
		TempDir: "/nonexistent/tmp",
	}

	st := CheckWithConfig(cfg)
	if st.SuggestedName != "" || st.ShouldPrompt() {
		t.Fatalf("expected empty SuggestedName and ShouldPrompt=false on collision, got %+v", st)
	}
	if !strings.Contains(st.CollisionNote, otherBin) {
		t.Fatalf("expected collision note referencing %s, got %q", otherBin, st.CollisionNote)
	}
}

func TestAliasFallbackAndDismiss(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	_ = os.MkdirAll(home, 0o755)
	execPath := filepath.Join(tmp, "mac-upgrader")
	_ = os.WriteFile(execPath, []byte("x"), 0o755)

	cfg := Config{
		ExecPath: execPath,
		HomeDir:  home,
		PathEnv:  "/nonexistent/readonly/bin",
		ShellEnv: "/bin/zsh",
		StateDir: filepath.Join(tmp, "state"),
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
		TempDir:  "/nonexistent/tmp",
	}

	st := CheckWithConfig(cfg)
	if st.Method != MethodAlias || st.TargetPath != filepath.Join(home, ".zshrc") {
		t.Fatalf("expected zshrc alias fallback, got %+v", st)
	}

	if _, err := Install(st); err != nil {
		t.Fatalf("alias Install failed: %v", err)
	}
	after := CheckWithConfig(cfg)
	if !after.Installed {
		t.Fatalf("expected alias to be detected as Installed")
	}

	if _, err := UninstallWithConfig(cfg); err != nil {
		t.Fatalf("alias Uninstall failed: %v", err)
	}
	if err := DismissWithConfig(cfg); err != nil {
		t.Fatalf("Dismiss failed: %v", err)
	}
	dismissed := CheckWithConfig(cfg)
	if dismissed.ShouldPrompt() || !dismissed.Dismissed {
		t.Fatalf("expected Dismissed=true and ShouldPrompt=false, got %+v", dismissed)
	}
}

func TestAliasWithApostropheInPathAndEmptyHomeGuard(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	_ = os.MkdirAll(home, 0o755)
	execDir := filepath.Join(tmp, "David's Tools")
	_ = os.MkdirAll(execDir, 0o755)
	execPath := filepath.Join(execDir, "mac-upgrader")
	_ = os.WriteFile(execPath, []byte("x"), 0o755)

	cfg := Config{
		ExecPath: execPath,
		HomeDir:  home,
		PathEnv:  "/nonexistent/readonly",
		ShellEnv: "/bin/zsh",
		StateDir: filepath.Join(tmp, "state"),
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
		TempDir:  "/nonexistent/tmp",
	}

	st := CheckWithConfig(cfg)
	if _, err := Install(st); err != nil {
		t.Fatalf("Install with apostrophe path failed: %v", err)
	}
	if after := CheckWithConfig(cfg); !after.Installed {
		t.Fatalf("expected apostrophe alias to be detected as Installed")
	}
	if _, err := UninstallWithConfig(cfg); err != nil {
		t.Fatalf("Uninstall with apostrophe path failed: %v", err)
	}

	// Empty HomeDir must not fall back to relative ".zshrc".
	emptyHomeCfg := cfg
	emptyHomeCfg.HomeDir = ""
	emptySt := CheckWithConfig(emptyHomeCfg)
	if emptySt.TargetPath != "" || emptySt.ShouldPrompt() {
		t.Fatalf("expected empty TargetPath and ShouldPrompt=false when HomeDir is empty, got %+v", emptySt)
	}
}
