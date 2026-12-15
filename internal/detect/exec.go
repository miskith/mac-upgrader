package detect

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// CmdResult holds the captured output and exit status of an executed command.
type CmdResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Runner abstracts OS process execution and filesystem lookups so providers
// can be cleanly unit-tested without invoking real package managers.
type Runner interface {
	LookPath(file string) (string, error)
	Run(ctx context.Context, name string, args ...string) (CmdResult, error)
	RunStream(ctx context.Context, onLine func(string), name string, args ...string) error
	EvalSymlinks(path string) (string, error)
	Env(key string) string
	ReadFile(path string) ([]byte, error)
}

// OSRunner is the production Runner backed by the local operating system.
type OSRunner struct{}

// NewOSRunner creates a default OSRunner.
func NewOSRunner() *OSRunner {
	return &OSRunner{}
}

func (r *OSRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

func (r *OSRunner) EvalSymlinks(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}

func (r *OSRunner) Env(key string) string {
	return os.Getenv(key)
}

func (r *OSRunner) ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func (r *OSRunner) Run(ctx context.Context, name string, args ...string) (CmdResult, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = nonInteractiveEnv()

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	res := CmdResult{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
		}
		return res, err
	}
	return res, nil
}

func (r *OSRunner) RunStream(ctx context.Context, onLine func(string), name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = nonInteractiveEnv()

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return err
	}

	if err := cmd.Start(); err != nil {
		return err
	}

	var mu sync.Mutex
	emit := func(line string) {
		if onLine == nil {
			return
		}
		mu.Lock()
		onLine(line)
		mu.Unlock()
	}

	var wg sync.WaitGroup
	scanPipe := func(pipe io.Reader) {
		defer wg.Done()
		scanner := bufio.NewScanner(pipe)
		buf := make([]byte, 0, 64*1024)
		scanner.Buffer(buf, 512*1024)
		for scanner.Scan() {
			emit(scanner.Text())
		}
	}

	wg.Add(2)
	go scanPipe(stdoutPipe)
	go scanPipe(stderrPipe)

	wg.Wait()
	return cmd.Wait()
}

func nonInteractiveEnv() []string {
	env := os.Environ()
	env = append(env,
		"HOMEBREW_NO_ENV_HINTS=1",
		"CI=false",
	)
	return env
}

// IsBrewManaged returns true when a binary path (or its symlink target)
// resides inside a Homebrew installation directory.
func IsBrewManaged(runner Runner, binPath string) bool {
	if binPath == "" {
		return false
	}

	candidates := []string{binPath}
	if resolved, err := runner.EvalSymlinks(binPath); err == nil && resolved != "" && resolved != binPath {
		candidates = append(candidates, resolved)
	}

	prefixes := []string{
		"/opt/homebrew/",
		"/usr/local/Cellar/",
		"/usr/local/Caskroom/",
		"/usr/local/Homebrew/",
	}
	if brewPrefix := strings.TrimSpace(runner.Env("HOMEBREW_PREFIX")); brewPrefix != "" {
		if !strings.HasSuffix(brewPrefix, "/") {
			brewPrefix += "/"
		}
		prefixes = append(prefixes, brewPrefix)
	}

	for _, c := range candidates {
		clean := filepath.Clean(c)
		for _, p := range prefixes {
			if strings.HasPrefix(clean, p) {
				return true
			}
		}
		if strings.Contains(clean, "/Cellar/") || strings.Contains(clean, "/Caskroom/") {
			return true
		}
	}
	return false
}

// FirstLine returns the first non-empty trimmed line of s.
func FirstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return line
		}
	}
	return ""
}
