package ui

import (
	gdk "github.com/diamondburned/gotk4/pkg/gdk/v4"
	gtk "github.com/diamondburned/gotk4/pkg/gtk/v4"
	pango "github.com/diamondburned/gotk4/pkg/pango"

	"github.com/fosio/memer/internal/db"
)

// Card — одна карточка сетки (§7.3–7.4): изображение или аудио-панель + бейдж рейтинга в углу.
type Card struct {
	button    *gtk.Button  // контейнер: клик/hover (классы "card", для аудио ещё "audio")
	badge     *gtk.Label   // бейдж рейтинга (видимость — через CSS)
	nameLabel *gtk.Label   // имя на аудио-панели (§7.4); nil у картинок
	pic       *gtk.Picture // картинка карточки: thumbnail / живой превью (In-Grid Focus Preview); nil у аудио
	audioBox  *gtk.Box     // аудио-панель: для resize при смене ширины колонки; nil у картинок
	file      db.File
	pos       [2]int // позиция в Fixed
	h         int    // высота карточки, px
}

// setSize — обновить размеры содержимого карточки при смене ширины колонки (§7.3 fluid).
func (c *Card) setSize(colWidth, h int) {
	c.h = h
	if c.pic != nil {
		c.pic.SetSizeRequest(colWidth, h)
	} else if c.audioBox != nil {
		c.audioBox.SetSizeRequest(colWidth, h)
	}
}

// buildCard собирает виджеты карточки: контент (превью или аудио-панель §7.4)
// + overlay с бейджем рейтинга по правому верхнему углу.
func (g *Grid) buildCard(f db.File, h, colWidth int) *Card {
	c := &Card{file: f}

	var content gtk.Widgetter
	if f.MediaType == db.MediaAudio {
		ab := g.audioPanel(c, f, h, colWidth) // c.nameLabel — для in-place обновления имени (§10)
		content = ab
		c.audioBox = ab // для setSize при смене ширины колонки (§7.3 fluid)
	} else {
		// GtkImage + SetPixelSize(N) рисует контент в квадрат N×N (letterbox):
		// на высоких карточках картинка оказывалась по центру с большими отступами,
		// а на низких — вылезала за слот и перекрывала соседей. GtkPicture вместо
		// этого масштабирует файл под выделенную область по content-fit: размер
		// пишем точно (ширина карточки × высота слота). Неполные карточки заполняются
		// идеально (аспект слота == аспекту картинки), ограниченные по высоте
		// (MaxCardHeight) — со скромными боковыми полями вместо искажения/обрезки.
		pic := gtk.NewPicture()
		if g.gen.Exists(f.FileHash) {
			pic.SetFilename(g.gen.Path(f.FileHash)) // кэш Фазы 4: <hash>.png
		} else {
			g.enqueueThumb(f, pic) // лениво (Thunar-style): превью подтянется по готовности
		}
		pic.SetContentFit(gtk.ContentFitContain)
		pic.AddCSSClass("thumb")
		pic.SetSizeRequest(colWidth, h)
		c.pic = pic // цель живого превью (In-Grid Focus Preview): paintable видео/анимации
		content = pic
	}

	badge := gtk.NewLabel(badgeText(f.Rating))
	badge.AddCSSClass("badge")
	badge.SetHAlign(gtk.AlignEnd)
	badge.SetVAlign(gtk.AlignStart)
	badge.SetMarginTop(6)
	badge.SetMarginEnd(8)

	overlay := gtk.NewOverlay()
	overlay.SetChild(content)
	overlay.AddOverlay(badge)

	c.button = gtk.NewButton()
	c.button.SetChild(overlay)
	c.button.AddCSSClass("card")
	if f.MediaType == db.MediaAudio {
		c.button.AddCSSClass("audio") // CSS: бейдж у аудио всегда видим (§7.4)
	}

	// ПКМ по карточке → «Редактировать…» (§10): каноничный GTK4-жест — клик с
	// BUTTON_SECONDARY (как у тегов сайдбара, Фаза 6). Читаем c.file в момент
	// клика: рейтинг/имя могли измениться после сборки карточки.
	gc := gtk.NewGestureClick()
	gc.SetButton(gdk.BUTTON_SECONDARY)
	gc.ConnectPressed(func(_ int, _ float64, _ float64) {
		if g.onEdit != nil {
			f := c.file
			g.onEdit(f)
		}
	})
	c.button.AddController(gc)

	c.badge = badge
	return c
}

// audioPanel — контент аудиокарточки (§7.4): 🎵 + имя крупным шрифтом, длительность.
// Имя сохраняется в c.nameLabel: после редактирования (§10) карточка обновляется
// in-place без пересборки.
func (g *Grid) audioPanel(c *Card, f db.File, h, colWidth int) *gtk.Box {
	box := gtk.NewBox(gtk.OrientationVertical, 6)
	box.AddCSSClass("audio-card")
	// Слот как у картинок (§7.4): без SetSizeRequest панель внутри GtkFixed
	// получает только natural size (два лейбла) — мелкий квадрат вместо карточки
	// 240×h, а длинное имя без ограничения ширины вылезало за колонку.
	box.SetSizeRequest(colWidth, h)

	// Блок «имя + длительность» по центру карточки по вертикали:
	// vexpand даёт блоку весь свободный слот, valign центрирует его внутри.
	content := gtk.NewBox(gtk.OrientationVertical, 6)
	content.SetVExpand(true)
	content.SetVAlign(gtk.AlignCenter)

	nameLabel := gtk.NewLabel(displayName(f))
	nameLabel.AddCSSClass("audio-name")
	nameLabel.SetEllipsize(pango.EllipsizeEnd)
	c.nameLabel = nameLabel
	content.Append(nameLabel)

	row := gtk.NewBox(gtk.OrientationHorizontal, 8)
	durLabel := gtk.NewLabel("🎵 " + formatDuration(f.Duration))
	durLabel.AddCSSClass("audio-dur")
	row.Append(durLabel)
	row.SetHAlign(gtk.AlignStart)
	content.Append(row)

	box.Append(content)
	return box
}
