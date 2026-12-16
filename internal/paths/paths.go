// Package paths — Windows data paths for Memer (AGENT.md §3).
//
// Standard Windows locations:
//   - data:   %LOCALAPPDATA%\memer  (db, log)
//   - cache:  %LOCALAPPDATA%\memer  (thumbs)
//   - config: %APPDATA%\memer       (config.toml)
//
// Env overrides for tests and portable mode: MEMER_DATA_DIR, MEMER_CACHE_DIR,
// MEMER_CONFIG_DIR.
package paths

import (
	"os"
	"os/exec"
	"path/filepath"
)

func localAppData() string {
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		return v
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "AppData", "Local")
	}
	return "."
}

func homeDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return "."
}

// DataDir — data folder: memes.db and memer.log.
func DataDir() string {
	if v := os.Getenv("MEMER_DATA_DIR"); v != "" {
		return v
	}
	return filepath.Join(localAppData(), "memer")
}

// CacheDir — cache folder: thumbs/.
func CacheDir() string {
	if v := os.Getenv("MEMER_CACHE_DIR"); v != "" {
		return v
	}
	return filepath.Join(localAppData(), "memer")
}

// ConfigDir — config folder: config.toml.
func ConfigDir() string {
	if v := os.Getenv("MEMER_CONFIG_DIR"); v != "" {
		return v
	}
	if roaming := os.Getenv("APPDATA"); roaming != "" {
		return filepath.Join(roaming, "memer")
	}
	return filepath.Join(homeDir(), "AppData", "Roaming", "memer")
}

// DBPath — path to the SQLite database.
func DBPath() string { return filepath.Join(DataDir(), "memes.db") }

// ThumbsDir — preview cache (thumbs/<hash>.png).
func ThumbsDir() string { return filepath.Join(CacheDir(), "thumbs") }

// ConfigPath — path to config.toml.
func ConfigPath() string { return filepath.Join(ConfigDir(), "config.toml") }

// LogPath — path to the log file (AGENT.md §16).
func LogPath() string { return filepath.Join(DataDir(), "memer.log") }

// DefaultWorkDir — default media root: %USERPROFILE%\Pictures\memes.
func DefaultWorkDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, "Pictures", "memes")
}

// EnsureDirs creates the standard folders when missing.
func EnsureDirs() error {
	for _, d := range []string{DataDir(), ThumbsDir(), ConfigDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// ExeDir — folder of the running memer.exe.
func ExeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

// FindTool looks for a bundled tool (for example "ffmpeg.exe") next to
// memer.exe first, then on PATH (developer builds). Returns the name unchanged
// when nothing is found, so exec.Command gives a clear error.
func FindTool(name string) string {
	cand := filepath.Join(ExeDir(), name)
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return name
}
