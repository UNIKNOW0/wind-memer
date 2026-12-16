package backend

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/fosio/memer/internal/db"
)

// RenameOnDisk renames a file to a new base name in the same folder.
// Windows notes (AGENT.md §10): an existing target is refused; a case-only
// rename (cat.png -> Cat.png) goes through a temporary name, because the
// file system is case-insensitive.
func RenameOnDisk(oldPath, newName string) (string, error) {
	newPath := filepath.Join(filepath.Dir(oldPath), newName)
	if oldPath == newPath {
		return newPath, nil
	}
	caseOnly := strings.EqualFold(oldPath, newPath)
	if !caseOnly {
		if _, err := os.Stat(newPath); err == nil {
			return "", fmt.Errorf("файл %s уже существует", newName)
		} else if !os.IsNotExist(err) {
			return "", fmt.Errorf("проверка имени %s: %w", newName, err)
		}
	}
	if caseOnly {
		tmp := oldPath + ".renaming"
		_ = os.Remove(tmp)
		if err := os.Rename(oldPath, tmp); err != nil {
			return "", fmt.Errorf("переименование файла: %w", err)
		}
		if err := os.Rename(tmp, newPath); err != nil {
			_ = os.Rename(tmp, oldPath) // try to restore the old name
			return "", fmt.Errorf("переименование файла: %w", err)
		}
		return newPath, nil
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		return "", fmt.Errorf("переименование файла: %w", err)
	}
	return newPath, nil
}

// ApplyEdit applies the edit dialog: rename on disk first (when the filename
// changed), then one DB transaction for display name, rating, tags and path.
// Returns the fresh DB row.
func (b *Backend) ApplyEdit(id int64, display, filename string, rating int, tags []string) (db.File, error) {
	f, err := b.DB.GetFileByID(id)
	if err != nil {
		return db.File{}, err
	}
	display = strings.TrimSpace(display)
	filename = strings.TrimSpace(filename)

	safe := filepath.Base(filename)
	if safe == "" || safe == "." || safe == ".." || strings.ContainsRune(safe, 0) {
		return f, fmt.Errorf("имя файла на диске не может быть пустым")
	}

	newPath := ""
	if safe != f.Filename {
		p, err := RenameOnDisk(f.FilePath, safe)
		if err != nil {
			return f, err
		}
		newPath = p
	}

	if err := b.DB.ApplyFileEdit(f.ID, display, rating, tags, newPath); err != nil {
		return f, err
	}
	return b.DB.GetFileByID(f.ID)
}
