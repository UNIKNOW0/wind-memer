package ui

import (
	"testing"

	"github.com/fosio/memer/internal/layout"
)

// TestNearestInColumn — горизонтальная навигация (§7.3): в целевом столбце —
// ближайшая по вертикали; при равенстве расстояний — меньший индекс.
func TestNearestInColumn(t *testing.T) {
	step := layout.ColumnWidth + layout.Gap // X-шаг между колонками (256)
	cards := []*Card{
		{pos: [2]int{0, 0}},         // c0 col0 y0
		{pos: [2]int{step, 40}},     // c1 col1 y40
		{pos: [2]int{2 * step, 80}}, // c2 col2 y80
		{pos: [2]int{0, 600}},       // c3 col0 y600
		{pos: [2]int{step, 560}},    // c4 col1 y560
		{pos: [2]int{2 * step, 40}}, // c5 col2 y40
	}
	if i := nearestInColumn(cards, step, 0); i != 1 {
		t.Errorf("из (col0,y0) вправо: got %d want 1", i)
	}
	if i := nearestInColumn(cards, step, 600); i != 4 {
		t.Errorf("из (col0,y600) вправо: got %d want 4 (ближайшая по Y — нижняя)", i)
	}
	if i := nearestInColumn(cards, step, 80); i != 1 {
		t.Errorf("из (col2,y80) влево: got %d want 1", i)
	}
	if i := nearestInColumn(cards, -step, 0); i != -1 {
		t.Errorf("влево от левого края: got %d want -1", i)
	}
	if i := nearestInColumn(cards, 3*step, 40); i != -1 {
		t.Errorf("вправо от правого края: got %d want -1", i)
	}

	// При равном расстоянии — меньший индекс.
	tieCards := []*Card{
		{pos: [2]int{0, 100}},
		{pos: [2]int{step, 50}},  // dy=50
		{pos: [2]int{step, 150}}, // dy=50 — ничья → индекс 1
	}
	if i := nearestInColumn(tieCards, step, 100); i != 1 {
		t.Errorf("при равном расстоянии: got %d want 1", i)
	}
}
