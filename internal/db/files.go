package db

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

// File — запись таблицы files (§4).
type File struct {
	ID           int64
	FilePath     string  // абсолютный путь на диске
	Filename     string  // basename(filepath), обновляется при переименовании
	FileHash     string  // fast content hash (§6.1)
	DisplayName  *string // кастомное имя; nil → используется Filename
	MediaType    string  // 'image' | 'video' | 'audio' | 'animated_image'
	Width        int
	Height       int
	Duration     float64 // сек (видео/аудио)
	FileSize     int64   // байты
	Mtime        int64   // unix time
	Rating       int     // 0–10
	LastCopiedAt *time.Time
	CreatedAt    time.Time
}

// Media types (§5).
const (
	MediaImage         = "image"
	MediaVideo         = "video"
	MediaAudio         = "audio"
	MediaAnimatedImage = "animated_image"
)

var ErrNotFound = errors.New("db: not found")

func scanFile(row interface{ Scan(...any) error }) (File, error) {
	var f File
	var displayName sql.NullString
	var lastCopied sql.NullTime
	if err := row.Scan(&f.ID, &f.FilePath, &f.Filename, &f.FileHash, &displayName,
		&f.MediaType, &f.Width, &f.Height, &f.Duration, &f.FileSize, &f.Mtime,
		&f.Rating, &lastCopied, &f.CreatedAt); err != nil {
		return f, err
	}
	if displayName.Valid {
		f.DisplayName = &displayName.String
	}
	if lastCopied.Valid {
		t := lastCopied.Time
		f.LastCopiedAt = &t
	}
	return f, nil
}

const fileColumns = `id, filepath, filename, file_hash, display_name, media_type,
	width, height, duration, file_size, mtime, rating, last_copied_at, created_at`

// CreateFile добавляет файл в базу. Файл с тем же hash или путём — ошибка
// (дубликат; синхронизация решает, обновлять ли путь по хешу — см. MovePathByHash).
func (db *DB) CreateFile(f File) (int64, error) {
	if f.Filename == "" {
		f.Filename = filepath.Base(f.FilePath)
	}
	var displayName any
	if f.DisplayName != nil {
		displayName = *f.DisplayName
	}
	res, err := db.sql.Exec(
		`INSERT INTO files (filepath, filename, file_hash, display_name, media_type,
			width, height, duration, file_size, mtime, rating)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.FilePath, f.Filename, f.FileHash, displayName, f.MediaType,
		f.Width, f.Height, f.Duration, f.FileSize, f.Mtime, f.Rating,
	)
	if err != nil {
		return 0, fmt.Errorf("db: create file %q: %w", f.FilePath, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	f.ID = id
	return id, nil
}

// GetFileByID возвращает файл по id.
func (db *DB) GetFileByID(id int64) (File, error) {
	row := db.sql.QueryRow(`SELECT `+fileColumns+` FROM files WHERE id = ?`, id)
	f, err := scanFile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

// GetFileByPath возвращает файл по пути на диске.
func (db *DB) GetFileByPath(path string) (File, error) {
	row := db.sql.QueryRow(`SELECT `+fileColumns+` FROM files WHERE filepath = ?`, path)
	f, err := scanFile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

// GetFileByHash возвращает файл по content hash (§6.1: переименование вне программы).
func (db *DB) GetFileByHash(hash string) (File, error) {
	row := db.sql.QueryRow(`SELECT `+fileColumns+` FROM files WHERE file_hash = ?`, hash)
	f, err := scanFile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

// MovePathByHash обновляет путь и имя файла для записи с данным хешем (§6.1):
// кастомное имя, теги и рейтинг сохраняются автоматически (обновляем только
// filepath/filename). Возвращает false, если запись с таким хешем не найдена.
func (db *DB) MovePathByHash(hash string, newFilePath string) (bool, error) {
	res, err := db.sql.Exec(
		`UPDATE files SET filepath = ?, filename = ? WHERE file_hash = ?`,
		newFilePath, filepath.Base(newFilePath), hash,
	)
	if err != nil {
		return false, fmt.Errorf("db: move path by hash %s: %w", hash, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// UpdateDisplayName задаёт кастомное имя (nil — вернуть к имени файла).
func (db *DB) UpdateDisplayName(id int64, name *string) error {
	var v any
	if name != nil {
		v = *name
	}
	res, err := db.sql.Exec(`UPDATE files SET display_name = ? WHERE id = ?`, v, id)
	if err != nil {
		return fmt.Errorf("db: update display_name %d: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetRating ставит оценку 0–10 (§9): мгновенное UPDATE без пересортировки.
func (db *DB) SetRating(id int64, rating int) error {
	if rating < 0 || rating > 10 {
		return fmt.Errorf("db: rating %d out of range 0..10", rating)
	}
	res, err := db.sql.Exec(`UPDATE files SET rating = ? WHERE id = ?`, rating, id)
	if err != nil {
		return fmt.Errorf("db: set rating %d: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkCopied фиксирует время копирования в буфер обмена (§12).
func (db *DB) MarkCopied(id int64) error {
	res, err := db.sql.Exec(`UPDATE files SET last_copied_at = CURRENT_TIMESTAMP WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("db: mark copied %d: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteFile удаляет файл вместе со связями тегов (ON DELETE CASCADE).
func (db *DB) DeleteFile(id int64) error {
	res, err := db.sql.Exec(`DELETE FROM files WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("db: delete file %d: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RefreshFileMeta обновляет метаданные существующей записи при in-place изменении
// содержимого (новый хеш/тип/размеры/duration/mtime). display_name и rating
// сохраняются.
func (db *DB) RefreshFileMeta(id int64, fileHash, mediaType string, width, height int,
	duration float64, fileSize, mtime int64) error {
	res, err := db.sql.Exec(
		`UPDATE files SET file_hash = ?, media_type = ?, width = ?, height = ?, duration = ?,
			file_size = ?, mtime = ? WHERE id = ?`,
		fileHash, mediaType, width, height, duration, fileSize, mtime, id)
	if err != nil {
		return fmt.Errorf("db: refresh meta %d: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// AllFiles — все записи files (без тегов) без пагинации. Используется для
// backfill превью (§5); для сетки с сортировкой/лимитом см. ListFiles в listing.go.
func (db *DB) AllFiles() ([]File, error) {
	rows, err := db.sql.Query(`SELECT ` + fileColumns + ` FROM files`)
	if err != nil {
		return nil, fmt.Errorf("db: all files: %w", err)
	}
	defer rows.Close()
	var out []File
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// ListFilepaths — все пути из БД (для сверки с диском, §6.2).
func (db *DB) ListFilepaths() ([]string, error) {
	rows, err := db.sql.Query(`SELECT filepath FROM files`)
	if err != nil {
		return nil, fmt.Errorf("db: list paths: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CountFiles — общее число файлов в базе.
func (db *DB) CountFiles() (int64, error) {
	var n int64
	err := db.sql.QueryRow(`SELECT COUNT(*) FROM files`).Scan(&n)
	return n, err
}
