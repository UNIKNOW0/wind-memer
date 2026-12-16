// Package syncer — синхронизация файловых папок с базой данных (AGENT.md §6.2).
//
// Реактивный режим: fsnotify (inotify) слушает рабочие папки; события
// батчатся (debounce), чтобы переименование Resolve как create+remove пара, а не
// «удаление + добавление». Декларативный режим: FullScan сверяет базу с диском
// filepath.WalkDir — при старте приложения и по F5.
package syncer

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/hash"
	"github.com/fosio/memer/internal/probe"
	"github.com/fosio/memer/internal/thumbs"
)

// debounce — окно накопления событий: inotify отдаёт по одному событию на файл,
// а редакторы/файловые менеджеры шлют серии (create+write+chmod). 400 мс —
// запас для того, чтобы create и remove от переименования попали в один батч.
const debounce = 400 * time.Millisecond

// Stats — итоги одной сверки.
type Stats struct {
	Added   int // новых записей в БД
	Moved   int // обновлений пути по хешу (§6.1)
	Removed int // удалённых записей (файла больше нет на диске)
}

// Syncer — координатор синхронизации рабочих папок с БД.
type Syncer struct {
	db   *db.DB
	mu   sync.Mutex // guards dirs: the UI may change roots while a scan runs
	dirs []string
	log  *slog.Logger

	// Thumbs — генератор превью (Фаза 4, §5). nil → превью не создаются и не чистятся.
	Thumbs *thumbs.Generator
}

func New(database *db.DB, dirs []string, log *slog.Logger) *Syncer {
	if log == nil {
		log = slog.Default()
	}
	return &Syncer{db: database, dirs: append([]string(nil), dirs...), log: log}
}

// Dirs returns a copy of the current media root list.
func (s *Syncer) Dirs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.dirs...)
}

// SetDirs replaces the media root list (AGENT.md §15). Rows of files inside a
// removed root are deleted from the DB, together with their previews.
// Returns how many rows were removed.
func (s *Syncer) SetDirs(dirs []string) (int, error) {
	s.mu.Lock()
	old := s.dirs
	s.dirs = append([]string(nil), dirs...)
	s.mu.Unlock()

	removed := 0
	var firstErr error
	for _, oldDir := range old {
		if containsDirFold(dirs, oldDir) {
			continue
		}
		n, err := s.dropRoot(oldDir)
		removed += n
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return removed, fmt.Errorf("syncer: set dirs: %w", firstErr)
	}
	return removed, nil
}

// dropRoot deletes DB rows and previews of all files under one removed root.
func (s *Syncer) dropRoot(root string) (int, error) {
	allPaths, err := s.db.ListFilepaths()
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, p := range allPaths {
		if !pathUnderRoot(p, root) {
			continue
		}
		f, err := s.db.GetFileByPath(p)
		if err != nil {
			continue
		}
		if err := s.db.DeleteFile(f.ID); err != nil {
			s.log.Warn("drop root: delete row", "path", p, "err", err)
			continue
		}
		s.deleteThumb(f.FileHash)
		removed++
	}
	return removed, nil
}

// FullScan — полная сверка диска с базой (§6.2): добавляет новые файлы
// (хеш + метаданные), обновляет пути по хешу при перемещении и удаляет записи,
// чьи файлы исчезли из наблюдаемых папок. Возвращает статистику изменений.
func (s *Syncer) FullScan() (*Stats, error) {
	stats := &Stats{}

	dirs := s.Dirs()

	// 1) Что есть на диске в рабочих папках.
	onDisk := make(map[string]bool)
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil // пропускаем недоступное и каталоги
			}
			if probe.Supported(path) {
				onDisk[path] = true
			}
			return nil
		})
		if err != nil {
			s.log.Warn("walk dir", "dir", dir, "err", err)
		}
	}

	// 2) Добавление, обновление метаданных и перемещение (по хешу — §6.1).
	for path := range onDisk {
		switch r := s.syncOne(path); r {
		case resultAdded:
			stats.Added++
		case resultMoved:
			stats.Moved++
		}
	}

	// 3) Удаление записей, чьи файлы исчезли (только внутри рабочих папок).
	allPaths, err := s.db.ListFilepaths()
	if err != nil {
		return stats, fmt.Errorf("syncer: list paths: %w", err)
	}
	for _, path := range allPaths {
		if onDisk[path] || !inWatchedDirs(path, dirs) {
			continue
		}
		f, err := s.db.GetFileByPath(path)
		if err != nil {
			continue // строки уже нет (конкурентное изменение)
		}
		if _, statErr := os.Stat(path); statErr == nil {
			continue // файл всё же существует — не удаляем
		}
		if err := s.db.DeleteFile(f.ID); err != nil {
			s.log.Warn("delete stale row", "path", path, "err", err)
			continue
		}
		stats.Removed++
		s.deleteThumb(f.FileHash)
	}

	return stats, nil
}

