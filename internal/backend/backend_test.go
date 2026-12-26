package backend

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fosio/memer/internal/config"
	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/thumbs"
)

// New test backend with a temporary DB, no scan, no watcher.
func testBackend(t *testing.T) *Backend {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	return &Backend{
		DB:      database,
		Thumbs:  thumbs.New(t.TempDir(), slog.New(slog.DiscardHandler)),
		Log:     slog.New(slog.DiscardHandler),
		cfg:     config.Default(),
		cfgPath: filepath.Join(t.TempDir(), "config.toml"),
	}
}

func TestRenameOnDisk(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "cat.png")
	if err := os.WriteFile(old, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := RenameOnDisk(old, "dog.png")
	if err != nil {
		t.Fatalf("RenameOnDisk: %v", err)
	}
	want := filepath.Join(dir, "dog.png")
	if got != want {
		t.Errorf("new path = %q, want %q", got, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Errorf("new file should exist: %v", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("old file should be gone, err=%v", err)
	}
}

func TestRenameOnDiskTargetExists(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "cat.png")
	other := filepath.Join(dir, "dog.png")
	for _, p := range []string{old, other} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := RenameOnDisk(old, "dog.png"); err == nil {
		t.Fatal("rename over an existing file should fail")
	}
	if _, err := os.Stat(old); err != nil {
		t.Errorf("old file should stay: %v", err)
	}
}

func TestRenameOnDiskCaseOnly(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "cat.png")
	if err := os.WriteFile(old, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := RenameOnDisk(old, "Cat.png")
	if err != nil {
		t.Fatalf("RenameOnDisk: %v", err)
	}
	want := filepath.Join(dir, "Cat.png")
	if got != want {
		t.Errorf("new path = %q, want %q", got, want)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "Cat.png" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("folder entries = %q, want [Cat.png]", names)
	}
}

func TestSaveSettingsRoundTrip(t *testing.T) {
	b := testBackend(t)
	s := b.Settings()
	s.ThemeID = "gray-light"
	s.TextColor = "#111111"
	s.BgColor = "#f8f9fa"
	s.Font = "Unbounded"
	s.Columns = 12
	s.RatingFirst = true
	s.Sort = 2
	s.Hotkey = "Ctrl+Alt+K"
	s.AutoAdvance = false

	saved, err := b.SaveSettings(s)
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if saved.Columns != 12 || saved.ThemeID != "gray-light" || saved.Hotkey != "Ctrl+Alt+K" {
		t.Errorf("saved settings = %+v", saved)
	}
	got := b.Settings()
	if got.Columns != 12 || got.Sort != 2 || !got.RatingFirst || got.AutoAdvance {
		t.Errorf("settings after save = %+v", got)
	}
	// WorkDirs must not be changed by SaveSettings.
	if len(got.WorkDirs) == 0 {
		t.Error("work dirs lost after SaveSettings")
	}
}

func TestSaveSettingsNormalizes(t *testing.T) {
	b := testBackend(t)
	s := b.Settings()
	s.Columns = 999
	s.Sort = 99
	s.Hotkey = "  "
	saved, err := b.SaveSettings(s)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Columns != config.DefaultColumns {
		t.Errorf("Columns = %d, want %d", saved.Columns, config.DefaultColumns)
	}
	if saved.Sort != 0 {
		t.Errorf("Sort = %d, want 0", saved.Sort)
	}
	if saved.Hotkey != config.DefaultHotkey {
		t.Errorf("Hotkey = %q, want default", saved.Hotkey)
	}
}

// ApplyEdit renames the file on disk and updates the DB row.
func TestApplyEditRenamesFile(t *testing.T) {
	b := testBackend(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "orig.png")
	if err := os.WriteFile(p, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := b.DB.CreateFile(db.File{FilePath: p, Filename: "orig.png", FileHash: strings.Repeat("a", 16), MediaType: db.MediaImage, FileSize: 4})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := b.ApplyEdit(id, "New name", "renamed.png", 8, []string{"tag1"})
	if err != nil {
		t.Fatalf("ApplyEdit: %v", err)
	}
	if fresh.Filename != "renamed.png" || fresh.Rating != 8 || fresh.DisplayName == nil || *fresh.DisplayName != "New name" {
		t.Errorf("fresh row = %+v", fresh)
	}
	if _, err := os.Stat(filepath.Join(dir, "renamed.png")); err != nil {
		t.Errorf("renamed file missing: %v", err)
	}
}

// RenameOnDiskUnique appends 1, 2, ... before the extension when the name is taken.
func TestRenameOnDiskUnique(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "cat.png")
	for _, p := range []string{old, filepath.Join(dir, "dog.png"), filepath.Join(dir, "dog1.png")} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := RenameOnDiskUnique(old, "dog.png")
	if err != nil {
		t.Fatalf("RenameOnDiskUnique: %v", err)
	}
	want := filepath.Join(dir, "dog2.png")
	if got != want {
		t.Errorf("new path = %q, want %q", got, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Errorf("dog2.png missing: %v", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("old file should be gone, err=%v", err)
	}
}

// ApplyEditUnique keeps the old dialog strict but auto-names conflicts for the filter window.
func TestApplyEditUniqueName(t *testing.T) {
	b := testBackend(t)
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "orig.png")
	takenPath := filepath.Join(dir, "taken.png")
	for _, p := range []string{oldPath, takenPath} {
		if err := os.WriteFile(p, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	id, err := b.DB.CreateFile(db.File{FilePath: oldPath, Filename: "orig.png", FileHash: strings.Repeat("b", 16), MediaType: db.MediaImage, FileSize: 4})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.ApplyEdit(id, "", "taken.png", 0, nil); err == nil {
		t.Fatal("ApplyEdit must still refuse an existing target")
	}
	fresh, err := b.ApplyEditUnique(id, "Name", "taken.png", 7, []string{"tag"})
	if err != nil {
		t.Fatalf("ApplyEditUnique: %v", err)
	}
	if fresh.Filename != "taken1.png" {
		t.Errorf("Filename = %q, want taken1.png", fresh.Filename)
	}
	if _, err := os.Stat(filepath.Join(dir, "taken1.png")); err != nil {
		t.Errorf("taken1.png missing: %v", err)
	}
	if fresh.Rating != 7 {
		t.Errorf("rating = %d, want 7", fresh.Rating)
	}
}
