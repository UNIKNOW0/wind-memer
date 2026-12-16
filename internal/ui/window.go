package ui

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	gdk "github.com/diamondburned/gotk4/pkg/gdk/v4"
	gio "github.com/diamondburned/gotk4/pkg/gio/v2"
	glib "github.com/diamondburned/gotk4/pkg/glib/v2"
	gtk "github.com/diamondburned/gotk4/pkg/gtk/v4"
	pango "github.com/diamondburned/gotk4/pkg/pango"

	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/layout"
	"github.com/fosio/memer/internal/paths"
	"github.com/fosio/memer/internal/thumbs"
	"github.com/fosio/memer/internal/tray"
)

// Response-коды диалога переименования тега (GtkDialog, §7.6).
const (
	dlgRespOK     = 1
	dlgRespCancel = 2
)

// App — главное окно (§7): шапка (поиск / ★ / сортировка / 🏷️ / 📁), сайдбар тегов,
// masonry-сетка, статус-панель.
type App struct {
	db     *db.DB
	gen    *thumbs.Generator // ленивая генерация превью для сетки (Thunar-style)
	roots  RootsAPI          // медиа-руты: диалог папок (§15)
	log    *slog.Logger
	hotkey string // глобальный хоткей (§12.5)
	tray   *tray.Service

	app    *gtk.Application
	window *gtk.ApplicationWindow

	searchEntry *gtk.SearchEntry
	starBtn     *gtk.ToggleButton // ★ тумблер: у gotk4 ToggleButton нет SetActive/IsActive — состояние ведём сами (CSS-класс "active")
	sortDrop    *gtk.DropDown
	sidebar     *gtk.Box
	grid        *Grid
	statusLabel *gtk.Label

	order          db.Order
	autoAdvance    bool // §9: после оценки — к следующей карточке (config.toml)
	ctrlHeld       bool // Ctrl удерживается (события Control_L/R; state в gotk4 v0.4.1 не несёт маски)
	sidebarVisible bool
	viewer         *Viewer  // полноэкранный просмотрщик (§11), открыт по Enter на карточке
	preview        *Preview // единый контроллер живых превью в сетке (In-Grid Focus Preview)

	// Автокомплит тегов (§8): popover с топ-10 по префиксу, навигация ↑/↓,
	// вставка Tab/Enter. Ключи обрабатываются на строке поиска и внутри popover.
	suggestPop  *gtk.Popover
	suggestBox  *gtk.Box
	suggestRows []*gtk.Button
	suggestTags []db.TagWithCount
	suggestSel  int // -1 = ничего не выбрано

	// Текущие строки сайдбара (§7.6): для пересборки после rename/delete тега.
	sidebarRows []*gtk.Button
}

// Run — запуск GTK-цикла с UI. Блокирует до закрытия окна.
func Run(database *db.DB, gen *thumbs.Generator, autoAdvance bool, hotkey string, log *slog.Logger, roots RootsAPI) int {
	if log == nil {
		log = slog.Default()
	}
	a := &App{db: database, gen: gen, log: log, autoAdvance: autoAdvance, roots: roots, hotkey: hotkey}
	a.app = gtk.NewApplication("org.fosio.memer", gio.ApplicationFlags(0))
	a.app.ConnectActivate(func() {
		a.log.Info("ui: activate")
		a.buildWindow()
	})
	// Только имя программы: GApplication сам парсит argv и не знает наши флаги (например --ui).
	code := a.app.Run(os.Args[:1])
	a.log.Info("ui: run returned", "code", code)
	return code
}

