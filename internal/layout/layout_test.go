package layout

import (
	"testing"

	"github.com/fosio/memer/internal/db"
)

func TestCardHeight(t *testing.T) {
	cases := []struct {
		col     int
		w, h    int
		media   string
		want    int
	}{
		{240, 800, 600, db.MediaImage, 180},            // 600×240/800
		{240, 1920, 1080, db.MediaVideo, 135},          // 1080×240/1920
		{240, 720, 1280, db.MediaVideo, 426},           // портрет: 1280×240/720
		{240, 100, 5000, db.MediaImage, MaxCardHeight}, // cap 500px (§7.3)
		{240, 5000, 100, db.MediaImage, MinCardHeight}, // нижняя граница
		{240, 0, 0, db.MediaVideo, FallbackH},          // нет метаданных → 16:9 fallback
		{240, 44, 44, db.MediaAudio, AudioHeight},      // аудио — фиксированная (§7.4)
		{300, 0, 0, db.MediaVideo, 168},               // 300×9/16=168 (fluid fallback)
	}
	for _, c := range cases {
		if got := CardHeight(c.col, c.w, c.h, c.media); got != c.want {
			t.Errorf("CardHeight(%d,%d,%d,%q) = %d, want %d", c.col, c.w, c.h, c.media, got, c.want)
		}
	}
}

// Формула: n = (w+Gap)/(ColumnWidth+Gap). Порог для N колонок — ContentWidth(N):
// 1 колонка ≤ 495 px; 2 — до 751; 3 — до 1007.
func TestNumColumnsAndContentWidth(t *testing.T) {
	cases := []struct{ width, cols int }{
		{0, 1},   // окно уже минимума — одна колонка, горизонтальный скролл
		{240, 1}, // не хватает даже на внешние поля (нужно ≥528 для двух)
		{527, 1}, // вторая колонка: ContentWidth(2)+2*Gap = 496+32 = 528
		{528, 2}, // 2×240 + внутренний зазор 16 + внешние поля 2×16
		{783, 2},
		{784, 3}, // 3×240 + 2×16 + 2×16 = 784
		{1039, 3},
		{1040, 4}, // 4×240 + 3×16 + 2×16 = 1040
		{1295, 4},
		{1296, 5}, // 5×240 + 4×16 + 2×16 = 1296
	}
	for _, c := range cases {
		if got := NumColumns(c.width); got != c.cols {
			t.Errorf("NumColumns(%d) = %d, want %d", c.width, got, c.cols)
		}
	}
	if got := ContentWidth(4); got != 1008 {
		t.Errorf("ContentWidth(4) = %d, want 1008", got)
	}
}

// ColumnLayout: растягивает N колонок до заполнения вьюпорта, когда нет места
// на N+1 колонку; иначе — базовая ширина + центрирование.
func TestColumnLayout(t *testing.T) {
	// n=NumColumns(W), neededForNPlus1 = (n+1)*240 + n*16 + 2*16
	// если W >= neededForNPlus1 → n+1 колонок базовой ширины, центрируем
	// иначе → n колонок, colWidth = (W - (n+1)*16) / n, offset = Gap(16)

	check := func(w, wantCols, wantColW, wantOff int) {
		t.Helper()
		nCols, colWidth, off := ColumnLayout(w)
		if nCols != wantCols || colWidth != wantColW || off != wantOff {
			t.Errorf("ColumnLayout(%d) = (%d, %d, %d), want (%d, %d, %d)",
				w, nCols, colWidth, off, wantCols, wantColW, wantOff)
		}
	}

	// --- ровно на пороге: базовая ширина, минимальные поля ---
	check(528, 2, 240, 16)  // 2×240 + 1×16 + 2×16 = 528
	check(784, 3, 240, 16)  // 3×240 + 2×16 + 2×16 = 784
	check(1040, 4, 240, 16) // 4×240 + 3×16 + 2×16 = 1040

	// --- между порогами: растягиваем N колонок ---
	// 2 колонки: colWidth = (W - 3*16) / 2 = (W - 48) / 2
	check(600, 2, (600-48)/2, 16)   // 276
	check(700, 2, (700-48)/2, 16)   // 326
	check(783, 2, (783-48)/2, 16)   // 367 (за 1px до порога 3 колонок)

	// 3 колонки: colWidth = (W - 4*16) / 3 = (W - 64) / 3
	check(800, 3, (800-64)/3, 16)   // 245
	check(900, 3, (900-64)/3, 16)   // 278
	check(1039, 3, (1039-64)/3, 16) // 325 (за 1px до порога 4 колонок)

	// --- маленькое окно: базовая ширина, Gap ---
	check(0, 1, 240, 16)   // совсем мало
	check(240, 1, 240, 16) // окно уже минимума
	check(300, 1, 268, 16) // 300 - 32 = 268 >= 240 → растягиваем

	// --- центрирование при хватает на N+1 ---
	// W=884: n=3, neededForNPlus1=1040. 884 < 1040 → expand (не центрируем)
	check(884, 3, (884-64)/3, 16) // 273

	// Свободное место для центрирования в рамках базовой ширины:
	// 2 колонки центрированы при W >= 784? Нет: 784 = neededForNPlus1 для n=2
	// (3*240 + 2*16 + 2*16 = 784). При W=784 → 3 колонки.
	// А при W=785 → 3 колонки. Центрирование происходит только когда
	// W >= neededForNPlus1, и тогда используется n+1 колонок.
}

