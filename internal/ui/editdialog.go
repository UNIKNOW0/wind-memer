package ui

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	gdk "github.com/diamondburned/gotk4/pkg/gdk/v4"
	glib "github.com/diamondburned/gotk4/pkg/glib/v2"
	gtk "github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/layout"
)

// Response-коды диалога редактирования (§10).
const (
	editRespOK     = 1
	editRespCancel = 2
)

// openEditDialog — модальный диалог редактирования по F2 и ПКМ на карточке
// (§10): кастомное имя, реальное имя файла (физический os.Rename + БД),
// оценка 0–10, теги через пробел с автокомплитом. Enter — атомарная транзакция
// и закрытие; Esc/Отмена — без изменений.
func (a *App) openEditDialog(f db.File) {
	a.log.Info("edit dialog opened", "id", f.ID, "file", f.Filename)
	tags, err := a.db.GetTagsForFile(f.ID)
	if err != nil {
		a.log.Warn("edit dialog: tags", "id", f.ID, "err", err)
	}

	dlg := gtk.NewDialog()
	dlg.SetTitle("Редактирование")
	dlg.SetModal(true)

	box := gtk.NewBox(gtk.OrientationVertical, 4)
	box.AddCSSClass("editdialog")

	// Поле кастомного имени (§10): если кастомного имени нет — поле ПУСТОЕ
	// (пусто = в UI используется оригинальное имя файла), а не предзаполнено им.
	var customName string
	if f.DisplayName != nil {
		customName = *f.DisplayName
	}
	displayEntry := a.dialogField(box, "Кастомное имя (пусто — имя файла):", customName)
	filenameEntry := a.dialogField(box, "Имя файла на диске:", f.Filename)

	ratingLabel := gtk.NewLabel("Оценка (0–10):")
	ratingLabel.AddCSSClass("edit-label")
	box.Append(ratingLabel)
	// Оценка 0–10 (§10): SpinButton — штатный виджет, стрелки/колесо меняют
	// значение; Enter в нём не подключается (сохранение — через поля-Entry).
	ratingSpin := gtk.NewSpinButtonWithRange(0, 10, 1)
	ratingSpin.SetDigits(0)
	ratingSpin.SetValue(float64(f.Rating))
	box.Append(ratingSpin)

	tagsEntry := a.dialogField(box, "Теги (через пробел):", strings.Join(tags, " "))

	// Автокомплит тегов (§10): токен по курсору → топ-10 подходящих; ↑/↓ —
	// навигация, Tab/Enter — вставка «тег + пробел». Поле без '#' (в отличие от
	// строки поиска §8), поэтому префикс — любой непустой текущий токен.
	sug := newTagSuggest(a.db, a.log)
	sug.attach(tagsEntry)

	errLabel := gtk.NewLabel("")
	errLabel.AddCSSClass("edit-error")
	box.Append(errLabel)

	dlg.ContentArea().Append(box)
	dlg.AddButton("Сохранить", editRespOK)
	dlg.AddButton("Отмена", editRespCancel)

	// Enter в полях — сохранить (активация по умолчанию). SpinButton не
	// подключает activate: стрелки/колесо меняют значение, Enter там не нужен.
	for _, e := range []*gtk.Entry{displayEntry, filenameEntry, tagsEntry} {
		e.ConnectActivate(func() { dlg.Response(editRespOK) })
	}

	responded := false // защита от двойного Response(1): activate entry + default-активация
	dlg.ConnectResponse(func(resp int) {
		if resp == editRespOK && !responded {
			responded = true
			newF, err := a.applyEdit(f, displayEntry.Text(), filenameEntry.Text(), ratingSpin.ValueAsInt(), parseTags(tagsEntry.Text()))
			if err != nil {
				a.log.Warn("edit apply", "id", f.ID, "err", err)
				errLabel.SetText(err.Error()) // диалог остаётся открытым: поправить и Enter ещё раз
				return
			}
			dlg.SetVisible(false)
			if a.grid != nil {
				a.grid.UpdateFileInPlace(newF) // карточка, бейдж и статус — in-place (§10)
			}
			a.refreshTagRows() // счётчики тегов могли измениться (§7.6)
			return
		}
		dlg.SetVisible(false) // Отмена / Esc — без изменений (§10)
	})

	dlg.Show()
	displayEntry.GrabFocus()
}

