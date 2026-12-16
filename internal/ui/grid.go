package ui

import (
	"fmt"
	"log/slog"
	"sync"

	gdk "github.com/diamondburned/gotk4/pkg/gdk/v4"
	glib "github.com/diamondburned/gotk4/pkg/glib/v2"
	gtk "github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/layout"
	"github.com/fosio/memer/internal/thumbs"
)

// pageSize — размер батча бесконечного скролла (§7.1).
const pageSize = 50

// thumbWorkers — сколько превью генерируется параллельно: кадр видео через
// ffmpegthumbnailer занимает ~100–300 мс, картинки декодируются нативно за
// миллисекунды; 4 воркера успевают за скроллом и не съедают всё CPU.
const thumbWorkers = 4

// Grid — masonry-сетка контента: ленивая подгрузка пачками по 50, выделение
// карточек (клик/стрелки), обновление статус-панели (§7.3–7.5).
type Grid struct {
	db  *db.DB
	log *slog.Logger
	gen *thumbs.Generator // ленивая генерация превью (Thunar-style, §5)

	// Ленивые превью: батч карточек показывается сразу, отсутствующие <hash>.png
	// создаются фоном пулом из thumbWorkers; готовое превью подставляется в уже
	// показанные карточки. Очередь FIFO = порядок сверху вниз по сетке.
	thumbQ       chan db.File
	thumbWaiters map[string][]*gtk.Picture // hash → карточки, ждущие это превью
	thumbMu      sync.Mutex                // защищает thumbWaiters (main-поток + воркеры)

	fixed       *gtk.Fixed
	scroller    *gtk.ScrolledWindow
	autoAdvance bool            // §9: после оценки — к следующей карточке (флаг из config.toml)
	onEdit      func(f db.File) // ПКМ по карточке → диалог редактирования (§10)

	order     db.Order
	parsed    *db.ParsedQuery // разобранный запрос §8; nil/пусто = без фильтра
	files     []db.File       // все загруженные файлы в порядке сортировки
	cards     []*Card
	heights   []int // текущие высоты колонок, px (включая хвостовой зазор)
	nCols     int
	colWidth  int   // текущая ширина колонки (fluid, §7.3)
	lastW     int  // последняя ширина вьюпорта: пересчёт отступа центрирования
	exhausted bool // список догружен полностью (последний батч < pageSize)
	selected  int  // -1 = ничего не выделено

	onSelect func(f *db.File) // колбэк статус-панели (§7.5)
	onOpen   func(db.File)    // Enter на выделенной карточке → полноэкранный просмотрщик (§11)

	preview *Preview // единый контроллер живых превью (In-Grid Focus Preview); nil = не подключён
}

// NewGrid — masonry-сетка и область прокрутки. Возвращает контроллер и виджет
// для встраивания в окно.
func NewGrid(database *db.DB, gen *thumbs.Generator, log *slog.Logger,
	autoAdvance bool, onSelect func(*db.File), onEdit func(db.File)) (*Grid, *gtk.ScrolledWindow) {
	g := &Grid{db: database, gen: gen, log: log, autoAdvance: autoAdvance,
		selected: -1, nCols: 1, colWidth: layout.ColumnWidth,
		heights: []int{0}, onSelect: onSelect, onEdit: onEdit}

	g.fixed = gtk.NewFixed()
	g.scroller = gtk.NewScrolledWindow()
	// Клавиатурный режим (§11): область сетки сама принимает фокус — кликом по
	// карточке (Select) или после закрытия просмотрщика. Без этого стрелки/цифры/
	// Enter уходят в строку поиска, а не в сетку.
	g.scroller.SetCanFocus(true)
	g.scroller.SetChild(g.fixed)

	// Бесконечный скролл (§7.1): у дна содержимого → следующий батч по 50.
	g.scroller.VAdjustment().ConnectValueChanged(func() { g.maybeLoadMore() })

	// Колонки зависят от ширины вьюпорта (§7.3): пересчёт при изменении размера окна.
	g.scroller.HAdjustment().ConnectValueChanged(func() { g.relayoutForWidth() })
	g.fixed.AddTickCallback(func(gtk.Widgetter, gdk.FrameClocker) bool {
		g.relayoutForWidth() // страховка: до первого события adjustment
		return true
	})

	// Стрелки, цифры рейтинга и Enter: контроллер на области сетки, чтобы не мешать
	// перемещению курсора в строке поиска. Ключи приходят сюда только когда фокус
	// НЕ внутри searchEntry (свой путь событий), поэтому цифры без модификаторов —
	// это оценка, а не ввод в поиск.
	kc := gtk.NewEventControllerKey()
	kc.ConnectKeyPressed(func(keyval uint, _ uint, state gdk.ModifierType) bool {
		logKey("grid", keyval, state)
		if g.onRatingKey(keyval, state) {
			return true
		}
		if g.onOpenKey(keyval) {
			return true // Enter → полноэкранный просмотрщик (§11)
		}
		return g.onNavKey(keyval)
	})
	g.scroller.AddController(kc)

	// Ленивая генерация превью (Thunar-style): окно не ждёт кэша — батч карточек
	// показывается сразу, отсутствующие <hash>.png догоняют фоном.
	g.thumbQ = make(chan db.File, 512)
	g.thumbWaiters = make(map[string][]*gtk.Picture)
	for i := 0; i < thumbWorkers; i++ {
		go g.thumbWorker()
	}

	return g, g.scroller
}

