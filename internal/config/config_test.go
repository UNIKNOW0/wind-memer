package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fosio/memer/internal/paths"
)

func TestLoadMissingUsesDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)

	cfg, err := Load(filepath.Join(t.TempDir(), "config.toml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.AutoAdvance {
		t.Error("auto_advance default should be true")
	}
	if cfg.Hotkey != DefaultHotkey {
		t.Errorf("hotkey = %q, want %q", cfg.Hotkey, DefaultHotkey)
	}
	want := filepath.Join(home, "Pictures", "memes")
	if len(cfg.WorkDirs) != 1 || cfg.WorkDirs[0] != want {
		t.Errorf("work_dirs = %q, want [%q]", cfg.WorkDirs, want)
	}
}

func TestLoadEmptyWorkDirsUsesDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("auto_advance = false\nwork_dirs = []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AutoAdvance {
		t.Error("auto_advance from file should be false")
	}
	if len(cfg.WorkDirs) != 1 {
		t.Fatalf("work_dirs = %q, want default root", cfg.WorkDirs)
	}
	if cfg.Hotkey != DefaultHotkey {
		t.Errorf("hotkey = %q, want default", cfg.Hotkey)
	}
}

func TestSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.toml")
	cfg := &Config{
		WorkDirs:    []string{`C:\memes`, `D:\gifs`},
		AutoAdvance: false,
		Hotkey:      "Ctrl+Alt+K",
	}
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got.WorkDirs) != 2 || got.WorkDirs[0] != `C:\memes` || got.WorkDirs[1] != `D:\gifs` {
		t.Errorf("work_dirs = %q", got.WorkDirs)
	}
	if got.AutoAdvance {
		t.Error("auto_advance should stay false")
	}
	if got.Hotkey != "Ctrl+Alt+K" {
		t.Errorf("hotkey = %q, want Ctrl+Alt+K", got.Hotkey)
	}
}

func TestSameDirCaseInsensitive(t *testing.T) {
	cases := []struct {
		a, b string
		same bool
	}{
		{`C:\Memes`, `c:\memes`, true},
		{`C:\Memes\`, `C:\memes`, true},
		{`C:\Memes`, `C:\memes\sub`, false},
		{`C:\a\..\b`, `C:\b`, true},
	}
	for _, c := range cases {
		if got := SameDir(c.a, c.b); got != c.same {
			t.Errorf("SameDir(%q, %q) = %v, want %v", c.a, c.b, got, c.same)
		}
	}
}

func TestAddRemoveWorkDir(t *testing.T) {
	dirs := []string{`C:\Memes`}
	if d, ok := AddWorkDir(dirs, `c:\memes`); ok || len(d) != 1 {
		t.Errorf("duplicate add should be a no-op: %q", d)
	}
	dirs, ok := AddWorkDir(dirs, `D:\Gifs`)
	if !ok || len(dirs) != 2 {
		t.Fatalf("add failed: %q", dirs)
	}
	dirs = RemoveWorkDir(dirs, `d:\gifs\`)
	if len(dirs) != 1 || dirs[0] != `C:\Memes` {
		t.Errorf("remove failed: %q", dirs)
	}
	if !ContainsDir(dirs, `c:\memes`) {
		t.Error("ContainsDir should be case-insensitive")
	}
}

func TestDefaultWorkDirIsPicturesMemes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	want := filepath.Join(home, "Pictures", "memes")
	if got := paths.DefaultWorkDir(); got != want {
		t.Errorf("DefaultWorkDir = %q, want %q", got, want)
	}
}