// buildWindow — сборка компоновки окна (§7). Вызывается из activate.
func (a *App) buildWindow() {
	if a.window != nil {
		return // одно окно на экземпляр приложения
	}

	applyCSS()
	a.loadState()

	// GtkApplicationWindow — стандартный способ привязки окна к приложению в GTK4:
	// само регистрируется в GApplication (цикл живёт, пока есть окна; закрытие
	// последнего завершает app). Обычный gtk.NewWindow() + AddWindow требует ещё и
	// явного Present(), иначе окно остаётся невидимым.
	a.window = gtk.NewApplicationWindow(a.app)
	a.window.SetTitle("memer")
	a.window.SetDefaultSize(1280, 800)
	a.window.ConnectCloseRequest(func() bool {
		a.saveState()
		if a.preview != nil {
			a.preview.Close() // стоп превью + unref GStreamer-пайплайна детерминированно
		}
		if a.tray != nil {
			a.tray.Stop()
			a.tray = nil
		}
		return false // стандартное поведение: GTK разрушает окно, приложение завершится само
	})

	// Верхняя панель (§7.1). Делается КОНТЕНТ-виджетом, а не titlebar: GTK4 в
	// полноэкранном режиме скрывает кастомный titlebar вместе с декорациями,
	// а контент остаётся — так меню не пропадает в fullscreen.
	top := gtk.NewBox(gtk.OrientationHorizontal, 8)
	top.AddCSSClass("topbar")

	a.searchEntry = gtk.NewSearchEntry()
	a.searchEntry.SetHExpand(true)
	a.searchEntry.SetPlaceholderText("Поиск: #кот…")
	a.searchEntry.ConnectSearchChanged(func() { a.onSearch() })
	top.Append(a.searchEntry)

	// Автокомплит тегов (§8): popover привязан к строке поиска; ↑/↓ — навигация,
	// Tab/Enter — вставка выбранного тега. Контроллеры на обеих поверхностях:
	// фокус может остаться в entry или перейти внутрь popover.
	a.suggestPop = gtk.NewPopover()
	a.suggestPop.SetParent(a.searchEntry)
	a.suggestBox = gtk.NewBox(gtk.OrientationVertical, 2)
	a.suggestBox.AddCSSClass("suggest")
	a.suggestPop.SetChild(a.suggestBox)
	kcSearch := gtk.NewEventControllerKey()
	kcSearch.ConnectKeyPressed(func(keyval uint, _ uint, _ gdk.ModifierType) bool {
		return a.onSuggestKey(keyval)
	})
	a.searchEntry.AddController(kcSearch)
	kcSuggest := gtk.NewEventControllerKey()
	kcSuggest.ConnectKeyPressed(func(keyval uint, _ uint, _ gdk.ModifierType) bool {
		return a.onSuggestKey(keyval)
	})
	a.suggestBox.AddController(kcSuggest)

	// ★ тумблер (§7.1): gotk4 не даёт программное состояние ToggleButton, поэтому
	// активный вариант подсвечиваем CSS-классом (восстановление — §7.2).
	a.starBtn = gtk.NewToggleButton()
	a.starBtn.AddCSSClass("star-toggle")
	a.starBtn.SetLabel("★")
	if a.order.RatingFirst {
		a.starBtn.AddCSSClass("active")
	}
	a.starBtn.ConnectClicked(func() {
		a.order.RatingFirst = !a.order.RatingFirst
		if a.order.RatingFirst {
			a.starBtn.AddCSSClass("active")
		} else {
			a.starBtn.RemoveCSSClass("active")
		}
		a.saveState()
		if a.grid != nil {
			a.grid.SetOrder(a.order)
		}
	})
	top.Append(a.starBtn)

	sortLabels := []string{"Недавно скопированные", "Новые файлы", "По имени", "По размеру"}
	a.sortDrop = gtk.NewDropDown(gtk.NewStringList(sortLabels), nil)
	a.sortDrop.SetSelected(uint(a.order.Secondary))
	a.sortDrop.ConnectActivate(func() {
		a.order.Secondary = db.SecondaryKey(a.sortDrop.Selected())
		a.saveState()
		if a.grid != nil {
			a.grid.SetOrder(a.order)
		}
	})
	top.Append(a.sortDrop)

	tagBtn := gtk.NewButton()
	tagBtn.SetLabel("🏷️")
	tagBtn.ConnectClicked(func() { a.toggleSidebar() })
	folderBtn := gtk.NewButton()
	folderBtn.SetLabel("📁")
	folderBtn.SetTooltipText("Папки с мемами")
	folderBtn.ConnectClicked(func() { a.openRootsDialog() })
	spacer := gtk.NewBox(gtk.OrientationHorizontal, 0) // расширяется: кнопки у правого края
	spacer.SetHExpand(true)
	top.Append(spacer)
	top.Append(folderBtn)
	top.Append(tagBtn)

	// Контент: сайдбар (скрыт по умолчанию, §7.6) + сетка.
	content := gtk.NewBox(gtk.OrientationHorizontal, 0)
	a.sidebar = a.buildSidebar()
	content.Append(a.sidebar)

	// onEdit (ПКМ по карточке) → диалог редактирования (§10).
	grid, scroller := NewGrid(a.db, a.gen, a.log, a.autoAdvance, a.showStatus,
		func(f db.File) { a.openEditDialog(f) })
	a.grid = grid
	scroller.SetHExpand(true)
	content.Append(scroller)

	// Полноэкранный просмотрщик (§11): Enter на выделенной карточке открывает его.
	a.viewer = NewViewer(a, grid)
	grid.SetOnOpen(func(f db.File) {
		a.preview.Suspend() // превью сетки принудительно останавливается (и не запускается при Step ←/→ в вьювере)
		a.viewer.Open(f)
	})

	// Живые превью в карточках (In-Grid Focus Preview): один контроллер на всю сетку —
	// зацикленное беззвучное видео / GIF/WebP/AVIF на сфокусированной карточке, старт
	// после паузы 150 мс; при уходе фокуса thumbnail восстанавливается.
	a.preview = NewPreview(grid, a.log)
	grid.SetPreview(a.preview)

	// Watchdog внешнего kill окна вьювера (Sway kill binding): без него звук продолжает
	// играть, а состояние «зависает» (v.win != nil), новый вьювер не открывается.
	// IsVisible() безопасен: Go-обёртка gotk4 держит C-объект за собой (toggle-ref).
	glib.TimeoutAdd(1000, func() bool { a.viewer.watchExternalKill(); return true })

	// Статус-панель (§7.5).
	statusBar := gtk.NewBox(gtk.OrientationHorizontal, 8)
	statusBar.AddCSSClass("statusbar")
	a.statusLabel = gtk.NewLabel("Ничего не выбрано")
	a.statusLabel.SetHAlign(gtk.AlignStart)
	// Длинное имя файла не должно растягивать окно за экран (§7.5): без
	// эллипсиса GtkLabel требует минимальную ширину = вся строка. Обрезаем
	// конец строки «…», а полный текст показываем в тултипе.
	a.statusLabel.SetEllipsize(pango.EllipsizeEnd)
	a.statusLabel.SetHExpand(true)
	statusBar.Append(a.statusLabel)

	root := gtk.NewBox(gtk.OrientationVertical, 0)
	content.SetVExpand(true)
	root.Append(top)
	root.Append(content)
	root.Append(statusBar)
	a.window.SetChild(root)

	// Хоткеи (§7.1, §13): Ctrl+F — фокус поиска; Ctrl+B / F9 — сайдбар;
	// F2 — диалог редактирования на выделенной карточке.
	//
	// ВАЖНО (gotk4 v0.4.1): аргумент state в ConnectKeyPressed приходит
	// мусором (строка-заглушка "ModifierType(0)"/"ControlMask", не битовая
	// маска), поэтому Ctrl отслеживаем сами по событиям Control_L/R.
	// Латиница-only матчинг ('b'/'f'): целевая аудитория — US-раскладка;
	// на русской раскладке физическая B/F даёт кириллические keyval'ы, и
	// сайдбар у них остаётся доступен через F9 (layout-independent).
	kc := gtk.NewEventControllerKey()
	kc.ConnectKeyPressed(func(keyval uint, _ uint, state gdk.ModifierType) bool {
		logKey("window", keyval, state)
		switch {
		case keyval == layout.KeyControlL, keyval == layout.KeyControlR:
			a.ctrlHeld = true
			return false // само Ctrl не глотаем
		case keyval == layout.KeyEscape:
			// §13: Esc в главном окне прячет его в трей, процесс продолжает работу.
			a.hideWindow()
			return true
		case keyval == layout.KeyF5:
			// §13: F5 — пересортировка сетки и полная сверка папок.
			a.rescan()
			return true
		case keyval == layout.KeyF9,
			keyval == 'b' && a.ctrlHeld:
			a.toggleSidebar()
			return true
		case keyval == 'f' && a.ctrlHeld:
			a.searchEntry.GrabFocus()
			return true
		case keyval == 'c' && a.ctrlHeld:
			// §12: Ctrl+C — скопировать выделенный файл (text/uri-list). Только в
			// клавиатурном режиме (фокус в сетке): в entry-виджетах (поиск, диалоги)
			// оставляем нативное копирование текста.
			if !a.grid.HasFocus() {
				return false
			}
			if f := a.selectedFile(); f != nil {
				a.copyToClipboard(*f)
			}
			return true // без выделения тоже глотаем: не пускать в дефолтную обработку
		case keyval == layout.KeyF2:
			// §10: диалог редактирования на выделенной карточке; без выделения
			// клавишу не глотаем (может пригодиться будущим виджетам).
			if f := a.selectedFile(); f != nil {
				a.openEditDialog(*f)
				return true
			}
			return false
		}
		return false
	})
	// Release Control_L/R — сброс ctrlHeld (иначе «залипший» Ctrl будет
	// срабатывать на одиночных «и»/«а»). Если окно потеряло фокус между
	// нажатием и отпусканием, событие уйдёт в другое окно — залипание снимет
	// следующее Control_L/R-нажатие (безобидно).
	kr := gtk.NewEventControllerKey()
	kr.ConnectKeyReleased(func(keyval uint, _ uint, _ gdk.ModifierType) {
		if keyval == layout.KeyControlL || keyval == layout.KeyControlR {
			a.ctrlHeld = false
		}
	})
	a.window.AddController(kr)
	a.window.AddController(kc)

	// Фокус на строке поиска при открытии окна (§7.1).
	a.searchEntry.GrabFocus()

	a.grid.Reload() // первый батч по 50 (§7.1)

	a.window.Present() // Отобразить окно, до этого пусто было

	a.startTray()

	a.log.Info("ui: window built")
}

