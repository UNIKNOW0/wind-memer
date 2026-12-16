package db

import (
	"database/sql"
	"errors"
	"fmt"
)

// Состояние интерфейса (§7.2): тумблер рейтинга, вторичная сортировка,
// ширина сайдбара и т.п. восстанавливаются при старте из app_state.

// GetAppState возвращает значение по key; found=false — ключа ещё нет.
func (db *DB) GetAppState(key string) (string, bool, error) {
	var v string
	err := db.sql.QueryRow(`SELECT value FROM app_state WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

// SetAppState записывает значение (создаёт ключ при необходимости).
func (db *DB) SetAppState(key, value string) error {
	_, err := db.sql.Exec(
		`INSERT INTO app_state (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("db: set state %s: %w", key, err)
	}
	return nil
}
