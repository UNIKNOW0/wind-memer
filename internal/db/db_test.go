package db

import (
	"errors"
	"path/filepath"
	"sort"
	"testing"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	d, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func seedFile(t *testing.T, d *DB, path, mediaType string, displayName *string, rating int) File {
	t.Helper()
	f := File{
		FilePath:    path,
		Filename:    filepath.Base(path),
		FileHash:    "hash-" + filepath.Base(path),
		DisplayName: displayName,
		MediaType:   mediaType,
		Rating:      rating,
	}
	id, err := d.CreateFile(f)
	if err != nil {
		t.Fatalf("CreateFile %s: %v", path, err)
	}
	f.ID = id
	return f
}

// ftsRowIDs возвращает rowid'ы, найденные FTS5-запросом (фраза в кавычках).
func ftsRowIDs(t *testing.T, d *DB, phrase string) []int64 {
	t.Helper()
	rows, err := d.sql.Query(`SELECT rowid FROM memes_fts WHERE memes_fts MATCH ?`, `"`+phrase+`"`)
	if err != nil {
		t.Fatalf("fts match %q: %v", phrase, err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan rowid: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("fts rows: %v", err)
	}
	return ids
}

func TestCreateAndGetRoundtrip(t *testing.T) {
	d := openTestDB(t)
	name := "custom name"
	f := seedFile(t, d, "/memes/кот орёт на микроволновку.mp4", MediaVideo, &name, 8)

	got, err := d.GetFileByID(f.ID)
	if err != nil {
		t.Fatalf("GetFileByID: %v", err)
	}
	if got.FilePath != f.FilePath || got.Rating != 8 || got.DisplayName == nil || *got.DisplayName != name {
		t.Errorf("roundtrip mismatch: %+v", got)
	}
	if byHash, _ := d.GetFileByHash(f.FileHash); byHash.ID != f.ID {
		t.Error("GetFileByHash wrong id")
	}
	if byPath, err := d.GetFileByPath(f.FilePath); err != nil || byPath.ID != f.ID {
		t.Errorf("GetFileByPath: %v", err)
	}
	n, _ := d.CountFiles()
	if n != 1 {
		t.Errorf("CountFiles = %d, want 1", n)
	}
}

func TestFTS5TrigramSubstring(t *testing.T) {
	d := openTestDB(t)
	video := seedFile(t, d, "/memes/кот орёт на микроволновку.mp4", MediaVideo, nil, 0)
	audio := seedFile(t, d, "/memes/bass boosted.mp3", MediaAudio, ptr("Басс бустед"), 9)

	// Подстрока в оригинальном имени (trigram — независимо от разделителей).
	if ids := ftsRowIDs(t, d, "микро"); !containsInt64(ids, video.ID) {
		t.Errorf(`fts "микро": want %d in %v`, video.ID, ids)
	}
	// Подстрока в кастомном имени.
	if ids := ftsRowIDs(t, d, "бустед"); !containsInt64(ids, audio.ID) {
		t.Errorf(`fts "бустед": want %d in %v`, audio.ID, ids)
	}
	// Токен короче 3 символов trigram-токенизатор не ищет (документированное
	// ограничение FTS5; в поисковом слое будет LIKE-fallback).
	if ids := ftsRowIDs(t, d, "ко"); len(ids) != 0 {
		t.Errorf(`fts "ко": want no rows, got %v`, ids)
	}
}

func TestFTS5TriggersSyncIndex(t *testing.T) {
	d := openTestDB(t)
	f := seedFile(t, d, "/memes/untitled.png", MediaImage, nil, 0)

	if ids := ftsRowIDs(t, d, "uniqueword"); len(ids) != 0 {
		t.Fatalf("before update: unexpected rows %v", ids)
	}
	name := "uniqueword here"
	if err := d.UpdateDisplayName(f.ID, &name); err != nil {
		t.Fatalf("UpdateDisplayName: %v", err)
	}
	if ids := ftsRowIDs(t, d, "uniqueword"); !containsInt64(ids, f.ID) {
		t.Errorf("after update: want %d in %v (триггер files_au)", f.ID, ids)
	}
	if err := d.DeleteFile(f.ID); err != nil {
		t.Fatalf("DeleteFile: %v", err)
	}
	if ids := ftsRowIDs(t, d, "uniqueword"); len(ids) != 0 {
		t.Errorf("after delete: want no rows (триггер files_ad), got %v", ids)
	}
}

func TestMovePathByHashPreservesMetadata(t *testing.T) {
	d := openTestDB(t)
	name := "my meme"
	f := seedFile(t, d, "/memes/old name.gif", MediaAnimatedImage, &name, 7)
	if err := d.SetFileTags(f.ID, []string{"кот", "жиза"}); err != nil {
		t.Fatalf("SetFileTags: %v", err)
	}

	ok, err := d.MovePathByHash(f.FileHash, "/memes/new name.gif")
	if err != nil || !ok {
		t.Fatalf("MovePathByHash: ok=%v err=%v", ok, err)
	}
	got, _ := d.GetFileByID(f.ID)
	if got.FilePath != "/memes/new name.gif" || got.Filename != "new name.gif" {
		t.Errorf("path not moved: %+v", got)
	}
	if got.Rating != 7 || got.DisplayName == nil || *got.DisplayName != name {
		t.Errorf("metadata lost after move: %+v", got)
	}
	tags, _ := d.GetTagsForFile(f.ID)
	if len(tags) != 2 {
		t.Errorf("tags lost after move: %v", tags)
	}
	if ok, _ := d.MovePathByHash("no-such-hash", "/x"); ok {
		t.Error("MovePathByHash unknown hash should return false")
	}
}

func TestOrphanTagRule(t *testing.T) {
	d := openTestDB(t)
	f := seedFile(t, d, "/memes/a.png", MediaImage, nil, 0)
	if err := d.SetFileTags(f.ID, []string{"orphan"}); err != nil {
		t.Fatalf("SetFileTags: %v", err)
	}
	// Отвязываем все теги — тег-сирота остаётся в таблице (§4 правило).
	if err := d.SetFileTags(f.ID, []string{}); err != nil {
		t.Fatalf("unlink: %v", err)
	}
	all, _ := d.GetTagsWithCount()
	var found bool
	for _, twc := range all {
		if twc.Name == "orphan" {
			found = true
			if twc.Count != 0 {
				t.Errorf("orphan count = %d, want 0", twc.Count)
			}
		}
	}
	if !found {
		t.Error("orphan tag was auto-deleted — violates orphan rule")
	}
}

func TestRenameTagMergesCaseInsensitive(t *testing.T) {
	d := openTestDB(t)
	f := seedFile(t, d, "/memes/b.png", MediaImage, nil, 0)
	if err := d.SetFileTags(f.ID, []string{"dog"}); err != nil {
		t.Fatalf("SetFileTags: %v", err)
	}
	// "Kot" уже существует; переименование dog→kot должно схлопнуть.
	if _, err := d.UpsertTags([]string{"Kot"}); err != nil {
		t.Fatalf("UpsertTags: %v", err)
	}
	if err := d.RenameTag("dog", "kot"); err != nil {
		t.Fatalf("RenameTag: %v", err)
	}
	tags, _ := d.GetTagsForFile(f.ID)
	if len(tags) != 1 || tags[0] != "Kot" {
		t.Errorf("after merge want [Kot], got %v", tags)
	}
	all, _ := d.GetTagsWithCount()
	for _, twc := range all {
		if twc.Name == "dog" {
			t.Error("duplicate 'dog' tag survived merge")
		}
	}
}

func TestRatingBoundsAndCopy(t *testing.T) {
	d := openTestDB(t)
	f := seedFile(t, d, "/memes/c.png", MediaImage, nil, 0)
	if err := d.SetRating(f.ID, 11); err == nil {
		t.Error("rating 11 should be rejected")
	}
	for _, r := range []int{0, 5, 10} {
		if err := d.SetRating(f.ID, r); err != nil {
			t.Errorf("SetRating %d: %v", r, err)
		}
	}
	got, _ := d.GetFileByID(f.ID)
	if got.Rating != 10 {
		t.Errorf("rating = %d, want 10", got.Rating)
	}
	if err := d.MarkCopied(f.ID); err != nil {
		t.Fatalf("MarkCopied: %v", err)
	}
	got, _ = d.GetFileByID(f.ID)
	if got.LastCopiedAt == nil {
		t.Error("last_copied_at not set")
	}
}

func TestAppStateRoundtrip(t *testing.T) {
	d := openTestDB(t)
	if _, ok, err := d.GetAppState("rating_first"); err != nil || ok {
		t.Errorf("missing key: ok=%v err=%v", ok, err)
	}
	for k, v := range map[string]string{"rating_first": "1", "sidebar_width": "280"} {
		if err := d.SetAppState(k, v); err != nil {
			t.Fatalf("Set %s: %v", k, err)
		}
	}
	for k, want := range map[string]string{"rating_first": "1", "sidebar_width": "280"} {
		got, ok, err := d.GetAppState(k)
		if err != nil || !ok || got != want {
			t.Errorf("Get %s = %q,%v; want %q", k, got, ok, want)
		}
	}
	// Перезапись существующего ключа.
	if err := d.SetAppState("sidebar_width", "320"); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	got, _, _ := d.GetAppState("sidebar_width")
	if got != "320" {
		t.Errorf("after overwrite = %q, want 320", got)
	}
}

func TestDeleteFileCascadesLinksKeepsTags(t *testing.T) {
	d := openTestDB(t)
	f := seedFile(t, d, "/memes/d.png", MediaImage, nil, 0)
	if err := d.SetFileTags(f.ID, []string{"shared"}); err != nil {
		t.Fatalf("SetFileTags: %v", err)
	}
	if err := d.DeleteFile(f.ID); err != nil {
		t.Fatalf("DeleteFile: %v", err)
	}
	all, _ := d.GetTagsWithCount()
	var found bool
	for _, twc := range all {
		if twc.Name == "shared" && twc.Count == 0 {
			found = true
		}
	}
	if !found {
		t.Error("tag 'shared' should survive file deletion with count 0")
	}
}

func TestListFilesOrdering(t *testing.T) {
	d := openTestDB(t)
	a := seedFile(t, d, "/memes/a.png", MediaImage, nil, 3)
	b := seedFile(t, d, "/memes/b.png", MediaImage, nil, 9)

	files, err := d.ListFiles(Order{RatingFirst: true, Secondary: SortNewest}, 50, 0)
	if err != nil {
		t.Fatalf("ListFiles: %v", err)
	}
	if len(files) != 2 || files[0].ID != b.ID || files[1].ID != a.ID {
		t.Errorf("rating DESC order wrong: %+v", files)
	}
	files, _ = d.ListFiles(Order{RatingFirst: false, Secondary: SortNameAsc}, 50, 0)
	if len(files) != 2 || files[0].Filename != "a.png" || files[1].Filename != "b.png" {
		t.Errorf("name ASC order wrong: %+v", files)
	}
	// Reverse flips the secondary key: name Z..A.
	files, _ = d.ListFiles(Order{RatingFirst: false, Secondary: SortNameAsc, Reverse: true}, 50, 0)
	if len(files) != 2 || files[0].Filename != "b.png" || files[1].Filename != "a.png" {
		t.Errorf("name reverse order wrong: %+v", files)
	}
	files, _ = d.ListFiles(Order{RatingFirst: true}, 50, 1)
	if len(files) != 1 || files[0].ID != a.ID {
		t.Errorf("pagination offset=1 wrong: %+v", files)
	}
}

// TestApplyFileEdit — атомарные правки из диалога F2 (§10): display_name,
// rating, теги; пустое имя → NULL; обновление пути (rename на диске уже сделан);
// FTS5-индекс синхронизируется триггерами.
func TestApplyFileEdit(t *testing.T) {
	d := openTestDB(t)
	name := "старое кастомное"
	f := seedFile(t, d, "/memes/orig.png", MediaImage, &name, 0)
	if err := d.SetFileTags(f.ID, []string{"кот", "жиза"}); err != nil {
		t.Fatalf("SetFileTags: %v", err)
	}

	// Границы rating и неизвестный id.
	if err := d.ApplyFileEdit(f.ID, name, 11, nil, ""); err == nil {
		t.Error("rating 11 should be rejected")
	}
	if err := d.ApplyFileEdit(9999, "", 0, nil, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: want ErrNotFound, got %v", err)
	}

	newName := "новое имя"
	if err := d.ApplyFileEdit(f.ID, newName, 7, []string{"жиза", "кот2"}, ""); err != nil {
		t.Fatalf("ApplyFileEdit: %v", err)
	}
	got, _ := d.GetFileByID(f.ID)
	if got.DisplayName == nil || *got.DisplayName != newName {
		t.Errorf("display_name = %v, want %q", got.DisplayName, newName)
	}
	if got.Rating != 7 {
		t.Errorf("rating = %d, want 7", got.Rating)
	}
	tags, _ := d.GetTagsForFile(f.ID)
	want := []string{"жиза", "кот2"} // ORDER BY name COLLATE NOCASE
	sort.Strings(tags)
	if len(tags) != 2 || tags[0] != want[0] || tags[1] != want[1] {
		t.Errorf("tags = %v, want %v", tags, want)
	}
	// «кот» отвязан, но остаётся в таблице тегов-сирот (§4 правило).
	all, _ := d.GetTagsWithCount()
	var kotOrphan bool
	for _, twc := range all {
		if twc.Name == "кот" && twc.Count == 0 {
			kotOrphan = true
		}
	}
	if !kotOrphan {
		t.Error("detached tag 'кот' should remain as orphan with count 0")
	}

	// Пустое display_name → NULL (обратно к имени файла), теги очищены.
	if err := d.ApplyFileEdit(f.ID, "", 7, nil, ""); err != nil {
		t.Fatalf("clear edit: %v", err)
	}
	got, _ = d.GetFileByID(f.ID)
	if got.DisplayName != nil {
		t.Errorf("display_name should be NULL, got %q", *got.DisplayName)
	}
	tags, _ = d.GetTagsForFile(f.ID)
	if len(tags) != 0 {
		t.Errorf("tags after clear = %v, want none", tags)
	}

	// Обновление пути: rename на диске «уже сделан» — БД фиксирует новый путь.
	if err := d.ApplyFileEdit(f.ID, "", 7, nil, "/memes/renamed.png"); err != nil {
		t.Fatalf("path edit: %v", err)
	}
	got, _ = d.GetFileByID(f.ID)
	if got.FilePath != "/memes/renamed.png" || got.Filename != "renamed.png" {
		t.Errorf("path not updated: %+v", got)
	}
	if _, err := d.GetFileByPath("/memes/orig.png"); !errors.Is(err, ErrNotFound) {
		t.Errorf("old path should be gone, got %v", err)
	}
	// FTS5-индекс подхватил новое имя (триггер files_au).
	if ids := ftsRowIDs(t, d, "renamed"); !containsInt64(ids, f.ID) {
		t.Errorf("fts 'renamed': want %d in %v", f.ID, ids)
	}
}

func ptr(s string) *string { return &s }

func containsInt64(ids []int64, v int64) bool {
	for _, id := range ids {
		if id == v {
			return true
		}
	}
	return false
}