// startTray — трей-иконка и глобальный хоткей (§12.5). Колбэки приходят из
// Win32-потока: всю работу с GTK переводим в main-loop через glib.IdleAdd.
func (a *App) startTray() {
	svc, err := tray.Start(tray.Options{
		IconPath: filepath.Join(paths.ExeDir(), "memer.ico"),
		Hotkey:   a.hotkey,
		Tip:      "memer",
		Logf:     func(format string, args ...any) { a.log.Warn(fmt.Sprintf(format, args...)) },
	}, tray.Callbacks{
		Show:   func() { glib.IdleAdd(func() bool { a.showWindow(); return false }) },
		Hide:   func() { glib.IdleAdd(func() bool { a.hideWindow(); return false }) },
		Toggle: func() { glib.IdleAdd(func() bool { a.toggleWindow(); return false }) },
		Quit:   func() { glib.IdleAdd(func() bool { a.quitApp(); return false }) },
	})
	if err != nil {
		a.log.Warn("tray", "err", err)
		return
	}
	a.tray = svc
	a.log.Info("tray: started", "hotkey", a.hotkey)
}

// showWindow — показать окно (трей, хоткей, пункт меню «Показать»).
func (a *App) showWindow() {
	if a.window == nil {
		return
	}
	a.window.SetVisible(true)
	a.window.Present()
	if a.searchEntry != nil {
		a.searchEntry.GrabFocus()
	}
}