// enqueueThumb — карточка без готового превью: регистрируем её как ожидающую и
// ставим файл в очередь генерации. Аудио превью не имеет (§5) — пропускаем.
func (g *Grid) enqueueThumb(f db.File, pic *gtk.Picture) {
	if f.MediaType == db.MediaAudio {
		return // §5: у аудио нет превью-изображения
	}
	g.thumbMu.Lock()
	g.thumbWaiters[f.FileHash] = append(g.thumbWaiters[f.FileHash], pic)
	g.thumbMu.Unlock()

	select {
	case g.thumbQ <- f:
	default: // очередь переполнена (скролл быстрее воркеров): ждущие остаются в
		// thumbWaiters — повторная постановка того же хеша обновит их все разом
		g.log.Warn("grid: thumbnail queue full, skipping", "path", f.FilePath)
	}
}

// thumbWorker — один воркер пула превью: генерирует файлы из очереди по одному.
func (g *Grid) thumbWorker() {
	for f := range g.thumbQ {
		if err := g.gen.Generate(f); err != nil {
			g.log.Warn("thumbnail", "path", f.FilePath, "err", err)
			continue // ждущие остаются в map: новая попытка (F5/перезагрузка) обновит их
		}
		if !g.gen.Exists(f.FileHash) {
			continue // дедупликация: Generate вернул nil, пока другой воркер генерирует этот хеш
		}
		g.finishThumbs(f.FileHash)
	}
}

// finishThumbs — подставить готовое превью во все ожидающие карточки (main-поток).
func (g *Grid) finishThumbs(fileHash string) {
	g.thumbMu.Lock()
	pics := g.thumbWaiters[fileHash]
	delete(g.thumbWaiters, fileHash)
	g.thumbMu.Unlock()
	if len(pics) == 0 {
		return // сетка сбросилась в meantime — обновлять нечего
	}
	path := g.gen.Path(fileHash)
	// GTK4-виджеты трогаем только из main-loop: IdleAdd тасует вызов туда.
	glib.IdleAdd(func() bool {
		for _, pic := range pics {
			if g.preview != nil && g.preview.Holds(pic) {
				continue // на карточке играет живой превью — не затираем его статичным файлом
			}
			pic.SetFilename(path) // отсоединённые виджеты — безвредный no-op
		}
		return false
	})
}

// SetOrder — новая сортировка (§7.1): полный сброс сетки.
func (g *Grid) SetOrder(o db.Order) {
	g.order = o
	g.Reload()
}

// SetQuery — новая строка поиска (§8): разбор и полный сброс с текущей
// сортировкой/пагинацией. Пустая строка — все файлы.
func (g *Grid) SetQuery(text string) {
	g.parsed = db.ParseSearch(text)
	g.Reload()
}

// Count — число загруженных файлов (статус «Ничего не найдено», §8).
func (g *Grid) Count() int { return len(g.files) }