func TestPositionsGreedyBalancing(t *testing.T) {
	specs := []Spec{
		{800, 600, db.MediaImage},   // h=180
		{720, 1280, db.MediaVideo},  // h=426
		{1920, 1080, db.MediaVideo}, // h=135
		{100, 100, db.MediaAudio},   // h=120
	}
	pos, total := Positions(3, ColumnWidth, specs)

	// Жадность (§7.3): каждая карточка — в наименее высокую колонку.
	// y со сдвигом на Gap: верхнее поле контейнера равно зазору между картинками;
	// хвостовой зазор последней карточки становится нижним полем.
	// i0 (h=180): все 0 → col0, heights=[196,0,0]
	// i1 (h=426): min=col1(0) → x=256,y=16; heights=[196,442,0]
	// i2 (h=135): min=col2(0) → x=512,y=16; heights=[196,442,151]
	// i3 (h=120): min=col2(151) → x=512,y=167; heights=[196,442,287]
	want := [][2]int{{0, 16}, {256, 16}, {512, 16}, {512, 167}}
	for i := range want {
		if pos[i] != want[i] {
			t.Errorf("pos[%d] = %v, want %v", i, pos[i], want[i])
		}
	}
	// total = max(196,442,287): верхнее поле уже в y, хвостовой зазор — нижнее поле.
	if total != 442 {
		t.Errorf("total height = %d, want 442", total)
	}
}

func TestPositionsEmpty(t *testing.T) {
	pos, total := Positions(3, ColumnWidth, nil)
	if len(pos) != 0 || total != 0 {
		t.Errorf("empty layout: pos=%v total=%d, want empty/0", pos, total)
	}
}

func TestGridOffsetX(t *testing.T) {
	// n=3: content = 3*240 + 2*16 = 752; минимум поля = Gap (16).
	cases := []struct{ W, n, want int }{
		{784, 3, 16},      // ровно контент+2*Gap: минимальные поля по Gap
		{884, 3, 66},      // свободных 100px → по 50 к каждому полю (16+50)
		{700, 3, 16},      // окно уже минимума → Gap, дальше горизонтальный скролл
		{240 + 32, 1, 16}, // одна колонка, минимум
	}
	for _, c := range cases {
		if got := GridOffsetX(c.W, c.n); got != c.want {
			t.Errorf("GridOffsetX(%d, %d) = %d, want %d", c.W, c.n, got, c.want)
		}
	}

	// Симметрия: при свободном месте левое и правое поля равны (±1px на нечётное).
	for _, W := range []int{800, 884, 885, 1280} {
		n := NumColumns(W)
		off := GridOffsetX(W, n)
		right := W - ContentWidth(n) - off
		if right < off || right > off+1 {
			t.Errorf("W=%d: left=%d right=%d — поля не равны", W, off, right)
		}
	}
}

func TestGridOffsetXDyn(t *testing.T) {
	// Растянутая колонка: контент почти заполняет вьюпорт → offset = Gap.
	// colWidth=300, nCols=2: content = 2*300 + 1*16 = 616, минимум поля = 32.
	// viewport 648 → free=0 → offset=16 (Gap).
	if got := GridOffsetXDyn(648, 2, 300); got != 16 {
		t.Errorf("GridOffsetXDyn(648, 2, 300) = %d, want 16", got)
	}
	// Базовая ширина + центрирование: colWidth=240, nCols=2, viewport=800.
	// content = 2*240 + 1*16 = 496, free = 800 - 496 - 32 = 272, offset = 16 + 136 = 152.
	if got := GridOffsetXDyn(800, 2, 240); got != 152 {
		t.Errorf("GridOffsetXDyn(800, 2, 240) = %d, want 152", got)
	}
	// Маленький вьюпорт: free < 0 → Gap.
	if got := GridOffsetXDyn(240, 1, 240); got != 16 {
		t.Errorf("GridOffsetXDyn(240, 1, 240) = %d, want 16", got)
	}
}
