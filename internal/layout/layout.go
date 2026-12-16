// Package layout — математика masonry-сетки (AGENT.md §7.3).
// Чистый Go без GTK: тестируется юнит-тестами без дисплея и cgo.
package layout

import "github.com/fosio/memer/internal/db"

const (
	ColumnWidth   = 240 // базовая ширина колонки (§7.3); при растягивании > 240
	Gap           = 16  // зазор между карточками (колонки/ряды)
	MaxCardHeight = 800 // ограничение высоты карточки (§7.3)
	AudioHeight   = 120 // аудиокарточка: фиксированная высота 100–120px (§7.4)
	MinCardHeight = 48  // нижняя граница, чтобы карточка не схлопнулась
	FallbackH     = ColumnWidth * 9 / 16 // 16:9 fallback от базовой ширины колонки (135)
)

// GDK-значения клавиш: EventControllerKey отдаёт raw uint (GDK keyval).
// Значения — из gtk4/gdkkeysyms.h (GTK 4.22), совпадают с X11 keysym'ами.
const (
	KeyLeft   = 0xff51
	KeyRight  = 0xff53
	KeyUp     = 0xff52
	KeyDown   = 0xff54
	KeyHome   = 0xff50
	KeyEnd    = 0xff57
	KeyF2     = 0xffbf // диалог редактирования (§10)
	KeyF5     = 0xffc2 // пересортировка + сверка (Фаза 9)
	KeyF9     = 0xffc6 // сайдбар тегов; было 0xffa8 — не совпадало с GDK_KEY_F9
	KeyTab    = 0xff09 // вставка выбранного тега из автокомплита (§8)
	KeyReturn = 0xff0d // подтверждение (вставка тега / диалог); повторный Enter закрывает просмотрщик (§11)
	KeyEscape = 0xff1b // Esc: закрыть просмотрщик (§13), отмена диалога

	// Control_L/R — для отслеживания Ctrl: gotk4 v0.4.1 передаёт в state
	// ConnectKeyPressed мусорную строку ("ModifierType(0)"/"ControlMask") вместо
	// битовой маски, поэтому модификаторы считаем по самим событиям клавиш.
	KeyControlL = 0xffe3
	KeyControlR = 0xffe4
)

// Spec — данные для расчёта позиции одной карточки.
type Spec struct {
	Width, Height int // оригинальные размеры из БД (0/0 — неизвестны)
	MediaType     string
}

// CardHeight — высота карточки (§7.3): H/W×colWidth с cap; аудио фиксирована;
// неизвестные размеры → 16:9 от colWidth.
func CardHeight(colWidth, w, h int, mediaType string) int {
	if mediaType == db.MediaAudio {
		return AudioHeight
	}
	if w <= 0 || h <= 0 {
		// ~16:9 fallback от текущей ширины колонки (135 при colWidth=240)
		hh := colWidth * 9 / 16
		if hh > MaxCardHeight {
			hh = MaxCardHeight
		}
		if hh < MinCardHeight {
			hh = MinCardHeight
		}
		return hh
	}
	hh := h * colWidth / w
	if hh > MaxCardHeight {
		hh = MaxCardHeight
	}
	if hh < MinCardHeight {
		hh = MinCardHeight
	}
	return hh
}

// NumColumns — число базовых колонок (ColumnWidth=240) при заданной ширине вьюпорта (§7.3):
// помещаются n*ColumnWidth + (n-1)*Gap внутренних зазоров и внешние поля
// минимум по Gap с каждой стороны (см. GridOffsetX).
func NumColumns(contentWidth int) int {
	n := (contentWidth - Gap) / (ColumnWidth + Gap)
	if n < 1 {
		n = 1 // окно уже минимума — одна колонка, горизонтальный скролл
	}
	return n
}

// ContentWidth — полная ширина сетки из N базовых колонок (для тестов/сравнения).
func ContentWidth(nCols int) int {
	if nCols <= 0 {
		return 0
	}
	return nCols*ColumnWidth + (nCols-1)*Gap
}