// Reload — очистить сетку и загрузить первый батч.
func (g *Grid) Reload() {
	if g.preview != nil {
		g.preview.Stop() // сетка пересобирается: снять активное превью и debounce-таймер
	}
	for _, c := range g.cards {
		g.fixed.Remove(c.button)
	}
	g.files, g.cards = nil, nil
	g.selected = -1
	g.exhausted = false
	g.heights = []int{0}
	g.nCols = 1
	g.colWidth = layout.ColumnWidth
	if err := g.loadPage(); err != nil {
		g.log.Warn("grid: load page", "err", err)
	}
}

// loadPage — следующий батч по 50 (§7.1), с учётом текущего запроса §8.
func (g *Grid) loadPage() error {
	rows, err := g.db.SearchFiles(g.parsed, g.order, pageSize, int64(len(g.files)))
	if err != nil {
		return fmt.Errorf("grid: list files: %w", err)
	}
	if len(rows) < pageSize {
		g.exhausted = true
	}
	g.appendCards(rows)
	return nil
}

// maybeLoadMore — триггер бесконечного скролла: содержимое выше вьюпорта и мы у дна.
func (g *Grid) maybeLoadMore() {
	if g.exhausted || len(g.files) == 0 {
		return
	}
	adj := g.scroller.VAdjustment()
	page, upper := adj.PageSize(), adj.Upper()
	if page <= 0 || upper-float64(page) < 1 {
		return // контент умещается — не догружаем всё разом
	}
	if adj.Value()+page >= upper-300 {
		if err := g.loadPage(); err != nil {
			g.log.Warn("grid: load more", "err", err)
		}
	}
}

// relayoutForWidth — пересчёт сетки по фактической ширине вьюпорта (§7.3):
// число колонок и отступ центрирования (равные поля слева/справа).
func (g *Grid) relayoutForWidth() {
	if len(g.cards) == 0 {
		return
	}
	w := g.scroller.AllocatedWidth()
	n, cw, off := layout.ColumnLayout(w)
	if n != g.nCols || cw != g.colWidth || w != g.lastW {
		g.rebuildLayout(n, w, cw, off)
		g.lastW = w
	}
}

// rebuildLayout — полная перепозиция загруженных карточек под новое число колонок
// и динамическую ширину колонки (§7.3 fluid columns). При смене colWidth карточки
// пересчитываются: SetSizeRequest + CardHeight(colWidth) → новая высота.
// GTK4: gtk_fixed_put для уже добавленного child НЕ перемещает его (проверено:
// аллокации оставались на старых координатах), поэтому Remove + Put заново.
func (g *Grid) rebuildLayout(n, w, colWidth, offsetX int) {
	g.nCols = n
	g.colWidth = colWidth
	g.heights = make([]int, n)
	for _, c := range g.cards {
		// Пересчитать размеры карточки при смене ширины колонки (fluid).
		c.setSize(colWidth, layout.CardHeight(colWidth, c.file.Width, c.file.Height, c.file.MediaType))

		col := 0
		for k := 1; k < n; k++ {
			if g.heights[k] < g.heights[col] {
				col = k
			}
		}
		// Верхнее поле контейнера = зазор между картинками (Gap).
		c.pos = [2]int{offsetX + col*(colWidth+layout.Gap), g.heights[col] + layout.Gap}
		g.heights[col] += c.h + layout.Gap
		g.fixed.Remove(c.button)
		g.fixed.Put(c.button, float64(c.pos[0]), float64(c.pos[1]))
	}
	total := 0
	for _, hh := range g.heights {
		if hh > total {
			total = hh
		}
	}
	// heights включает хвостовой зазор после последней карточки. +Gap к высоте
	// Fixed — нижний отступ = Gap (равен верхнему): нижний край последней карточки
	// совпадает с heights[col], поэтому без +Gap снизу нет отступа.
	g.fixed.SetSizeRequest(layout.ContentWidthDyn(n, colWidth)+2*offsetX, total+layout.Gap)
}

