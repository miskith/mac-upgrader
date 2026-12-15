package config

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds user preferences loaded from ~/.config/mac-upgrader/config.toml.
type Config struct {
	Exclude     []string
	Pin         []string
	GreedyCasks bool
	BrewUpdate  bool
	FetchNotes  bool
	Concurrency int
}

// Default returns sensible defaults when no config file is present.
func Default() Config {
	return Config{
		GreedyCasks: false,
		BrewUpdate:  true,
		FetchNotes:  true,
		Concurrency: 6,
	}
}

// DefaultPath resolves ~/.config/mac-upgrader/config.toml (respecting XDG_CONFIG_HOME).
func DefaultPath() string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "mac-upgrader", "config.toml")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "mac-upgrader", "config.toml")
}

// Load reads config from path; returns Default() if the file does not exist.
func Load(path string) (Config, error) {
	cfg := Default()
	if path == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	return Parse(string(data)), nil
}

// Parse parses a subset of TOML key-value configuration lines, including
// single-line and multiline string arrays.
func Parse(input string) Config {
	cfg := Default()
	scanner := bufio.NewScanner(strings.NewReader(input))

	var pendingKey string
	var pendingBuf strings.Builder

	apply := func(key, val string) {
		switch key {
		case "exclude":
			cfg.Exclude = parseStringArray(val)
		case "pin":
			cfg.Pin = parseStringArray(val)
		case "greedy_casks":
			if b, err := strconv.ParseBool(val); err == nil {
				cfg.GreedyCasks = b
			}
		case "brew_update":
			if b, err := strconv.ParseBool(val); err == nil {
				cfg.BrewUpdate = b
			}
		case "fetch_notes":
			if b, err := strconv.ParseBool(val); err == nil {
				cfg.FetchNotes = b
			}
		case "concurrency":
			if n, err := strconv.Atoi(val); err == nil && n > 0 && n <= 32 {
				cfg.Concurrency = n
			}
		}
	}

	for scanner.Scan() {
		line := stripComment(scanner.Text())
		if line == "" {
			continue
		}

		if pendingKey != "" {
			pendingBuf.WriteString(" ")
			pendingBuf.WriteString(line)
			if strings.Contains(line, "]") {
				apply(pendingKey, pendingBuf.String())
				pendingKey = ""
				pendingBuf.Reset()
			}
			continue
		}

		if strings.HasPrefix(line, "[") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])

		if strings.HasPrefix(val, "[") && !strings.Contains(val, "]") {
			pendingKey = key
			pendingBuf.Reset()
			pendingBuf.WriteString(val)
			continue
		}
		apply(key, val)
	}
	return cfg
}

func stripComment(line string) string {
	inQuote := false
	var quoteChar byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inQuote {
			if c == quoteChar {
				inQuote = false
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = true
			quoteChar = c
			continue
		}
		if c == '#' {
			return strings.TrimSpace(line[:i])
		}
	}
	return strings.TrimSpace(line)
}

func parseStringArray(raw string) []string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "[") || !strings.HasSuffix(raw, "]") {
		return nil
	}
	inner := strings.TrimSpace(raw[1 : len(raw)-1])
	if inner == "" {
		return nil
	}
	parts := strings.Split(inner, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		p = strings.Trim(p, `"'`)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
