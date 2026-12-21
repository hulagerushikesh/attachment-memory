// Package config holds the user's settings and the location of the store.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Version is the product version.
const Version = "0.3.6"

// Config is everything a user can change.
type Config struct {
	ExpireDays   int      `json:"expire_days"`   // delete notes unused for this many days
	MaxMB        int      `json:"max_mb"`        // cap on the size of the store
	Refresh      bool     `json:"refresh"`       // ask for outcome updates during long sessions
	RefreshEvery int      `json:"refresh_every"` // replies between outcome requests
	IndexLines   int      `json:"index_lines"`   // lines in the list given to the assistant
	Links        bool     `json:"links"`         // treat web addresses the user types as attachments
	Paused       bool     `json:"paused"`        // capture nothing while true
	Exclude      []string `json:"exclude"`       // folders that must leave no trace
	// DecisionsFile lists the project folders that asked for a DECISIONS.md,
	// kept up to date in the folder itself. Off unless the user turns it on.
	DecisionsFile []string `json:"decisions_file,omitempty"`
}

// Default returns the settings a new install starts with.
func Default() Config {
	return Config{
		ExpireDays:   90,
		MaxMB:        20,
		Refresh:      false,
		RefreshEvery: 8,
		IndexLines:   15,
		Links:        true,
	}
}

// Home is the folder holding the store. AM_HOME overrides it, for tests.
func Home() string {
	if dir := os.Getenv("AM_HOME"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".attachment-memory"
	}
	return filepath.Join(home, ".attachment-memory")
}

// StorePath is the one file that holds every note.
func StorePath() string { return filepath.Join(Home(), "notes.db") }

func path() string { return filepath.Join(Home(), "config.json") }

// Load reads the settings, falling back to defaults for anything missing.
func Load() Config {
	cfg := Default()
	data, err := os.ReadFile(path())
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	if cfg.ExpireDays <= 0 {
		cfg.ExpireDays = 90
	}
	if cfg.MaxMB <= 0 {
		cfg.MaxMB = 20
	}
	if cfg.RefreshEvery <= 0 {
		cfg.RefreshEvery = 8
	}
	if cfg.IndexLines <= 0 {
		cfg.IndexLines = 15
	}
	return cfg
}

// Save writes the settings.
func Save(cfg Config) error {
	if err := os.MkdirAll(Home(), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path(), append(data, '\n'), 0o600)
}

// Excluded reports whether a folder, or a folder above it, is excluded.
func (c Config) Excluded(folder string) bool {
	for _, ex := range c.Exclude {
		if Within(folder, ex) {
			return true
		}
	}
	return false
}

// WantsDecisionsFile reports whether a project folder asked for DECISIONS.md.
func (c Config) WantsDecisionsFile(folder string) bool {
	for _, f := range c.DecisionsFile {
		if filepath.Clean(f) == filepath.Clean(folder) {
			return true
		}
	}
	return false
}

// SetDecisionsFile turns DECISIONS.md on or off for a project folder.
func (c *Config) SetDecisionsFile(folder string, on bool) {
	kept := c.DecisionsFile[:0]
	for _, f := range c.DecisionsFile {
		if filepath.Clean(f) != filepath.Clean(folder) {
			kept = append(kept, f)
		}
	}
	if on {
		kept = append(kept, filepath.Clean(folder))
	}
	c.DecisionsFile = kept
}

// Within reports whether child is parent or lies inside it.
func Within(child, parent string) bool {
	child, parent = filepath.Clean(child), filepath.Clean(parent)
	if child == parent {
		return true
	}
	return strings.HasPrefix(child, parent+string(filepath.Separator))
}

// ProjectFolder is the folder a note is filed under: the top of the git
// project that contains dir, or dir itself when it is not in a git project.
func ProjectFolder(dir string) string {
	if dir == "" {
		return ""
	}
	dir = filepath.Clean(dir)
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	home, _ := os.UserHomeDir()
	for cur := dir; ; {
		if cur == home {
			break // never treat the whole home folder as one project
		}
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return dir
}
