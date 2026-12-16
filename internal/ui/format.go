package ui

import (
	"fmt"
	"strings"

	"github.com/fosio/memer/internal/db"
)

// displayName — кастомное имя, если задано, иначе оригинальное (§7.4–7.5).
func displayName(f db.File) string {
	if f.DisplayName != nil && *f.DisplayName != "" {
		return *f.DisplayName
	}
	return f.Filename
}

// badgeText — текст бейджа рейтинга (пусто при отсутствии → нечего показывать).
func badgeText(rating int) string {
	if rating <= 0 {
		return ""
	}
	return fmt.Sprintf("★ %d", rating)
}

// formatDuration — длительность в формате m:ss (статус-панель и аудиокарточка, §7.4–7.5).
func formatDuration(d float64) string {
	if d <= 0 {
		return "—"
	}
	total := int(d + 0.5)
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

// humanSize — размер файла в KB/MB/GB (статус-панель, §7.5).
func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%d KB", (n+1023)/1024)
	}
}

// extOf — расширение файла с точкой («?» если нет).
func extOf(name string) string {
	i := strings.LastIndexByte(name, '.')
	if i <= 0 || i == len(name)-1 {
		return "?"
	}
	return name[i:]
}
