package backend

import (
	"strings"

	"github.com/fosio/memer/internal/config"
)

// Settings returns a copy of the current config.
func (b *Backend) Settings() config.Config {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := *b.cfg
	c.WorkDirs = append([]string(nil), b.cfg.WorkDirs...)
	return c
}

// SaveSettings stores UI settings in config.toml and in memory.
// Work dirs (media roots) are kept as they are; roots change only via Add/Remove.
// Returns the normalized config that was saved.
func (b *Backend) SaveSettings(s config.Config) (config.Config, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	cfg := *b.cfg
	cfg.WorkDirs = append([]string(nil), b.cfg.WorkDirs...)
	cfg.AutoAdvance = s.AutoAdvance
	cfg.Hotkey = strings.TrimSpace(s.Hotkey)
	cfg.ThemeID = strings.TrimSpace(s.ThemeID)
	cfg.TextColor = strings.TrimSpace(s.TextColor)
	cfg.BgColor = strings.TrimSpace(s.BgColor)
	cfg.Font = strings.TrimSpace(s.Font)
	cfg.Columns = s.Columns
	cfg.RatingFirst = s.RatingFirst
	cfg.Sort = s.Sort
	cfg.SortReverse = s.SortReverse

	if cfg.Columns < config.MinColumns || cfg.Columns > config.MaxColumns {
		cfg.Columns = config.DefaultColumns
	}
	if cfg.Sort < 0 || cfg.Sort > 3 {
		cfg.Sort = 0
	}
	if cfg.Hotkey == "" {
		cfg.Hotkey = config.DefaultHotkey
	}

	if err := config.Save(b.cfgPath, &cfg); err != nil {
		return cfg, err
	}
	b.cfg = &cfg
	return cfg, nil
}
