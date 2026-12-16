package syncer

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/thumbs"
)

func setup(t *testing.T) (*db.DB, *Syncer, string) {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	s := New(database, []string{dir}, slog.New(slog.DiscardHandler))
	return database, s, dir
}

func write(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFullScanAddMoveRemove(t *testing.T) {
	database, s, dir := setup(t)
	aGif := write(t, dir, "a.gif", []byte("gif-bytes"))
	bPng := write(t, dir, "b.png", []byte("png-bytes"))
	cMp4 := write(t, dir, "c.mp4", []byte("mp4-bytes"))

	st, err := s.FullScan()
	if err != nil {
		t.Fatalf("FullScan: %v", err)
	}
	if st.Added != 3 || st.Moved != 0 || st.Removed != 0 {
		t.Errorf("scan#1 = %+v, want Added=3", st)
	}

	// Типы по расширению (§5): gif → animated_image, mp4 → video.
	a, _ := database.GetFileByPath(aGif)
	c, _ := database.GetFileByPath(cMp4)
	if a.MediaType != "animated_image" || c.MediaType != "video" {
		t.Errorf("media types: a=%q c=%q", a.MediaType, c.MediaType)
	}

	// Идиотентичность: повторная сверка без изменений.
	st, _ = s.FullScan()
	if st.Added+st.Moved+st.Removed != 0 {
		t.Errorf("scan#2 = %+v, want no changes", st)
	}

	// Переименование на диске → путь обновляется по хешу, рейтинг сохраняется (§6.1).
	b, err := database.GetFileByPath(bPng)
	if err != nil {
		t.Fatalf("GetFileByPath: %v", err)
	}
	if err := database.SetRating(b.ID, 7); err != nil {
		t.Fatalf("SetRating: %v", err)
	}
	b2 := write(t, dir, "b2.png", []byte("png-bytes")) // тот же контент — «переименование»
	os.Remove(bPng)

	st, _ = s.FullScan()
	if st.Moved != 1 || st.Added != 0 {
		t.Errorf("scan#3 = %+v, want Moved=1", st)
	}
	moved, err := database.GetFileByPath(b2)
	if err != nil {
		t.Fatalf("row not moved to %s: %v", b2, err)
	}
	if moved.Rating != 7 || moved.FileHash != b.FileHash {
		t.Errorf("metadata lost on move: rating=%d hash-match=%v", moved.Rating, moved.FileHash == b.FileHash)
	}
	if _, err := database.GetFileByPath(bPng); err == nil {
		t.Error("old path row still exists after rename")
	}

	// Удаление файла на диске → запись удаляется.
	os.Remove(cMp4)
	st, _ = s.FullScan()
	if st.Removed != 1 {
		t.Errorf("scan#4 = %+v, want Removed=1", st)
	}
	if _, err := database.GetFileByPath(cMp4); err == nil {
		t.Error("deleted file row still exists")
	}
}

func TestFullScanIgnoresUnsupportedAndOutside(t *testing.T) {
	_, s, dir := setup(t)
	write(t, dir, "notes.txt", []byte("text")) // не поддерживаемое расширение
	outside := t.TempDir()
	write(t, outside, "other.png", []byte("x")) // вне рабочих папок

	st, _ := s.FullScan()
	if st.Added != 0 {
		t.Errorf("scan = %+v, want nothing indexed", st)
	}
}

// writeTestPNG — реальный PNG 800x600 (для интеграции с превью: нативный декодер должен справиться).
func writeTestPNG(t *testing.T, dir, name string) string {
	t.Helper()
	return writeTestPNGColor(t, dir, name, color.RGBA{255, 0, 0, 255})
}

// writeTestPNGColor — PNG 800x600 заданного цвета. Different colors give
// different file hashes, so two test files are not treated as one moved file.
func writeTestPNGColor(t *testing.T, dir, name string, c color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, c)
		}
	}
	p := filepath.Join(dir, name)
	fh, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	if err := png.Encode(fh, img); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSyncGeneratesAndCleansThumbnails(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	gen := thumbs.New(t.TempDir(), slog.New(slog.DiscardHandler))
	s := New(database, []string{dir}, slog.New(slog.DiscardHandler))
	s.Thumbs = gen

	// Создаём файл → запись + асинхронное превью.
	p := writeTestPNG(t, dir, "new.png") // для sync-логики достаточно валидного пути
	st, _ := s.FullScan()
	if st.Added != 1 {
		t.Fatalf("scan = %+v, want Added=1", st)
	}
	f, err := database.GetFileByPath(p)
	if err != nil {
		t.Fatal(err)
	}

	// Превью генерируется асинхронно — ждём до 5 с.
	deadline := time.Now().Add(5 * time.Second)
	for !gen.Exists(f.FileHash) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if !gen.Exists(f.FileHash) {
		t.Fatalf("thumbnail for %s not generated within 5s", p)
	}

	// Удаляем файл → запись и превью чистятся (§6.2 Remove).
	os.Remove(p)
	st, _ = s.FullScan()
	if st.Removed != 1 {
		t.Fatalf("scan = %+v, want Removed=1", st)
	}
	if gen.Exists(f.FileHash) {
		t.Error("stale thumbnail left in cache after file removal")
	}
}