// dialogField — подпись + Entry в диалоге редактирования (§10).
func (a *App) dialogField(box *gtk.Box, label, value string) *gtk.Entry {
	l := gtk.NewLabel(label)
	l.AddCSSClass("edit-label")
	box.Append(l)
	e := gtk.NewEntry()
	e.SetText(value)
	box.Append(e)
	return e
}

// tagSuggest — автокомплит тегов в поле диалога F2 (§10): текущий токен →
// топ-10 по префиксу; ↑/↓ — навигация, Tab/Enter — вставка «тег + пробел».
// Отличия от строки поиска §8: токены без '#', префикс — любой непустой токен;
// Enter без выбора НЕ перехватывается (default-активация entry = сохранить).
type tagSuggest struct {
	db    *db.DB
	log   *slog.Logger
	entry *gtk.Entry
	pop   *gtk.Popover
	box   *gtk.Box
	rows  []*gtk.Button
	tags  []db.TagWithCount
	sel   int // -1 = ничего не выбрано
}

func newTagSuggest(database *db.DB, log *slog.Logger) *tagSuggest {
	return &tagSuggest{db: database, log: log, sel: -1}
}

// attach — привязка к полю тегов. Сигнала «changed» у Entry в gotk4 v0.4.1 нет,
// поэтому обновление по каждому нажатию клавиши через IdleAdd: текстовое поле
// уже изменится, а callback выполнится в main-loop до отрисовки.
func (s *tagSuggest) attach(entry *gtk.Entry) {
	s.entry = entry
	s.pop = gtk.NewPopover()
	s.pop.SetParent(entry)
	s.box = gtk.NewBox(gtk.OrientationVertical, 2)
	s.box.AddCSSClass("suggest")
	s.pop.SetChild(s.box)

	// Контроллеры на поле И внутри popover: фокус может остаться в entry или
	// перейти внутрь (как у автокомплита строки поиска, §8).
	kc := gtk.NewEventControllerKey()
	kc.ConnectKeyPressed(func(keyval uint, _ uint, _ gdk.ModifierType) bool {
		if s.onKey(keyval) {
			return true
		}
		glib.IdleAdd(func() bool { s.update(); return false })
		return false // ввод/курсор — default-поведение entry
	})
	entry.AddController(kc)
	ks := gtk.NewEventControllerKey()
	ks.ConnectKeyPressed(func(keyval uint, _ uint, _ gdk.ModifierType) bool {
		return s.onKey(keyval)
	})
	s.box.AddController(ks)
}

// onKey — навигация и вставка из списка (§10). Без выбора Enter/Tab не
// перехватываются: Enter активирует entry → сохранить диалог.
func (s *tagSuggest) onKey(keyval uint) bool {
	if s.pop == nil || !s.pop.IsVisible() || len(s.tags) == 0 {
		return false
	}
	switch keyval {
	case layout.KeyUp:
		s.nav(-1)
		return true
	case layout.KeyDown:
		s.nav(+1)
		return true
	case layout.KeyTab, layout.KeyReturn:
		if s.sel >= 0 {
			s.insert(s.sel)
			return true
		}
		return false
	}
	return false
}

// update — текущий токен по курсору → топ-10 тегов по префиксу; пусто/нет
// совпадений — popover скрыт.
func (s *tagSuggest) update() {
	if s.pop == nil || s.entry == nil {
		return
	}
	r := []rune(s.entry.Text())
	start, end := tokenBounds(r, s.entry.Position())
	tok := string(r[start:end])
	if tok == "" {
		s.hide()
		return
	}
	tags, err := s.db.SearchTags(tok, 10)
	if err != nil {
		s.log.Warn("tag suggest", "prefix", tok, "err", err)
		s.hide()
		return
	}
	if len(tags) == 0 {
		s.hide()
		return
	}
	s.populate(tags)
	s.pop.Show()
}

func (s *tagSuggest) hide() {
	if s.pop != nil && s.pop.IsVisible() {
		s.pop.Popdown()
	}
	s.sel = -1
}