type result int

const (
	resultSkipped result = iota // уже в базе или ошибка
	resultAdded
	resultMoved
)

// syncOne индексирует один файл:
//   - запись уже есть по этому пути — при смене хеша/mtime обновляет метаданные
//     (in-place изменение содержимого, Write-событие);
//   - хеш известен под другим путём — переименование/перемещение (§6.1): путь
//     обновляется, теги/рейтинг/кастомное имя сохраняются;
//   - иначе создаёт запись с метаданными от ffprobe. Без тегов и кастомного
//     имени новый файл автоматически попадает в категорию is:unsorted (§8).
func (s *Syncer) syncOne(path string) result {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return resultSkipped // файла уже нет (remove пришёл раньше create и т.п.)
	}

	byPath, byPathErr := s.db.GetFileByPath(path)
	// Быстрый путь: запись есть и mtime не менялся — не ре-хешим файл.
	// Без этого F5 на медиатеке в 20k файлов читал бы ~2,5 ГБ (head+tail × N).
	if byPathErr == nil && byPath.Mtime == st.ModTime().Unix() {
		return resultSkipped
	}

	fileHash, err := hash.FastContentHash(path)
	if err != nil {
		s.log.Warn("hash", "path", path, "err", err)
		return resultSkipped
	}

	switch {
	case byPathErr == nil:
		// Уже проиндексирован по этому пути; mtime (и/или хеш) изменился —
		// обновляем метаданные, display_name и rating сохраняются.
		if byPath.FileHash != fileHash || byPath.Mtime != st.ModTime().Unix() {
			info := probe.Probe(path)
			if err := s.db.RefreshFileMeta(byPath.ID, fileHash, probe.Classify(path, info),
				info.Width, info.Height, info.Duration, st.Size(), st.ModTime().Unix()); err != nil {
				s.log.Warn("refresh meta", "path", path, "err", err)
			} else if byPath.FileHash != fileHash {
				// Контент изменился → новый хеш: старый превью осиротел — удаляем
				// и генерируем новый под новым хешом.
				fresh := byPath
				fresh.FileHash = fileHash
				s.deleteThumb(byPath.FileHash)
				s.generateThumbAsync(fresh)
			}
		}
		return resultSkipped
	case byPathErr == db.ErrNotFound:
	default:
		s.log.Warn("lookup by path", "path", path, "err", byPathErr)
		return resultSkipped
	}

	_, err = s.db.GetFileByHash(fileHash)
	switch {
	case err == nil:
		// Тот же контент по новому пути — переименование/перемещение (§6.1).
		if _, err := s.db.MovePathByHash(fileHash, path); err != nil {
			s.log.Warn("move by hash", "path", path, "err", err)
			return resultSkipped
		}
		return resultMoved
	case err == db.ErrNotFound:
	default:
		s.log.Warn("lookup by hash", "hash", fileHash, "err", err)
		return resultSkipped
	}

	info := probe.Probe(path) // best-effort: WxH/duration через ffprobe
	name := filepath.Base(path)
	f := db.File{
		FilePath:  path,
		Filename:  name,
		FileHash:  fileHash,
		MediaType: probe.Classify(path, info),
		Width:     info.Width,
		Height:    info.Height,
		Duration:  info.Duration,
		FileSize:  st.Size(),
		Mtime:     st.ModTime().Unix(),
	}
	if _, err := s.db.CreateFile(f); err != nil {
		s.log.Warn("create row", "path", path, "err", err)
		return resultSkipped
	}
	s.generateThumbAsync(f) // §6.2: превью нового файла — асинхронно, не блокируем батч событий
	return resultAdded
}

// generateThumbAsync — fire-and-forget генерация превью (§6.2 Create).
func (s *Syncer) generateThumbAsync(f db.File) {
	if s.Thumbs == nil {
		return
	}
	go func() {
		if err := s.Thumbs.Generate(f); err != nil {
			s.log.Warn("thumbnail", "path", f.FilePath, "err", err)
		}
	}()
}

// deleteThumb — удаление превью из кэша (§6.2 Remove).
func (s *Syncer) deleteThumb(fileHash string) {
	if s.Thumbs != nil {
		s.Thumbs.Delete(fileHash)
	}
}