// appendCards — добавление карточек в наименее высокую колонку (жадная балансировка, §7.3).
func (g *Grid) appendCards(rows []db.File) {
	// Используем текущие g.nCols/g.colWidth/g.heights (установлены reload/relayout).
	// НЕ сбрасываем g.heights — они накапливаются между батчами (masonry): высоты
	// от rebuildLayout включают все уже размещённые карточки, и новые добавляются
	// в самую низкую колонку. Сброс heights приводит к наложению карточек друг на друга.
	w := g.scroller.AllocatedWidth()
	cw, off := g.colWidth, layout.GridOffsetXDyn(w, g.nCols, g.colWidth)
	for _, f := range rows {
		idx := len(g.files)
		g.files = append(g.files, f)

		h := layout.CardHeight(cw, f.Width, f.Height, f.MediaType)
		card := g.buildCard(f, h, cw)

		col := 0
		for c := 1; c < len(g.heights); c++ {
			if g.heights[c] < g.heights[col] {
				col = c
			}
		}
		x := off + col*(cw+layout.Gap)
		y := g.heights[col] + layout.Gap // верхнее поле контейнера = Gap (§7.3)
		g.heights[col] += h + layout.Gap

		card.pos, card.h = [2]int{x, y}, h
		g.fixed.Put(card.button, float64(x), float64(y))
		g.cards = append(g.cards, card)
		card.button.ConnectClicked(func() { g.Select(idx) })
	}

	if len(rows) > 0 {
		total := 0
		for _, hh := range g.heights {
			if hh > total {
				total = hh
			}
		}
		// +Gap к высоте Fixed — нижний отступ = Gap (равен верхнему): нижний край
		// последней карточки в самой высокой колонке совпадает с heights[col].
		g.fixed.SetSizeRequest(layout.ContentWidthDyn(len(g.heights), cw)+2*off, total+layout.Gap)
	}

	// Колонки могут измениться: окно уже имеет размер (догрузка батчей),
	// либо это первая загрузка после аллокации. Пересчёт идемпотентен.
	g.relayoutForWidth()
}

// SelectedFile — файл выбранной карточки или nil (для F2, §10).
func (g *Grid) SelectedFile() *db.File {
	if g.selected < 0 || g.selected >= len(g.files) {
		return nil
	}
	f := g.files[g.selected]
	return &f
}

// SetOnOpen — колбэк Enter на выделенной карточке (§11): полноэкранный просмотрщик.
func (g *Grid) SetOnOpen(fn func(db.File)) { g.onOpen = fn }

// SetPreview — подключить единый контроллер живых превью сетки (In-Grid Focus Preview).
func (g *Grid) SetPreview(pv *Preview) { g.preview = pv }

// onOpenKey — Enter (§11, §13): открыть полноэкранный просмотрщик на выделенном файле.
func (g *Grid) onOpenKey(keyval uint) bool {
	if keyval != layout.KeyReturn || g.selected < 0 || g.onOpen == nil {
		return false
	}
	f := g.files[g.selected]
	g.onOpen(f)
	return true
}

// Step — сдвинуть выделение на dir (-1/+1) в текущем порядке (§11 ←/→ в просмотрщике).
// У нижнего края догружает следующий батч, если есть ещё файлы; у верхнего — стоп.
// Возвращает файл нового выделения или nil (край без движения).
func (g *Grid) Step(dir int) *db.File {
	n := len(g.files)
	if n == 0 {
		return nil
	}
	cur := g.selected
	if cur < 0 || cur >= n {
		cur = 0 // ничего не выделено — отсчёт с первой карточки
	}
	i := cur + dir
	for i >= len(g.files) && !g.exhausted {
		if err := g.loadPage(); err != nil { // у края: следующий батч в том же порядке
			g.log.Warn("viewer: load page", "err", err)
			return nil
		}
	}
	if i < 0 || i >= len(g.files) {
		return nil // верхний край или больше нет батчей — остаёмся на месте
	}
	g.Select(i)
	f := g.files[i]
	return &f
}

// GrabFocus — клавиатурный режим: фокус в области сетки (стрелки/цифры/Enter работают).
func (g *Grid) GrabFocus() { g.scroller.GrabFocus() }

// HasFocus — клавиатурный режим активен (фокус в области сетки, а не в entry-виджетах).
func (g *Grid) HasFocus() bool { return g.scroller.HasFocus() }

