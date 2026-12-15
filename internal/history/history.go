package history

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/miskith/mac-upgrader/internal/core"
)

// Entry represents a single persisted upgrade event.
type Entry struct {
	Timestamp      time.Time `json:"timestamp"`
	ProviderID     string    `json:"provider_id"`
	ProviderName   string    `json:"provider_name"`
	Package        string    `json:"package"`
	CurrentVersion string    `json:"current_version"`
	LatestVersion  string    `json:"latest_version"`
	Bump           string    `json:"bump"`
	Success        bool      `json:"success"`
	DryRun         bool      `json:"dry_run,omitempty"`
	Command        string    `json:"command"`
	Error          string    `json:"error,omitempty"`
	DurationMs     int64     `json:"duration_ms"`
}

// Store persists upgrade history entries as newline-delimited JSON.
type Store struct {
	Path string
}

// DefaultPath returns ~/.local/state/mac-upgrader/history.jsonl (respecting XDG_STATE_HOME).
func DefaultPath() string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); xdg != "" {
		return filepath.Join(xdg, "mac-upgrader", "history.jsonl")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "state", "mac-upgrader", "history.jsonl")
}

// NewStore creates a Store backed by path.
func NewStore(path string) *Store {
	return &Store{Path: path}
}

// Record converts an UpgradeResult into a history Entry and appends it to disk.
func (s *Store) Record(res core.UpgradeResult) error {
	if s == nil || s.Path == "" || res.DryRun {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return err
	}
	entry := Entry{
		Timestamp:      time.Now().UTC(),
		ProviderID:     res.Update.ProviderID,
		ProviderName:   res.Update.ProviderName,
		Package:        res.Update.Name,
		CurrentVersion: res.Update.CurrentVersion,
		LatestVersion:  res.Update.LatestVersion,
		Bump:           string(res.Update.Bump),
		Success:        res.Success,
		Command:        res.Command,
		Error:          res.Error,
		DurationMs:     res.Duration.Milliseconds(),
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}

	f, err := os.OpenFile(s.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = f.Write(append(line, '\n'))
	return err
}

// ReadRecent returns up to limit most recent entries (newest first).
func (s *Store) ReadRecent(limit int) ([]Entry, error) {
	if s == nil || s.Path == "" {
		return nil, nil
	}
	f, err := os.Open(s.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var all []Entry
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var e Entry
		if json.Unmarshal([]byte(line), &e) == nil {
			all = append(all, e)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	// Reverse so newest comes first.
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}