// Watch — реактивный мониторинг рабочих папок (§6.2). Запускается в отдельном
// goroutine; завершается по отмене ctx. inotify не рекурсивен, поэтому новые
// подкаталоги добавляются в watcher на лету.
func (s *Syncer) Watch(ctx context.Context) error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("syncer: watcher: %w", err)
	}
	defer w.Close()

	for _, dir := range s.Dirs() {
		if err := w.Add(dir); err != nil {
			s.log.Warn("watch dir", "dir", dir, "err", err)
			continue
		}
		filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = w.Add(path)
			}
			return nil
		})
	}

	type event struct {
		path string
		op   fsnotify.Op
	}
	queue := make(chan event, 512)

	go func() {
		for ev := range w.Events {
			// В очередь — только поддерживаемые файлы и каталоги (новые подкаталоги
			// добавим в watcher; прочие расширения игнорируем).
			if !probe.Supported(ev.Name) && !isDir(ev) {
				continue
			}
			select {
			case queue <- event{ev.Name, ev.Op}:
			default: // очередь переполнена — пропускаем (батчи догонят при F5)
			}
		}
	}()

	var pending map[string]fsnotify.Op
	timer := time.NewTimer(debounce)
	defer timer.Stop()
	armed := false

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev := <-queue:
			pending = mergeOp(pending, ev.path, ev.op)
			if !armed {
				timer.Reset(debounce)
				armed = true
			}
		case <-timer.C:
			armed = false
			if len(pending) == 0 {
				continue
			}
			s.processBatch(w, pending)
			pending = nil
		}
	}
}

// processBatch обрабатывает накопленные события. Создаёт/перемещает ДО
// удаления: так rename (create нового + remove старого) резолвится как
// перенос по хешу, а не «удалить и добавить заново».
func (s *Syncer) processBatch(w *fsnotify.Watcher, pending map[string]fsnotify.Op) {
	// 1) Появились/изменились: индексация по хешу.
	for path, op := range pending {
		if !op.Has(fsnotify.Create) && !op.Has(fsnotify.Write) {
			continue
		}
		if st, err := os.Stat(path); err == nil && st.IsDir() {
			// New subfolder (or a folder moved in): watch it recursively and
			// index files that came with it.
			s.addDirRecursive(w, path)
			continue
		}
		s.syncOne(path)
	}
	// 2) Удалились/переименовались: чистим только то, что реально исчезло.
	for path, op := range pending {
		if !op.Has(fsnotify.Remove) && !op.Has(fsnotify.Rename) {
			continue
		}
		f, err := s.db.GetFileByPath(path)
		if err != nil {
			continue // строки нет (уже перенесена по хешу в п. 1) — как и надо
		}
		if _, statErr := os.Stat(path); statErr == nil {
			continue // файл на месте (или снова создан)
		}
		if err := s.db.DeleteFile(f.ID); err != nil {
			s.log.Warn("delete row", "path", path, "err", err)
			continue
		}
		s.log.Debug("removed from db", "path", path)
		s.deleteThumb(f.FileHash)
	}
}

// isDir — событие относится к каталогу (новые подкаталоги добавляются в watcher).
func isDir(ev fsnotify.Event) bool {
	st, err := os.Stat(ev.Name)
	return err == nil && st.IsDir()
}

// addDirRecursive watches a new folder and all its subfolders and indexes the
// media files that are already inside it (folder moved into a watched root).
func (s *Syncer) addDirRecursive(w *fsnotify.Watcher, dir string) {
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if err := w.Add(path); err != nil {
				s.log.Warn("watch dir", "dir", path, "err", err)
			}
			return nil
		}
		if d.Type().IsRegular() && probe.Supported(path) {
			s.syncOne(path)
		}
		return nil
	})
}

func mergeOp(m map[string]fsnotify.Op, path string, op fsnotify.Op) map[string]fsnotify.Op {
	if m == nil {
		m = make(map[string]fsnotify.Op)
	}
	m[path] = m[path] | op // объединяем флаги событий за батч
	return m
}

// inWatchedDirs — путь лежит внутри одной из рабочих папок.
// Windows paths are compared case-insensitively.
func inWatchedDirs(path string, dirs []string) bool {
	for _, d := range dirs {
		if pathUnderRoot(path, d) {
			return true
		}
	}
	return false
}

// pathUnderRoot reports whether path is the root folder or inside it.
// The compare is case-insensitive and ignores trailing separators (Windows).
func pathUnderRoot(path, root string) bool {
	p := strings.ToLower(filepath.Clean(path))
	r := strings.ToLower(filepath.Clean(root))
	r = strings.TrimRight(r, `\/`)
	if r == "" {
		return false
	}
	if len(p) < len(r) || p[:len(r)] != r {
		return false
	}
	if len(p) == len(r) {
		return true
	}
	return p[len(r)] == '\\' || p[len(r)] == '/'
}

// containsDirFold reports whether dirs has dir (case-insensitive).
func containsDirFold(dirs []string, dir string) bool {
	want := strings.ToLower(filepath.Clean(dir))
	for _, d := range dirs {
		if strings.ToLower(filepath.Clean(d)) == want {
			return true
		}
	}
	return false
}