// FlashSelected — зелёный контур на выделенной карточке 400 мс (§12: файл скопирован).
func (g *Grid) FlashSelected() {
	if g.selected < 0 || g.selected >= len(g.cards) {
		return
	}
	c := g.cards[g.selected]
	c.button.AddCSSClass("copied-flash")
	glib.TimeoutAdd(400, func() bool {
		c.button.RemoveCSSClass("copied-flash")
		return false
	})
}

// UpdateFileInPlace — in-place обновление карточки после редактирования (§10):
// запись, бейдж рейтинга и имя на аудио-панели. Без пересортировки/перепозиции:
// высота карточки не зависит от имени/рейтинга, а сетка пересортировывается
// только при повторном открытии окна, F5 или изменении поиска (§9.3).
func (g *Grid) UpdateFileInPlace(f db.File) {
	for i := range g.files {
		if g.files[i].ID != f.ID {
			continue
		}
		cur := f
		g.files[i] = cur
		c := g.cards[i]
		c.file = cur
		c.badge.SetLabel(badgeText(f.Rating))
		if c.nameLabel != nil {
			c.nameLabel.SetText(displayName(cur)) // §7.4: имя аудио видно сразу
		}
		if i == g.selected && g.onSelect != nil {
			g.onSelect(&cur) // статус-панель (§7.5)
		}
		return
	}
}

// onRatingKey — хоткеи оценки 1–9/0 (§9): на выделенной карточке ставит рейтинг
// и обновляет бейдж in-place БЕЗ пересортировки (§9.3: сетка пересортировывается
// только при повторном открытии окна, F5 или изменении поиска). С фокусом в
// строке поиска этот контроллер цифры не видит (они уходят в текст запроса).
// Модификаторы не проверяем: gotk4 v0.4.1 передаёт в state мусорную строку,
// а Ctrl+цифра — редкое сочетание, допустимое как оценка.
func (g *Grid) onRatingKey(keyval uint, _ gdk.ModifierType) bool {
	if g.selected < 0 || len(g.files) == 0 {
		return false
	}
	var r int
	switch keyval {
	case '1', '2', '3', '4', '5', '6', '7', '8', '9':
		r = int(keyval - '0')
	case '0': // §9: клавиша 0 ставит оценку 10
		r = 10
	default:
		return false
	}
	g.applyRating(g.selected, r)
	return true
}

// applyRating — мгновенное UPDATE rating (§9) + in-place обновление бейджа и
// статус-панели. Пересортировки нет: порядок карточек сохранится до следующего
// Reload (открытие окна / F5 / смена поиска, §9.3). Auto-advance (§9): фокус
// на следующую карточку по кругу — для потоковой разметки.
func (g *Grid) applyRating(i int, r int) {
	f := g.files[i]
	if err := g.db.SetRating(f.ID, r); err != nil {
		g.log.Warn("rating", "id", f.ID, "err", err)
		return
	}
	c := g.cards[i]
	f.Rating = r
	g.files[i] = f
	c.file.Rating = r // Card хранит копию записи — синхронизируем
	c.badge.SetLabel(badgeText(r))
	if i == g.selected && g.onSelect != nil {
		g.onSelect(&f) // статус-панель (§7.5)
	}
	if g.autoAdvance && len(g.cards) > 1 {
		g.Select((i + 1) % len(g.cards))
	}
}

// Select — выделение карточки i (§7.3): подсветка, прокрутка при необходимости,
// обновление статус-панели.
func (g *Grid) Select(i int) {
	if i < 0 || i >= len(g.cards) {
		return
	}
	if g.selected >= 0 && g.selected != i {
		g.cards[g.selected].button.RemoveCSSClass("selected")
	}
	g.selected = i
	c := g.cards[i]
	c.button.AddCSSClass("selected")
	// Клавиатурный режим (§11): клик по карточке переводит фокус в область сетки,
	// и сразу после клика работают стрелки/цифры/Enter (иначе они уходят в строку
	// поиска, где фокус по умолчанию — §7.1).
	g.scroller.GrabFocus()

	adj := g.scroller.VAdjustment()
	v, page := adj.Value(), adj.PageSize()
	if float64(c.pos[1]) < v || float64(c.pos[1]+c.h) > v+page {
		target := float64(c.pos[1]) - (page-float64(c.h))/2
		if target < 0 {
			target = 0
		}
		adj.SetValue(target)
	}

	if g.onSelect != nil {
		f := c.file
		g.onSelect(&f)
	}

	if g.preview != nil {
		g.preview.OnSelect(i) // живой превью: стоп старого немедленно, новый — после debounce 150 мс
	}
}

