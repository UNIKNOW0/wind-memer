// Package config — config.toml loading and saving (AGENT.md §1, §3, §9, §15).
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/fosio/memer/internal/paths"
)

// Config — app settings.
type Config struct {
	// WorkDirs — media roots to watch and index (§6.2, §15).
	WorkDirs []string `toml:"work_dirs"`
	// AutoAdvance — after a rating key the focus moves to the next card (§9).
	AutoAdvance bool `toml:"auto_advance"`
	// Hotkey — global show/hide hotkey, for example "Ctrl+Alt+M" (§12.5).
	Hotkey string `toml:"hotkey"`

	// Redesign UI settings.
	// ThemeID — preset theme id; empty means "follow the Windows theme".
	ThemeID string `toml:"theme"`
	// TextColor / BgColor — custom colors (#rrggbb); empty means "from theme".
	TextColor string `toml:"text_color"`
	BgColor   string `toml:"bg_color"`
	// Font — UI font family; empty means Unbounded.
	Font string `toml:"font"`
	// Columns — number of media cards in one row (1..32).
	Columns int `toml:"columns"`
	// RatingFirst — rating is the main sort key.
	RatingFirst bool `toml:"rating_first"`
	// Sort — secondary sort key (db.SecondaryKey: 0..3).
	Sort int `toml:"sort"`
	// SortReverse — reverse the secondary sort order (second click on the same sort item).
	SortReverse bool `toml:"sort_reverse"`
}

// DefaultHotkey is the global hotkey when config.toml has none.
const DefaultHotkey = "Ctrl+Alt+M"

// Media size limits (number of cards in one row).
const (
	DefaultColumns = 5
	MinColumns     = 1
	MaxColumns     = 32
)

// Default returns the default settings (no config.toml yet).
func Default() *Config {
	cfg := &Config{AutoAdvance: true, Hotkey: DefaultHotkey, Columns: DefaultColumns}
	if d := paths.DefaultWorkDir(); d != "" {
		cfg.WorkDirs = []string{d}
	}
	return cfg
}

// Load reads config.toml from path. Missing file gives defaults.
// Missing work_dirs or hotkey are filled with defaults (§3).
func Load(path string) (*Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	} else if err != nil {
		return nil, err
	}
	if err := toml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	if len(cfg.WorkDirs) == 0 {
		cfg.WorkDirs = Default().WorkDirs
	}
	if strings.TrimSpace(cfg.Hotkey) == "" {
		cfg.Hotkey = DefaultHotkey
	}
	if cfg.Columns < MinColumns || cfg.Columns > MaxColumns {
		cfg.Columns = DefaultColumns
	}
	if cfg.Sort < 0 || cfg.Sort > 3 {
		cfg.Sort = 0
	}
	return cfg, nil
}

// Save writes config.toml to path (all keys). The folder is created if missing.
func Save(path string, cfg *Config) error {
	data, err := toml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("config: marshal: %w", err)
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("config: mkdir: %w", err)
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("config: write: %w", err)
	}
	return nil
}

// DefaultPath — standard config.toml path.
func DefaultPath() string { return paths.ConfigPath() }

// SameDir reports whether two folder paths point to the same folder.
// On Windows this is case-insensitive and ignores trailing separators.
func SameDir(a, b string) bool {
	return strings.EqualFold(normDir(a), normDir(b))
}

// normDir cleans a path and removes a trailing separator (except for a root).
func normDir(p string) string {
	c := filepath.Clean(p)
	vol := filepath.VolumeName(c)
	if len(c) > len(vol)+1 || (len(c) == len(vol)+1 && !os.IsPathSeparator(c[len(c)-1])) {
		c = strings.TrimRight(c, `\/`)
	}
	return c
}

// ContainsDir reports whether dirs already has the folder (case-insensitive).
func ContainsDir(dirs []string, dir string) bool {
	for _, d := range dirs {
		if SameDir(d, dir) {
			return true
		}
	}
	return false
}

// AddWorkDir adds a folder to the list. Returns ok=false when it is already there.
func AddWorkDir(dirs []string, dir string) ([]string, bool) {
	dir = filepath.Clean(dir)
	if dir == "" || ContainsDir(dirs, dir) {
		return dirs, false
	}
	return append(dirs, dir), true
}

// RemoveWorkDir removes a folder from the list (case-insensitive match).
func RemoveWorkDir(dirs []string, dir string) []string {
	out := make([]string, 0, len(dirs))
	for _, d := range dirs {
		if !SameDir(d, dir) {
			out = append(out, d)
		}
	}
	return out
}
