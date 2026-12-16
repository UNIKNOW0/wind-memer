package main

import (
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fosio/memer/internal/backend"
	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/thumbs"
)

func testApi(t *testing.T) (*Api, *db.DB) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	log := slog.New(slog.DiscardHandler)
	be := &backend.Backend{
		DB:     database,
		Thumbs: thumbs.New(t.TempDir(), log),
		Log:    log,
	}
	return &Api{be: be}, database
}

func seed(t *testing.T, d *db.DB, path, name string, display *string, rating int, tags []string) db.File {
	t.Helper()
	f := db.File{
		FilePath:    path,
		Filename:    name,
		FileHash:    strings.Repeat("a", 10) + name,
		DisplayName: display,
		MediaType:   db.MediaImage,
		FileSize:    10,
	}
	id, err := d.CreateFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SetRating(id, rating); err != nil {
		t.Fatal(err)
	}
	if err := d.SetFileTags(id, tags); err != nil {
		t.Fatal(err)
	}
	got, err := d.GetFileByID(id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestListFilesPaginationAndDTO(t *testing.T) {
	api, d := testApi(t)
	seed(t, d, `C:\memes\a.png`, "a.png", nil, 5, []string{"кот"})
	seed(t, d, `C:\memes\b.png`, "b.png", nil, 2, nil)
	seed(t, d, `C:\memes\c.mp4`, "c.mp4", nil, 0, nil)

	page, err := api.ListFiles("", false, 0, false, 2, 0)
	if err != nil {
		t.Fatalf("ListFiles: %v", err)
	}
	if len(page.Files) != 2 || !page.HasMore {
		t.Errorf("page 1 = %d files, hasMore=%v, want 2/true", len(page.Files), page.HasMore)
	}
	for _, f := range page.Files {
		if f.MediaURL == "" || !strings.HasPrefix(f.MediaURL, "/media/") {
			t.Errorf("MediaURL = %q", f.MediaURL)
		}
		if f.MediaType == db.MediaImage && !strings.HasPrefix(f.ThumbURL, "/thumb/") {
			t.Errorf("ThumbURL = %q", f.ThumbURL)
		}
		if f.Name == "" {
			t.Errorf("empty Name in %+v", f)
		}
	}

	page2, err := api.ListFiles("", false, 0, false, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page2.Files) != 1 || page2.HasMore {
		t.Errorf("page 2 = %d files, hasMore=%v, want 1/false", len(page2.Files), page2.HasMore)
	}

	// rating-first order: rating 5 first.
	page3, err := api.ListFiles("", true, 0, false, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page3.Files) != 3 || page3.Files[0].Rating != 5 {
		t.Errorf("rating-first order wrong: %+v", page3.Files)
	}
}

func TestTagsAndRatingAndEdit(t *testing.T) {
	api, d := testApi(t)
	f := seed(t, d, `C:\memes\a.png`, "a.png", nil, 5, []string{"кот", "мем"})

	tags, err := api.Tags()
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 {
		t.Errorf("tags = %+v, want 2", tags)
	}
	sug, err := api.SuggestTags("ко", 10)
	if err != nil || len(sug) != 1 || sug[0].Name != "кот" || sug[0].Count != 1 {
		t.Errorf("SuggestTags = %+v, err=%v", sug, err)
	}

	if err := api.SetRating(f.ID, 9); err != nil {
		t.Fatal(err)
	}
	info, err := api.FileInfo(f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if info.File.Rating != 9 || len(info.Tags) != 2 {
		t.Errorf("info = %+v", info)
	}

	// Edit without a filename change (no disk rename needed).
	edited, err := api.EditFile(f.ID, "Cat", "a.png", 7, []string{"кот"})
	if err != nil {
		t.Fatalf("EditFile: %v", err)
	}
	if edited.DisplayName != "Cat" || edited.Name != "Cat" || edited.Rating != 7 {
		t.Errorf("edited = %+v", edited)
	}
	info2, err := api.FileInfo(f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(info2.Tags) != 1 || info2.Tags[0] != "кот" {
		t.Errorf("tags after edit = %v", info2.Tags)
	}
}

func TestDirsAndSystemTheme(t *testing.T) {
	api, _ := testApi(t)
	if theme := api.SystemTheme(); theme != "light" && theme != "dark" {
		t.Errorf("SystemTheme = %q", theme)
	}
}
