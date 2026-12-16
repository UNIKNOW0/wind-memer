package db

import (
	"database/sql"
	"errors"
	"fmt"
)

// Tag — запись таблицы tags (§4).
type Tag struct {
	ID   int64
	Name string
}

// TagWithCount — тег с числом связанных файлов для сайдбара (§7.6).
type TagWithCount struct {
	Tag
	Count int64
}

// upsertTags добавляет теги (INSERT OR IGNORE) в рамках tx и возвращает их id'ы
// в том же порядке, что и names. Повторы без учёта регистра схлопываются.
func upsertTags(tx *sql.Tx, names []string) ([]int64, error) {
	seen := make(map[string]int64, len(names))
	var ids []int64
	for _, name := range names {
		if id, ok := seen[name]; ok {
			ids = append(ids, id)
			continue
		}
		// mattn/go-sqlite3 не выполняет составные запросы «INSERT; SELECT» в одном вызове —
		// два отдельных утверждения.
		if _, err := tx.Exec(`INSERT OR IGNORE INTO tags (name) VALUES (?)`, name); err != nil {
			return nil, fmt.Errorf("db: upsert tag %q: %w", name, err)
		}
		var id int64
		err := tx.QueryRow(`SELECT id FROM tags WHERE name = ? COLLATE NOCASE`, name).Scan(&id)
		if err != nil {
			return nil, fmt.Errorf("db: upsert tag %q: %w", name, err)
		}
		seen[name] = id
		ids = append(ids, id)
	}
	return ids, nil
}

// UpsertTags добавляет теги в базу и возвращает их id'ы.
func (db *DB) UpsertTags(names []string) ([]int64, error) {
	tx, err := db.sql.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ids, err := upsertTags(tx, names)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("db: commit tags: %w", err)
	}
	return ids, nil
}

// replaceFileLinksTx заменяет связи «файл — теги» в рамках tx: теги создаются
// при необходимости (INSERT OR IGNORE), старые связи удаляются, новые вставляются.
// Тег-сироты не удаляются (§4 правило). Пустой набор = отвязать все.
func replaceFileLinksTx(tx *sql.Tx, fileID int64, names []string) error {
	ids, err := upsertTags(tx, names)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM file_tags WHERE file_id = ?`, fileID); err != nil {
		return fmt.Errorf("db: unlink tags %d: %w", fileID, err)
	}
	for i, id := range ids {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO file_tags (file_id, tag_id) VALUES (?, ?)`, fileID, id); err != nil {
			return fmt.Errorf("db: link tag %d→%s: %w", fileID, names[i], err)
		}
	}
	return nil
}

// SetFileTags атомарно заменяет набор тегов файла (§10, Enter в диалоге F2):
// теги создаются при необходимости (INSERT OR IGNORE), старые связи удаляются,
// новые вставляются — всё в одной транзакции.
func (db *DB) SetFileTags(fileID int64, names []string) error {
	tx, err := db.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists int64
	if err := tx.QueryRow(`SELECT COUNT(*) FROM files WHERE id = ?`, fileID).Scan(&exists); err != nil {
		return fmt.Errorf("db: check file %d: %w", fileID, err)
	}
	if exists == 0 {
		return ErrNotFound
	}

	if err := replaceFileLinksTx(tx, fileID, names); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: commit tags for file %d: %w", fileID, err)
	}
	return nil
}