// ContentWidthDyn — ширина сетки из N колонок шириной colWidth (fluid).
func ContentWidthDyn(nCols, colWidth int) int {
	if nCols <= 0 {
		return 0
	}
	return nCols*colWidth + (nCols-1)*Gap
}

// GridOffsetX — левый отступ сетки (§7.3): минимум Gap (как зазор между
// картинками); свободное место вьюпорта делится поровну на левую и правую
// стороны (центрирование), чтобы справа не оставалась огромная пустота.
// Если окно уже минимума (контент + 2*Gap) — отступ = Gap, появляется
// горизонтальный скролл, поля остаются симметричными.
func GridOffsetX(viewportW int, nCols int) int {
	free := viewportW - ContentWidth(nCols) - 2*Gap
	if free < 0 {
		return Gap
	}
	return Gap + free/2
}

// GridOffsetXDyn — как GridOffsetX, но для динамической ширины колонки (fluid, §7.3).
// При растягивании (colWidth > ColumnWidth) контент почти заполняет вьюпорт → free ≈ 0 → offset = Gap.
// При базовой ширине с центрированием — split free поровну.
func GridOffsetXDyn(viewportW, nCols, colWidth int) int {
	free := viewportW - ContentWidthDyn(nCols, colWidth) - 2*Gap
	if free < 0 {
		return Gap
	}
	return Gap + free/2
}

// ColumnLayout — динамическая ширина колонки (§7.3 fluid columns):
// если вьюпорт вмещает N базовых колонок, но НЕ вмещает N+1, колонки
// растягиваются до заполнения вьюпорта (боковые поля = Gap, минимум).
// Если есть место на N+1 колонку — базовая ширина ColumnWidth и сетка центрируется.
// Цель: минимизировать пустые отступы по краям, картинки занимают максимум.
func ColumnLayout(viewportW int) (nCols int, colWidth int, offsetX int) {
	n := NumColumns(viewportW)
	// Минимальная ширина вьюпорта для n+1 базовых колонок:
	// (n+1)*ColumnWidth + n*Gap внутренних зазоров + 2*Gap внешних полей
	neededForNPlus1 := (n+1)*ColumnWidth + n*Gap + 2*Gap
	if viewportW >= neededForNPlus1 {
		// Достаточно места на ещё одну колонку — базовая ширина, центрируем
		nCols = n + 1
		colWidth = ColumnWidth
		offsetX = GridOffsetX(viewportW, nCols)
	} else {
		// n колонок — растягиваем их до заполнения вьюпорта
		nCols = n
		// n*colWidth + (n-1)*Gap + 2*Gap = viewportW  →  colWidth = (viewportW - (n+1)*Gap) / n
		freeForColumns := viewportW - (n+1)*Gap
		if freeForColumns < n*ColumnWidth {
			// Окно слишком мало даже для базовых колонок (минимум n=1)
			colWidth = ColumnWidth
			offsetX = GridOffsetX(viewportW, n)
		} else {
			colWidth = freeForColumns / n
			offsetX = Gap // минимальные поля — колонки заполняют вьюпорт
		}
	}
	return
}

// Positions — жадная балансировка (§7.3): каждая карточка в колонку с
// минимальной текущей высотой. colWidth — динамическая ширина колонки.
// Возвращает x,y для каждого spec и общую высоту.
func Positions(nCols, colWidth int, specs []Spec) ([][2]int, int) {
	pos := make([][2]int, len(specs))
	heights := make([]int, nCols)
	for i, s := range specs {
		col := 0
		for c := 1; c < nCols; c++ {
			if heights[c] < heights[col] {
				col = c
			}
		}
		pos[i] = [2]int{col * (colWidth + Gap), heights[col] + Gap}
		heights[col] += CardHeight(colWidth, s.Width, s.Height, s.MediaType) + Gap
	}

	total := 0
	for _, h := range heights {
		if h > total {
			total = h
		}
	}
	// heights уже включает хвостовой зазор после последней карточки — он и есть
	// нижнее поле, верхнее добавлено в y. Корректировок не нужно.
	return pos, total
}
