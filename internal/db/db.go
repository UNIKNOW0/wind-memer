// Package db — слой хранения Memer на SQLite (AGENT.md §4).
//
// Режим работы БД (§1): Strict WAL — PRAGMA journal_mode=WAL,
// synchronous=NORMAL, foreign_keys=ON. FTS5-индекс имён строится как
// external content table (content='files') с триггерами, поэтому не дублирует
// данные и синхронизируется автоматически; токенизатор trigram даёт
// подстроковый поиск независимо от разделителей (§8).
package db

import (
	"database/sql"
	"fmt"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3" // FTS5 + trigram; Windows build tag: sqlite_fts5
)

// DB — доступ к базе данных. Используется одно соединение (SetMaxOpenConns(1)):
// PRAGMA foreign_keys действует на соединение, а приложение однопоточное по записи.
type DB struct {
	sql *sql.DB
}

const schema = `
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA foreign_keys = ON;

-- Индексированные медиафайлы (§4). Колонка filename — производная от filepath,
-- вынесена в отдельное поле, чтобы FTS5 (external content) индексировал и
-- оригинальные имена, и кастомные названия.
CREATE TABLE IF NOT EXISTS files (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    filepath TEXT UNIQUE NOT NULL,       -- реальный абсолютный путь на диске
    filename TEXT NOT NULL DEFAULT '',   -- имя файла с расширением (basename)
    file_hash TEXT UNIQUE NOT NULL,      -- fast content hash (§6.1): XXH3(size + 64КБ head + 64КБ tail)
    display_name TEXT,                   -- кастомное имя для UI (NULL → берётся filename)
    media_type TEXT NOT NULL,            -- 'image' | 'video' | 'audio' | 'animated_image'
    width INTEGER NOT NULL DEFAULT 0,    -- 0 для аудио
    height INTEGER NOT NULL DEFAULT 0,   -- 0 для аудио
    duration REAL NOT NULL DEFAULT 0,    -- длительность видео/аудио (сек)
    file_size INTEGER NOT NULL DEFAULT 0,-- размер в байтах
    mtime INTEGER NOT NULL DEFAULT 0,    -- время последней модификации на диске
    rating INTEGER NOT NULL DEFAULT 0 CHECK(rating >= 0 AND rating <= 10),
    last_copied_at DATETIME,             -- время последнего копирования (Ctrl+C)
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- Уникальные теги (безучётные по регистру).
CREATE TABLE IF NOT EXISTS tags (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT UNIQUE NOT NULL COLLATE NOCASE
);

-- Связи "файл — теги".
CREATE TABLE IF NOT EXISTS file_tags (
    file_id INTEGER NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    tag_id INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY (file_id, tag_id)
);

-- Состояние интерфейса (§7.2).
CREATE TABLE IF NOT EXISTS app_state (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- Индексы для мгновенной выборки и сортировки (§4).
CREATE INDEX IF NOT EXISTS idx_files_hash ON files(file_hash);
CREATE INDEX IF NOT EXISTS idx_files_rating ON files(rating DESC);
CREATE INDEX IF NOT EXISTS idx_files_last_copied ON files(last_copied_at DESC);
CREATE INDEX IF NOT EXISTS idx_files_created ON files(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_tags_name ON tags(name);

-- FTS5: подстроковый поиск по именам файлов и кастомным названиям (§8).
-- external content table — индекс не хранит копии строк из files.
CREATE VIRTUAL TABLE IF NOT EXISTS memes_fts USING fts5(
    filename, display_name,
    content='files', content_rowid='id',
    tokenize="trigram"
);

-- Триггеры: FTS5-индекс обновляется автоматически при изменении files.
DROP TRIGGER IF EXISTS files_ai;
CREATE TRIGGER files_ai AFTER INSERT ON files BEGIN
  INSERT INTO memes_fts(rowid, filename, display_name)
  VALUES (new.id, new.filename, COALESCE(new.display_name, ''));
END;

DROP TRIGGER IF EXISTS files_ad;
CREATE TRIGGER files_ad AFTER DELETE ON files BEGIN
  INSERT INTO memes_fts(memes_fts, rowid, filename, display_name)
  VALUES ('delete', old.id, old.filename, COALESCE(old.display_name, ''));
END;

DROP TRIGGER IF EXISTS files_au;
CREATE TRIGGER files_au AFTER UPDATE OF filename, display_name ON files BEGIN
  INSERT INTO memes_fts(memes_fts, rowid, filename, display_name)
  VALUES ('delete', old.id, old.filename, COALESCE(old.display_name, ''));
  INSERT INTO memes_fts(rowid, filename, display_name)
  VALUES (new.id, new.filename, COALESCE(new.display_name, ''));
END;
`

// Open открывает базу данных по path, применяет схему и FTS5-индекс.
func Open(path string) (*DB, error) {
	// Windows paths use "C:\..." and cannot contain '?', so plain path + options
	// works. A "file:" URI would need forward slashes and careful escaping.
	dsn := path + "?_busy_timeout=5000"
	sqldb, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("db: open %s: %w", path, err)
	}
	// Одно соединение: PRAGMA foreign_keys = ON действует per-connection.
	sqldb.SetMaxOpenConns(1)

	db := &DB{sql: sqldb}

	var ftsExisted int64
	if err := db.sql.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'memes_fts'`).Scan(&ftsExisted); err != nil {
		db.Close()
		return nil, fmt.Errorf("db: check fts table: %w", err)
	}

	if _, err := db.sql.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("db: apply schema: %w", err)
	}
	if err := db.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	// Если индекс создан впервые поверх уже заполненной таблицы — пересобрать.
	if ftsExisted == 0 {
		if _, err := db.sql.Exec(`INSERT INTO memes_fts(memes_fts) VALUES('rebuild')`); err != nil {
			db.Close()
			return nil, fmt.Errorf("db: fts rebuild: %w", err)
		}
	}
	return db, nil
}

// migrate дообучает устаревшие БД (до введения колонки filename). Для новой
// базы это no-op.
func (db *DB) migrate() error {
	var hasFilename int64
	if err := db.sql.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('files') WHERE name = 'filename'`).Scan(&hasFilename); err != nil {
		return fmt.Errorf("db: inspect files: %w", err)
	}
	if hasFilename > 0 {
		return nil
	}
	if _, err := db.sql.Exec(`ALTER TABLE files ADD COLUMN filename TEXT NOT NULL DEFAULT ''`); err != nil {
		return fmt.Errorf("db: add filename column: %w", err)
	}
	rows, err := db.sql.Query(`SELECT id, filepath FROM files WHERE filename = ''`)
	if err != nil {
		return fmt.Errorf("db: backfill filenames: %w", err)
	}
	type pair struct {
		id   int64
		path string
	}
	var pairs []pair
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.id, &p.path); err != nil {
			rows.Close()
			return fmt.Errorf("db: backfill scan: %w", err)
		}
		pairs = append(pairs, p)
	}
	rows.Close()
	for _, p := range pairs {
		if _, err := db.sql.Exec(`UPDATE files SET filename = ? WHERE id = ?`, filepath.Base(p.path), p.id); err != nil {
			return fmt.Errorf("db: backfill file %d: %w", p.id, err)
		}
	}
	return nil
}

// Close закрывает соединение.
func (db *DB) Close() error { return db.sql.Close() }