// GetTagsForFile возвращает имена тегов файла (отсортированы).
func (db *DB) GetTagsForFile(fileID int64) ([]string, error) {
	rows, err := db.sql.Query(
		`SELECT t.name FROM tags t JOIN file_tags ft ON ft.tag_id = t.id
		 WHERE ft.file_id = ? ORDER BY t.name COLLATE NOCASE`, fileID)
	if err != nil {
		return nil, fmt.Errorf("db: tags for file %d: %w", fileID, err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// GetTagsWithCount — список тегов с числом файлов, по убыванию частоты (§7.6).
func (db *DB) GetTagsWithCount() ([]TagWithCount, error) {
	rows, err := db.sql.Query(
		`SELECT t.id, t.name, COUNT(ft.file_id) FROM tags t
		 LEFT JOIN file_tags ft ON ft.tag_id = t.id
		 GROUP BY t.id ORDER BY COUNT(ft.file_id) DESC, t.name COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("db: list tags: %w", err)
	}
	defer rows.Close()
	var out []TagWithCount
	for rows.Next() {
		var twc TagWithCount
		if err := rows.Scan(&twc.ID, &twc.Name, &twc.Count); err != nil {
			return nil, err
		}
		out = append(out, twc)
	}
	return out, rows.Err()
}

// RenameTag переименовывает тег по всей базе (§7.6). Если целевое имя уже
// существует (без учёта регистра), записи схлопываются: связи переезжают на
// существующий тег, дубликат удаляется.
func (db *DB) RenameTag(oldName, newName string) error {
	tx, err := db.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var fromID int64
	err = tx.QueryRow(`SELECT id FROM tags WHERE name = ? COLLATE NOCASE`, oldName).Scan(&fromID)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("db: rename tag %q: %w", oldName, ErrNotFound)
	} else if err != nil {
		return fmt.Errorf("db: find tag %q: %w", oldName, err)
	}

	var toID int64
	err = tx.QueryRow(`SELECT id FROM tags WHERE name = ? COLLATE NOCASE`, newName).Scan(&toID)
	if errors.Is(err, sql.ErrNoRows) {
		// Простое переименование.
		if _, err := tx.Exec(`UPDATE tags SET name = ? WHERE id = ?`, newName, fromID); err != nil {
			return fmt.Errorf("db: rename tag %s→%s: %w", oldName, newName, err)
		}
	} else if err == nil && toID != fromID {
		// Схлопывание: сначала уберём дублирующие связи (file_id уже связан с toID),
		// затем переедем остальные.
		if _, err := tx.Exec(
			`DELETE FROM file_tags WHERE tag_id = ? AND EXISTS (
				SELECT 1 FROM file_tags other WHERE other.file_id = file_tags.file_id AND other.tag_id = ?)`,
			fromID, toID); err != nil {
			return fmt.Errorf("db: dedupe links %d→%d: %w", fromID, toID, err)
		}
		if _, err := tx.Exec(`UPDATE file_tags SET tag_id = ? WHERE tag_id = ?`, toID, fromID); err != nil {
			return fmt.Errorf("db: move links %d→%d: %w", fromID, toID, err)
		}
		if _, err := tx.Exec(`DELETE FROM tags WHERE id = ?`, fromID); err != nil {
			return fmt.Errorf("db: drop merged tag %d: %w", fromID, err)
		}
	} else if err != nil {
		return fmt.Errorf("db: check target tag %q: %w", newName, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: commit rename %s→%s: %w", oldName, newName, err)
	}
	return nil
}

// SearchTags — автокомплит тегов (§8): топ-теги по числу файлов, имя
// начинается с prefix (LIKE без учёта регистра ASCII; SQLite LIKE case-
// insensitive для латиницы), limit шт. Пустой prefix — просто топ-N.
func (db *DB) SearchTags(prefix string, limit int) ([]TagWithCount, error) {
	if limit <= 0 || limit > 100 {
		limit = 10
	}
	rows, err := db.sql.Query(
		`SELECT t.id, t.name, COUNT(ft.file_id) FROM tags t
		 LEFT JOIN file_tags ft ON ft.tag_id = t.id
		 WHERE t.name LIKE ? ESCAPE '\'
		 GROUP BY t.id ORDER BY COUNT(ft.file_id) DESC, t.name COLLATE NOCASE LIMIT ?`,
		likeEscape(prefix)+"%", limit)
	if err != nil {
		return nil, fmt.Errorf("db: search tags %q: %w", prefix, err)
	}
	defer rows.Close()
	var out []TagWithCount
	for rows.Next() {
		var twc TagWithCount
		if err := rows.Scan(&twc.ID, &twc.Name, &twc.Count); err != nil {
			return nil, err
		}
		out = append(out, twc)
	}
	return out, rows.Err()
}

// DeleteTag удаляет тег и его связи с файлами (§7.6, ПКМ → Удалить).
func (db *DB) DeleteTag(id int64) error {
	res, err := db.sql.Exec(`DELETE FROM tags WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("db: delete tag %d: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