// hideWindow — спрятать окно в трей (§12.5).
func (a *App) hideWindow() {
	if a.window == nil {
		return
	}
	a.window.SetVisible(false)
}

// toggleWindow — показать или спрятать окно.
func (a *App) toggleWindow() {
	if a.window == nil {
		return
	}
	if a.window.IsVisible() {
		a.hideWindow()
	} else {
		a.showWindow()
	}
}

// quitApp — выход из приложения (пункт трея «Выход»).
func (a *App) quitApp() {
	if a.window != nil {
		a.window.Close()
		return
	}
	if a.app != nil {
		a.app.Quit()
	}
}

// rescan — F5 (§13): пересортировка сетки и полная сверка папок.
func (a *App) rescan() {
	if a.roots == nil {
		return
	}
	if a.statusLabel != nil {
		a.statusLabel.SetLabel("Сканирование…")
	}
	a.roots.Rescan(func() {
		glib.IdleAdd(func() bool {
			if a.grid != nil {
				a.grid.Reload()
			}
			a.refreshTagRows()
			if a.statusLabel != nil {
				a.statusLabel.SetLabel("Готово")
			}
			return false
		})
	})
}

// buildSidebar — сайдбар тегов (§7.6): #tag (count) по частоте; клик → строка поиска,
// ПКМ → Переименовать/Удалить.
func (a *App) buildSidebar() *gtk.Box {
	box := gtk.NewBox(gtk.OrientationVertical, 2)
	box.AddCSSClass("sidebar")

	title := gtk.NewLabel("Теги")
	title.AddCSSClass("sidebar-title")
	box.Append(title)

	a.sidebar = box // refreshTagRows использует a.sidebar
	a.refreshTagRows()

	box.SetVisible(a.sidebarVisible) // скрыт по умолчанию (§7.6), состояние — из app_state (§7.2)
	return box
}

