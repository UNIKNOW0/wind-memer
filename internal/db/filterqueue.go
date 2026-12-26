package db

import "fmt"

// FilterQueue returns files that are new and were not filtered yet: rating 0,
// no tags and no custom display name. Newest first. The filter window walks
// this list.
func (db *DB) FilterQueue(limit int) ([]File, error) {
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := db.sql.Query(`SELECT `+fileColumns+` FROM files
		WHERE rating = 0
		  AND (display_name IS NULL OR display_name = '')
		  AND NOT EXISTS (SELECT 1 FROM file_tags ft WHERE ft.file_id = files.id)
		ORDER BY created_at DESC, id DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("db: filter queue: %w", err)
	}
	defer rows.Close()
	var out []File
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, fmt.Errorf("db: scan filter queue row: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
