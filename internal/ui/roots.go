package ui

import (
	glib "github.com/diamondburned/gotk4/pkg/glib/v2"
	gtk "github.com/diamondburned/gotk4/pkg/gtk/v4"
	pango "github.com/diamondburned/gotk4/pkg/pango"

	"github.com/fosio/memer/internal/config"
	"github.com/fosio/memer/internal/paths"
)

// RootsAPI — media root management used by the roots dialog (AGENT.md §15).
// Rescan runs a full disk scan (F5) and calls done from a background goroutine.
type RootsAPI interface {
	Dirs() []string
	Add(dir string, done func()) error
	Remove(dir string, done func()) error
	Rescan(done func())
}

const (
	rootsResponseAccept = int(gtk.ResponseAccept)
	rootsResponseCancel = -6 // gtk.ResponseCancel
)

// openRootsDialog — диалог «Папки с мемами» (§15): список рутов, добавить
// (нативный выбор папки), удалить. Изменения сразу пишутся в config.toml.
func (a *App) openRootsDialog() {
	if a.roots == nil || a.window == nil {
		return
	}
	parent := &a.window.Window

	dlg := gtk.NewDialog()
	dlg.SetTitle("Папки с мемами")
	dlg.SetModal(true)
	dlg.SetTransientFor(parent)
	dlg.SetDefaultSize(560, 320)
	dlg.AddButton("Закрыть", int(gtk.ResponseClose))

	box := gtk.NewBox(gtk.OrientationVertical, 8)
	box.SetMarginTop(12)
	box.SetMarginBottom(12)
	box.SetMarginStart(12)
	box.SetMarginEnd(12)
	dlg.ContentArea().Append(box)

	hint := gtk.NewLabel("Папки, в которых memer ищет мемы:")
	hint.SetHAlign(gtk.AlignStart)
	box.Append(hint)

	list := gtk.NewBox(gtk.OrientationVertical, 4)
	box.Append(list)

	status := gtk.NewLabel("")
	status.SetHAlign(gtk.AlignStart)
	box.Append(status)

	addBtn := gtk.NewButtonWithLabel("Добавить папку…")
	box.Append(addBtn)

	// refresh пересобирает список рутов из текущего состояния.
	var refresh func()
	refresh = func() {
		for {
			child := list.FirstChild()
			if child == nil {
				break
			}
			list.Remove(child)
		}
		dirs := a.roots.Dirs()
		if len(dirs) == 0 {
			dirs = []string{a.defaultRoot()}
		}
		for _, d := range dirs {
			dir := d
			row := gtk.NewBox(gtk.OrientationHorizontal, 6)
			lbl := gtk.NewLabel(dir)
			lbl.SetHAlign(gtk.AlignStart)
			lbl.SetHExpand(true)
			lbl.SetEllipsize(pango.EllipsizeMiddle)
			lbl.SetTooltipText(dir)
			row.Append(lbl)

			del := gtk.NewButtonWithLabel("Удалить")
			del.ConnectClicked(func() {
				status.SetLabel("Сканирование…")
				err := a.roots.Remove(dir, func() {
					glib.IdleAdd(func() bool {
						status.SetLabel("")
						refresh()
						a.afterRootsChanged()
						return false
					})
				})
				if err != nil {
					status.SetLabel("Ошибка: " + err.Error())
				}
			})
			row.Append(del)
			list.Append(row)
		}
	}
	refresh()

	addBtn.ConnectClicked(func() {
		native := gtk.NewFileChooserNative("Выберите папку с мемами", parent,
			gtk.FileChooserActionSelectFolder, "Выбрать", "Отмена")
		native.SetModal(true)
		native.ConnectResponse(func(responseID int) {
			defer native.Destroy()
			if responseID != rootsResponseAccept {
				status.SetLabel("")
				return
			}
			file := native.File()
			if file == nil {
				return
			}
			dir := file.Path()
			if dir == "" {
				return
			}
			if config.ContainsDir(a.roots.Dirs(), dir) {
				status.SetLabel("Эта папка уже добавлена")
				return
			}
			status.SetLabel("Сканирование…")
			if err := a.roots.Add(dir, func() {
				glib.IdleAdd(func() bool {
					status.SetLabel("")
					refresh()
					a.afterRootsChanged()
					return false
				})
			}); err != nil {
				status.SetLabel("Ошибка: " + err.Error())
			}
		})
		native.Show()
	})

	dlg.ConnectResponse(func(int) { dlg.SetVisible(false) })
	dlg.Show()
}

// afterRootsChanged обновляет сетку и сайдбар после смены списка рутов.
func (a *App) afterRootsChanged() {
	if a.grid != nil {
		a.grid.Reload()
	}
	a.refreshTagRows()
}

// defaultRoot — рут по умолчанию для подписи, если список пуст.
func (a *App) defaultRoot() string {
	return paths.DefaultWorkDir()
}
