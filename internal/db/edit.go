package db

import (
	"fmt"
	"path/filepath"
)

// ApplyFileEdit — атомарное применение правок из диалога редактирования (§10):
// display_name (пустая строка → NULL = обратно к имени файла), rating 0–10,
// полный набор тегов; если newPath не пуст — обновить filepath/filename.
// Переименование файла на диске (os.Rename) должно быть уже выполнено вызывающим:
// БД-слой только фиксирует новый путь. Всё — в одной транзакции, FTS5-индекс
// синхронизируется триггерами files_au.
func (db *DB) ApplyFileEdit(id int64, displayName string, rating int, tags []string, newPath string) error {
	if rating < 0 || rating > 10 {
		return fmt.Errorf("db: rating %d out of range 0..10", rating)
	}
	tx, err := db.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists int64
	if err := tx.QueryRow(`SELECT COUNT(*) FROM files WHERE id = ?`, id).Scan(&exists); err != nil {
		return fmt.Errorf("db: check file %d: %w", id, err)
	}
	if exists == 0 {
		return ErrNotFound
	}

	var dn any // NULL → в UI используется имя файла (§10)
	if displayName != "" {
		dn = displayName
	}
	if _, err := tx.Exec(`UPDATE files SET display_name = ?, rating = ? WHERE id = ?`, dn, rating, id); err != nil {
		return fmt.Errorf("db: apply edit %d: %w", id, err)
	}

	if newPath != "" {
		if _, err := tx.Exec(`UPDATE files SET filepath = ?, filename = ? WHERE id = ?`,
			newPath, filepath.Base(newPath), id); err != nil {
			return fmt.Errorf("db: apply edit path %d: %w", id, err)
		}
	}

	if err := replaceFileLinksTx(tx, id, tags); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: commit edit %d: %w", id, err)
	}
	return nil
}