// pathUnderRoot / inWatchedDirs: Windows paths are case-insensitive.
func TestPathUnderRoot(t *testing.T) {
	cases := []struct {
		path, root string
		want       bool
	}{
		{`C:\Memes\a.png`, `c:\memes`, true},
		{`C:\Memes\a.png`, `C:\Memes\`, true},
		{`C:\Memes`, `C:\Memes`, true},
		{`C:\Memes\sub\a.png`, `C:\MEMES`, true},
		{`C:\Memes2\a.png`, `C:\Memes`, false},
		{`C:\Other\a.png`, `C:\Memes`, false},
		{`C:\Memes\a.png`, `C:\Mem`, false},
	}
	for _, c := range cases {
		if got := pathUnderRoot(c.path, c.root); got != c.want {
			t.Errorf("pathUnderRoot(%q, %q) = %v, want %v", c.path, c.root, got, c.want)
		}
		if got := inWatchedDirs(c.path, []string{c.root}); got != c.want {
			t.Errorf("inWatchedDirs(%q, [%q]) = %v, want %v", c.path, c.root, got, c.want)
		}
	}
}

// SetDirs: adding a root indexes it, removing a root deletes its rows and
// previews (AGENT.md §15).
func TestSetDirsAddAndRemoveRoot(t *testing.T) {
	rootDir := t.TempDir()
	rootA := filepath.Join(rootDir, "A")
	rootB := filepath.Join(rootDir, "B")
	for _, d := range []string{rootA, rootB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	gen := thumbs.New(t.TempDir(), slog.New(slog.DiscardHandler))
	s := New(database, []string{rootA}, slog.New(slog.DiscardHandler))
	s.Thumbs = gen

	aPng := writeTestPNG(t, rootA, "a.png")
	bPng := writeTestPNGColor(t, rootB, "b.png", color.RGBA{0, 255, 0, 255})

	if st, err := s.FullScan(); err != nil || st.Added != 1 {
		t.Fatalf("scan A = %+v, err=%v, want Added=1", st, err)
	}
	fA, err := database.GetFileByPath(aPng)
	if err != nil {
		t.Fatalf("a.png not indexed: %v", err)
	}
	// Wait for the async preview of a.png.
	deadline := time.Now().Add(5 * time.Second)
	for !gen.Exists(fA.FileHash) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if !gen.Exists(fA.FileHash) {
		t.Fatal("preview for a.png was not generated")
	}

	// Add root B.
	if _, err := s.SetDirs([]string{rootA, rootB}); err != nil {
		t.Fatalf("SetDirs add: %v", err)
	}
	if st, err := s.FullScan(); err != nil || st.Added != 1 {
		t.Fatalf("scan B = %+v, err=%v, want Added=1", st, err)
	}
	if _, err := database.GetFileByPath(bPng); err != nil {
		t.Fatalf("b.png not indexed after adding root B: %v", err)
	}

	// Remove root A: row and preview are deleted, root B stays.
	removed, err := s.SetDirs([]string{rootB})
	if err != nil {
		t.Fatalf("SetDirs remove: %v", err)
	}
	if removed != 1 {
		t.Errorf("removed = %d, want 1", removed)
	}
	if _, err := database.GetFileByPath(aPng); err != db.ErrNotFound {
		t.Errorf("a.png row should be deleted, err=%v", err)
	}
	if gen.Exists(fA.FileHash) {
		t.Error("a.png preview should be deleted")
	}
	if _, err := database.GetFileByPath(bPng); err != nil {
		t.Errorf("b.png row should stay: %v", err)
	}
	if st, err := s.FullScan(); err != nil || st.Added != 0 || st.Removed != 0 {
		t.Errorf("scan after root remove = %+v, err=%v, want no changes", st, err)
	}
}

// SetDirs with the same root in different case must not remove rows.
func TestSetDirsSameRootDifferentCase(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s := New(database, []string{dir}, slog.New(slog.DiscardHandler))
	p := write(t, dir, "a.png", []byte("png"))
	if st, _ := s.FullScan(); st.Added != 1 {
		t.Fatalf("scan = %+v, want Added=1", st)
	}
	upper := strings.ToUpper(dir)
	removed, err := s.SetDirs([]string{upper})
	if err != nil {
		t.Fatalf("SetDirs: %v", err)
	}
	if removed != 0 {
		t.Errorf("removed = %d, want 0 for the same root in another case", removed)
	}
	if _, err := database.GetFileByPath(p); err != nil {
		t.Errorf("row should stay: %v", err)
	}
}

// A new subfolder must be added to the watcher on the fly, so files created
// inside it are indexed without F5.
func TestWatchReactiveNewSubfolder(t *testing.T) {
	database, s, dir := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() { errCh <- s.Watch(ctx) }()
	select {
	case err := <-errCh:
		t.Fatalf("Watch: %v", err)
	case <-time.After(500 * time.Millisecond):
	}

	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond) // let the watcher add the new folder
	p := write(t, sub, "in-sub.png", []byte("png"))
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := database.GetFileByPath(p); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("file in a new subfolder was not indexed within 5s")
}

func TestWatchReactiveCreateAndRemove(t *testing.T) {
	database, s, dir := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() { errCh <- s.Watch(ctx) }() // Watch блокируется в select-цикле — запускаем в goroutine

	// Ждём либо ошибки инициализации watcher, либо 500 мс (watcher готов).
	select {
	case err := <-errCh:
		t.Fatalf("Watch: %v", err)
	case <-time.After(500 * time.Millisecond):
	}

	p := write(t, dir, "new.png", []byte("fresh"))
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := database.GetFileByPath(p); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := database.GetFileByPath(p); err != nil {
		t.Fatalf("reactive create not indexed within 5s: %v", err)
	}

	os.Remove(p)
	for time.Now().Before(deadline.Add(5 * time.Second)) {
		if _, err := database.GetFileByPath(p); err == db.ErrNotFound {
			return // удалено — тест пройден
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Error("reactive remove not processed within 5s")
}