// populate — строки «#tag (count)» в popover (§10), класс .suggest-row общий с §8.
func (s *tagSuggest) populate(tags []db.TagWithCount) {
	for _, c := range s.rows {
		s.box.Remove(c)
	}
	s.tags = tags
	s.sel = -1
	s.rows = nil
	for i, t := range tags {
		row := gtk.NewButton()
		row.SetLabel(fmt.Sprintf("#%s (%d)", t.Name, t.Count))
		row.AddCSSClass("suggest-row")
		row.SetHAlign(gtk.AlignStart)
		idx := i
		row.ConnectClicked(func() { s.insert(idx) })
		s.box.Append(row)
		s.rows = append(s.rows, row)
	}
}

// nav — ↑/↓ по списку: от «без выбора» Down → первый, Up → последний; дальше
// циклически. Подсветка выбранной строки.
func (s *tagSuggest) nav(dir int) {
	n := len(s.tags)
	if n == 0 || !s.pop.IsVisible() {
		return
	}
	sel := s.sel
	switch {
	case sel < 0:
		if dir > 0 {
			sel = 0
		} else {
			sel = n - 1
		}
	default:
		sel = (sel + dir + n) % n
	}
	s.sel = sel
	for i, row := range s.rows {
		if i == s.sel {
			row.AddCSSClass("selected")
		} else {
			row.RemoveCSSClass("selected")
		}
	}
}

// insert — вставка тега из автокомплита (§10): текущий токен заменяется на
// «тег + пробел» (чтобы можно было продолжить ввод).
func (s *tagSuggest) insert(i int) {
	if i < 0 || i >= len(s.tags) {
		return
	}
	r := []rune(s.entry.Text())
	pos := s.entry.Position()
	start, end := tokenBounds(r, pos)
	inserted := s.tags[i].Name + " "
	s.hide() // до SetText: без мигания (IdleAdd сам пересчитает по новому тексту)
	s.entry.SetText(string(r[:start]) + inserted + string(r[end:]))
	s.entry.SetPosition(start + len([]rune(inserted)))
}

// parseTags — теги из поля ввода: разделитель — пробел, составные теги пишутся
// через «-» или «_» (§10). Повторяющиеся токены схлопываются.
func parseTags(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, tok := range strings.Fields(s) {
		if !seen[tok] {
			seen[tok] = true
			out = append(out, tok)
		}
	}
	return out
}

// applyEdit — Enter в диалоге (§10): при смене имени файла — физический os.Rename
// НА ДИСКЕ СНАЧАЛА (если БД после этого не успеет записать путь, следующая
// сверка/F5 восстановит запись по content-hash §6.1), затем атомарная транзакция
// ApplyFileEdit: display_name/rating/теги + новый путь в одном tx. Возвращает
// обновлённую запись для in-place обновления карточки.
func (a *App) applyEdit(f db.File, display string, filename string, rating int, tags []string) (db.File, error) {
	display = strings.TrimSpace(display)
	filename = strings.TrimSpace(filename)

	// Имя на диске — только basename: каталоги/абсолютные пути отбрасываем.
	safe := filepath.Base(filename)
	if safe == "" || safe == "." || safe == ".." || strings.ContainsRune(safe, 0) {
		return f, fmt.Errorf("имя файла на диске не может быть пустым")
	}

	newPath := "" // пусто — путь не меняем
	if safe != f.Filename {
		p, err := renameOnDisk(f.FilePath, safe)
		if err != nil {
			return f, err
		}
		newPath = p
	}

	if err := a.db.ApplyFileEdit(f.ID, display, rating, tags, newPath); err != nil {
		return f, err
	}
	fresh, err := a.db.GetFileByID(f.ID)
	if err != nil {
		return f, err
	}
	return fresh, nil
}

// renameOnDisk renames the file to a new base name in the same folder.
// Windows notes (AGENT.md §10): an existing target is refused; a case-only
// rename (cat.png → Cat.png) goes through a temporary name, because the file
// system is case-insensitive.
func renameOnDisk(oldPath, newName string) (string, error) {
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
