package ui

import (
	"os"
	"path/filepath"
	"testing"
)

// Normal rename in the same folder.
func TestRenameOnDisk(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "cat.png")
	if err := os.WriteFile(old, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := renameOnDisk(old, "dog.png")
	if err != nil {
		t.Fatalf("renameOnDisk: %v", err)
	}
	want := filepath.Join(dir, "dog.png")
	if got != want {
		t.Errorf("new path = %q, want %q", got, want)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("old file should be gone, err=%v", err)
	}
	if _, err := os.Stat(want); err != nil {
		t.Errorf("new file should exist: %v", err)
	}
}

// Existing target must be refused and the old file stays.
func TestRenameOnDiskTargetExists(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "cat.png")
	other := filepath.Join(dir, "dog.png")
	for _, p := range []string{old, other} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := renameOnDisk(old, "dog.png"); err == nil {
		t.Fatal("rename over an existing file should fail")
	}
	if _, err := os.Stat(old); err != nil {
		t.Errorf("old file should stay: %v", err)
	}
}

// Case-only rename (cat.png → Cat.png) works on the case-insensitive file system.
func TestRenameOnDiskCaseOnly(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "cat.png")
	if err := os.WriteFile(old, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := renameOnDisk(old, "Cat.png")
	if err != nil {
		t.Fatalf("renameOnDisk: %v", err)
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