// onNavKey — навигация стрелками (§7.3): Up/Down по столбцу (по позиции, masonry не имеет «строк»),
// Left/Right в соседний столбец (ближайшая по вертикали), Home/End — первая/последняя.
// Стрелки глотаем всегда: невыбранная клавиша уходит в дефолтную навигацию фокуса
// GtkWindow (перескок focus на другой виджет + автоскролл к нему).
func (g *Grid) onNavKey(keyval uint) bool {
	n := len(g.cards)
	if n == 0 {
		return false
	}
	switch keyval {
	case layout.KeyLeft:
		return g.navAdjacentCol(-1)
	case layout.KeyRight:
		return g.navAdjacentCol(1)
	case layout.KeyUp:
		return g.navColumn(-1)
	case layout.KeyDown:
		return g.navColumn(1)
	case layout.KeyHome:
		g.Select(0)
		return true
	case layout.KeyEnd:
		g.Select(n - 1)
		return true
	}
	return false
}

// navColumn — вертикальная навигация в пределах текущего столбца (§7.3):
// dir=-1 вверх, +1 вниз. Индексная арифметика (±nCols) не совпадает с masonry:
// карточка i+nCols не обязательно выше/ниже i, поэтому ищем по координатам —
// ближайшую в том же столбце (pos[0] равен).
func (g *Grid) navColumn(dir int) bool {
	n := len(g.cards)
	if n == 0 {
		return false
	}
	sel := g.selected
	if sel < 0 || sel >= n {
		g.Select(0) // ничего не выделено — к первой карточке
		return true
	}
	cur := g.cards[sel]
	best, bestY := -1, 0
	for i, c := range g.cards {
		if i == sel || c.pos[0] != cur.pos[0] {
			continue // только внутри текущего столбца
		}
		if dir < 0 {
			if c.pos[1] < cur.pos[1] && (best == -1 || c.pos[1] > bestY) {
				best, bestY = i, c.pos[1]
			}
		} else if c.pos[1] > cur.pos[1] && (best == -1 || c.pos[1] < bestY) {
			best, bestY = i, c.pos[1]
		}
	}
	if best >= 0 {
		g.Select(best)
	}
	return true // у края столбца всё равно глотаем: иначе GTK унесёт клавишу в дефолтную
	// навигацию фокуса и проскроллит к чужому виджету (прыжок «в самый верх»)
}

// navAdjacentCol — горизонтальная навигация (§7.3): в соседний столбец по dir (-1 влево, +1 вправо);
// внутри того столбца — карточка с ближайшей вертикальной позицией (|pos[1]|).
func (g *Grid) navAdjacentCol(dir int) bool {
	n := len(g.cards)
	if n == 0 || g.selected < 0 || g.selected >= n {
		// ничего не выделено (или сетка пуста) — Up/Down обрабатывает «к первой»;
		// клавишу всё равно глотаем, чтобы она не ушла в дефолтный фокус GTK
		return true
	}
	cur := g.cards[g.selected]
	targetX := cur.pos[0] + dir*(g.colWidth+layout.Gap)
	if i := nearestInColumn(g.cards, targetX, cur.pos[1]); i >= 0 {
		g.Select(i)
	}
	return true // у края всё равно глотаем: иначе GTK унесёт клавишу в дефолтную
	// навигацию фокуса и проскроллит к чужому виджету (прыжок «в самый верх»)
}

// nearestInColumn — индекс карточки с X == targetX и вертикалью, ближайшей к y; -1 если нет.
// При равном расстоянии — меньший индекс (порядок обхода).
func nearestInColumn(cards []*Card, targetX, y int) int {
	best, bestDy := -1, 0
	for i, c := range cards {
		if c.pos[0] != targetX {
			continue
		}
		dy := c.pos[1] - y
		if dy < 0 {
			dy = -dy
		}
		if best == -1 || dy < bestDy {
			best, bestDy = i, dy
		}
	}
	return best
}
