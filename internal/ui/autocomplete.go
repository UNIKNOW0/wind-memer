package ui

import (
	"fmt"
	"strings"
	"unicode"

	gtk "github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/layout"
)

// Автокомплит тегов (§8): при вводе '#' — popover с топ-10 подходящих тегов
// и счётчиками файлов; навигация ↑/↓, вставка выбранного по Tab или Enter.

// onSuggestKey — обработка клавиш автокомплита: вызывается из контроллеров
// строки поиска и содержимого popover (фокус может быть на любой из них).
func (a *App) onSuggestKey(keyval uint) bool {
	if a.suggestPop == nil || !a.suggestPop.IsVisible() || len(a.suggestTags) == 0 {
		return false // нет открытого списка — клавиши дефолтному поведению
	}
	switch keyval {
	case layout.KeyUp:
		a.suggestNav(-1)
		return true
	case layout.KeyDown:
		a.suggestNav(+1)
		return true
	case layout.KeyTab, layout.KeyReturn:
		if a.suggestSel >= 0 {
			a.insertSuggest(a.suggestSel)
			return true
		}
		return false // без выбора — дефолтное поведение ввода (Enter активирует entry)
	}
	return false
}

// updateSuggest — обновление автокомплита по текущему тексту (§8): токен,
// содержащий курсор и начинающийся с '#', → popover с топ-10 тегов по префиксу;
// одиночный '#' → топ-10 по частоте. Иначе popover скрыт.
func (a *App) updateSuggest() {
	if a.suggestPop == nil || a.searchEntry == nil {
		return
	}
	tok := tagTokenAt(a.searchEntry.Text(), a.searchEntry.Position())
	if tok == "" {
		a.hideSuggest()
		return
	}
	tags, err := a.db.SearchTags(tok[1:], 10) // '#' → prefix "": просто топ-10
	if err != nil || len(tags) == 0 {
		if err != nil {
			a.log.Warn("suggest: search tags", "err", err)
		}
		a.hideSuggest()
		return
	}
	a.populateSuggest(tags)
	a.suggestPop.Show()
}

// hideSuggest — закрыть popover и сбросить выбор.
func (a *App) hideSuggest() {
	if a.suggestPop != nil && a.suggestPop.IsVisible() {
		a.suggestPop.Popdown()
	}
	a.suggestSel = -1
}

// populateSuggest — строки тегов в popover: #tag (count), §8.
func (a *App) populateSuggest(tags []db.TagWithCount) {
	for _, c := range a.suggestRows {
		a.suggestBox.Remove(c)
	}
	a.suggestTags = tags
	a.suggestSel = -1
	a.suggestRows = nil
	for i, t := range tags {
		row := gtk.NewButton()
		row.SetLabel(fmt.Sprintf("#%s (%d)", t.Name, t.Count))
		row.AddCSSClass("suggest-row")
		row.SetHAlign(gtk.AlignStart)
		idx := i
		row.ConnectClicked(func() { a.insertSuggest(idx) })
		a.suggestBox.Append(row)
		a.suggestRows = append(a.suggestRows, row)
	}
}

// suggestNav — навигация ↑/↓ по списку (§8): от «без выбора» Down → первый,
// Up → последний; дальше циклически. Подсветка выбранной строки.
func (a *App) suggestNav(dir int) {
	n := len(a.suggestTags)
	if n == 0 || !a.suggestPop.IsVisible() {
		return
	}
	sel := a.suggestSel
	switch {
	case sel < 0: // без выбора — к краю в сторону нажатия
		if dir > 0 {
			sel = 0
		} else {
			sel = n - 1
		}
	default:
		sel = (sel + dir + n) % n
	}
	a.suggestSel = sel
	for i, row := range a.suggestRows {
		if i == a.suggestSel {
			row.AddCSSClass("selected")
		} else {
			row.RemoveCSSClass("selected")
		}
	}
}

// insertSuggest — вставка тега из автокомплита (§8): текущий #token заменяется
// на полный тег + пробел (чтобы можно было продолжить ввод).
func (a *App) insertSuggest(i int) {
	if i < 0 || i >= len(a.suggestTags) {
		return
	}
	text := a.searchEntry.Text()
	r := []rune(text)
	pos := a.searchEntry.Position()
	start, end := tokenBounds(r, pos)

	name := a.suggestTags[i].Name
	inserted := "#" + name + " "
	a.hideSuggest() // до SetText: без мигания (search-changed сам пересчитает)
	a.searchEntry.SetText(string(r[:start]) + inserted + string(r[end:]))
	a.searchEntry.SetPosition(start + len([]rune(inserted)))
}

// tagTokenAt — токен, содержащий позицию pos (индекс в rune'ах; границы —
// пробельные символы). Возвращает его, если он начинается с '#', иначе "".
func tagTokenAt(text string, pos int) string {
	r := []rune(text)
	if pos < 0 {
		pos = 0
	}
	if pos > len(r) {
		pos = len(r)
	}
	start, end := tokenBounds(r, pos)
	tok := string(r[start:end])
	if strings.HasPrefix(tok, "#") {
		return tok
	}
	return ""
}

// tokenBounds — границы [start, end) токена, содержащего позицию pos.
func tokenBounds(r []rune, pos int) (int, int) {
	start := pos
	for start > 0 && !unicode.IsSpace(r[start-1]) {
		start--
	}
	end := pos
	for end < len(r) && !unicode.IsSpace(r[end]) {
		end++
	}
	return start, end
}