// refreshTagRows — пересборка строк тегов сайдбара (§7.6): #tag (count) по частоте.
// Клик — подстановка тега в строку поиска; ПКМ — контекстное меню (§7.6).
func (a *App) refreshTagRows() {
	for _, b := range a.sidebarRows {
		a.sidebar.Remove(b)
	}
	a.sidebarRows = nil

	tags, err := a.db.GetTagsWithCount()
	if err != nil {
		a.log.Warn("sidebar: tags", "err", err)
		return
	}
	for _, t := range tags {
		row := gtk.NewButton()
		row.AddCSSClass("tagrow")
		row.SetLabel(fmt.Sprintf("#%s (%d)", t.Name, t.Count))
		name, id := t.Name, t.ID
		row.ConnectClicked(func() { a.searchEntry.SetText("#" + name) })

		// ПКМ → контекстное меню (§7.6): каноничный GTK4-путь — жест клика,
		// слушающий только вторичную кнопку (SetButton(BUTTON_SECONDARY));
		// левые клики обрабатывает сам GtkButton (signal clicked).
		gc := gtk.NewGestureClick()
		gc.SetButton(gdk.BUTTON_SECONDARY)
		gc.ConnectPressed(func(_ int, _ float64, _ float64) {
			a.showTagMenu(row, id, name)
		})
		row.AddController(gc)

		a.sidebar.Append(row)
		a.sidebarRows = append(a.sidebarRows, row)
	}
}

// showTagMenu — контекстное меню тега по ПКМ (§7.6): Переименовать / Удалить.
func (a *App) showTagMenu(row *gtk.Button, id int64, name string) {
	menu := gtk.NewPopover()
	menu.SetParent(row)

	box := gtk.NewBox(gtk.OrientationVertical, 2)
	box.AddCSSClass("tagmenu")

	renameBtn := gtk.NewButton()
	renameBtn.SetLabel("Переименовать…")
	renameBtn.AddCSSClass("menu-item")
	renameBtn.ConnectClicked(func() {
		menu.Popdown()
		a.renameTagDialog(name)
	})
	box.Append(renameBtn)

	delBtn := gtk.NewButton()
	delBtn.SetLabel("Удалить")
	delBtn.AddCSSClass("menu-item")
	delBtn.ConnectClicked(func() {
		menu.Popdown()
		if err := a.db.DeleteTag(id); err != nil {
			a.log.Warn("delete tag", "name", name, "err", err)
			return
		}
		a.refreshTagRows()
		a.onSearch() // запрос мог содержать удалённый тег — пересчитываем результаты
	})
	box.Append(delBtn)

	menu.SetChild(box)
	menu.Show()
}

// renameTagDialog — диалог переименования тега (§7.6): Enter/OK — применить
// (RenameTag схлопывает дубликаты по COLLATE NOCASE), Esc/Отмена — закрыть.
func (a *App) renameTagDialog(oldName string) {
	dlg := gtk.NewDialog()
	dlg.SetTitle("Переименовать тег")
	dlg.SetModal(true)

	entry := gtk.NewEntry()
	entry.SetText(oldName)
	dlg.ContentArea().Append(entry)
	dlg.AddButton("Переименовать", dlgRespOK)
	dlg.AddButton("Отмена", dlgRespCancel)

	// Enter в поле — подтвердить (активация по умолчанию).
	entry.ConnectActivate(func() { dlg.Response(dlgRespOK) })

	responded := false // защита от двойного Response(1)
	dlg.ConnectResponse(func(resp int) {
		if resp == dlgRespOK && !responded {
			responded = true
			newName := strings.TrimSpace(entry.Text())
			if newName != "" && !strings.EqualFold(newName, oldName) {
				if err := a.db.RenameTag(oldName, newName); err != nil {
					a.log.Warn("rename tag", "from", oldName, "to", newName, "err", err)
				} else {
					a.refreshTagRows()
					a.onSearch() // запрос мог содержать старое имя тега
				}
			}
		}
		dlg.SetVisible(false) // закрыть: response из кнопок; Esc идёт через close-request
	})

	dlg.Show()
	entry.GrabFocus()
}

// toggleSidebar — показать/скрыть сайдбар (кнопка 🏷️, Ctrl+B / F9; §7.1, §7.6).
func (a *App) toggleSidebar() {
	if a.sidebar == nil {
		return
	}
	a.sidebarVisible = !a.sidebar.IsVisible()
	a.sidebar.SetVisible(a.sidebarVisible)
	logNote("sidebar visible=%v", a.sidebarVisible)
	if err := a.db.SetAppState("sidebar_visible", fmt.Sprint(a.sidebarVisible)); err != nil {
		a.log.Warn("save state: sidebar", "err", err)
	}
}

// onSearch — строка поиска изменилась (§8): FTS/LIKE-фильтр по запросу,
// обновление автокомплита тегов, статус «Ничего не найдено» при пустом результате.
func (a *App) onSearch() {
	if a.grid == nil {
		return
	}
	text := a.searchEntry.Text()
	a.grid.SetQuery(text)
	a.updateSuggest()
	if strings.TrimSpace(text) != "" && a.grid.Count() == 0 {
		a.statusLabel.SetLabel("Ничего не найдено")
	}
}

// loadState — восстановление состояния UI из app_state (§7.2).
func (a *App) loadState() {
	if v, ok, _ := a.db.GetAppState("rating_first"); ok && v == "1" {
		a.order.RatingFirst = true
	}
	if v, ok, _ := a.db.GetAppState("sort_secondary"); ok {
		var i int
		if _, err := fmt.Sscanf(v, "%d", &i); err == nil && i >= 0 && db.SecondaryKey(i) <= db.MaxSecondaryKey {
			a.order.Secondary = db.SecondaryKey(i)
		}
	}
	if v, ok, _ := a.db.GetAppState("sidebar_visible"); ok && v == "true" {
		a.sidebarVisible = true
	}
}

// saveState — сохранение состояния UI (§7.2): ★-тумблер, сортировка, видимость сайдбара.
func (a *App) saveState() {
	ratingFirst := ""
	if a.order.RatingFirst {
		ratingFirst = "1"
	}
	if err := a.db.SetAppState("rating_first", ratingFirst); err != nil {
		a.log.Warn("save state: rating_first", "err", err)
	}
	if err := a.db.SetAppState("sort_secondary", fmt.Sprint(int(a.order.Secondary))); err != nil {
		a.log.Warn("save state: sort", "err", err)
	}
	if a.sidebar != nil {
		if err := a.db.SetAppState("sidebar_visible", fmt.Sprint(a.sidebar.IsVisible())); err != nil {
			a.log.Warn("save state: sidebar", "err", err)
		}
	}
}

// selectedFile — файл выделенной карточки или nil (F2, §10).
func (a *App) selectedFile() *db.File {
	if a.grid == nil {
		return nil
	}
	return a.grid.SelectedFile()
}

// showStatus — статус-панель для выбранного файла (§7.5).
func (a *App) showStatus(f *db.File) {
	if f == nil || a.statusLabel == nil {
		return
	}
	parts := []string{displayName(*f)}
	switch f.MediaType {
	case db.MediaAudio, db.MediaVideo:
		parts = append(parts, formatDuration(f.Duration))
	default:
		if f.Width > 0 && f.Height > 0 {
			parts = append(parts, fmt.Sprintf("%d×%d", f.Width, f.Height))
		}
	}
	parts = append(parts, humanSize(f.FileSize)+" "+extOf(f.Filename))
	if f.Rating > 0 {
		parts = append(parts, "★ "+fmt.Sprint(f.Rating))
	}
	text := strings.Join(parts, "   |   ")
	a.statusLabel.SetLabel(text)
	a.statusLabel.SetTooltipText(text) // полный текст при обрезке по «…»
}
