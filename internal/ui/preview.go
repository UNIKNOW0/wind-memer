package ui

import (
	"log/slog"
	"path/filepath"
	"runtime"
	"strings"

	gdk "github.com/diamondburned/gotk4/pkg/gdk/v4"
	gdkpixbuf "github.com/diamondburned/gotk4/pkg/gdkpixbuf/v2"
	glib "github.com/diamondburned/gotk4/pkg/glib/v2"
	gtk "github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/fosio/memer/internal/avif"
	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/player"
	"github.com/fosio/memer/internal/webp"
)

// previewDebounce — задержка старта превью сетки, мс: при зажатых стрелках и быстром
// пролистывании превью не запускается на промежуточных карточках; старт только если
// пользователь задержался на карточке дольше 150 мс.
const previewDebounce = 150

// Preview — единый контроллер живых предпросмотров в карточках сетки (In-Grid Focus Preview).
// Не плеер под каждую карточку: на всю сетку ровно один GStreamer-плеер (только видео,
// без звука) и покадровые декодеры (GIF — GdkPixbufAnimation, WebP — libwebpdemux,
// AVIF — libavif), которые временно подключаются к GtkPicture текущей сфокусированной
// карточки. Как только фокус уходит: стоп немедленно + в картинке восстанавливается
// статичный PNG-thumbnail из кэша. Статичные фото и аудио остаются статичными.
type Preview struct {
	grid *Grid
	log  *slog.Logger

	player *player.Player // no-audio + loop; nil = плагин недоступен → видео остаётся thumbnail'ом

	suspended bool // открыт полноэкранный вьювер: превью не запускается (Step ←/→ идёт через Grid.Select)

	// Debounce: таймер отложенного старта на карточке pending.
	pending glib.SourceHandle

	// Активное состояние превью (cur < 0 = не активно).
	cur       int               // индекс активной карточки в grid.cards
	pic       *gtk.Picture      // её картинка (paintable видео/анимации) — для Holds() и стопа
	hash      string            // FileHash активной карточки: восстановление thumbnail'а
	path      string            // FilePath активного видео: перезапуск по EOS (зацикливание)
	loopTimer glib.SourceHandle // повторяющийся 500 мс: опрос позиции для зацикливания
	animTimer glib.SourceHandle // one-shot таймер следующего кадра анимации
	pixIter   *gdkpixbuf.PixbufAnimationIter
	avDec     *avif.Decoder
	webDec    *webp.Decoder
	accum     int // накопленный объём кадров, GC по gcByteThreshold (общий с вьювером)
}

// NewPreview — контроллер превью сетки: один постоянный плеер на всю сетку.
func NewPreview(grid *Grid, log *slog.Logger) *Preview {
	p := &Preview{grid: grid, log: log, cur: -1}
	pl, err := player.New()
	if err != nil {
		log.Warn("preview: GStreamer недоступен — видео остаётся статичным", "err", err)
		return p // player = nil → работают только покадровые анимации
	}
	pl.Mute() // строго без звука: аудио → fakesink, устройства не инициализируются
	p.player = pl
	return p
}

// OnSelect — выделение перешло на карточку i (вызывается из Grid.Select: клик, стрелки,
// Home/End, auto-advance). Прежний превью останавливается немедленно; новый стартует
// после debounce в 150 мс. Только из main-loop.
func (p *Preview) OnSelect(i int) {
	if p.pending > 0 {
		glib.SourceRemove(p.pending)
		p.pending = 0
	}
	if p.suspended {
		return // открыт полноэкранный вьювер — превью не запускаем
	}
	c := p.cardAt(i)
	if c == nil || !previewable(c.file) {
		p.stopCurrent() // фокус на статичном фото/аудио: остановили, thumbnail восстановлен
		return
	}
	if i == p.cur && p.pic != nil {
		return // уже играет на этой карточке — продолжаем (повторный клик по той же)
	}
	p.stopCurrent() // немедленно снять старый (видео/анимация), затем ждать debounce
	p.pending = glib.TimeoutAdd(previewDebounce, func() bool {
		p.pending = 0
		if p.cur >= 0 || p.pic != nil {
			return false // в meantime превью уже запущено на другой карточке
		}
		p.start(i)
		return false
	})
}

// Suspend — пауза превью: открыт полноэкранный вьювер (Enter). Стоп + не запускать
// до Resume (Step ←/→ в вьювере идёт через Grid.Select и без флага запустил бы
// превью на сетке позади модального окна).
func (p *Preview) Suspend() {
	p.suspended = true
	p.Stop()
}

// Resume — вьювер закрыт: разрешаем запуск превью при следующем изменении выделения.
func (p *Preview) Resume() { p.suspended = false }

// Restore — возобновить превью на ТЕКУЩЕМ выделении без debounce (выход из полноэкранного
// вьювера: фокус остался на карточке, autoplay должен вернуться сам). Статичная/аудио
// карточка или пустое выделение — просто ничего не делаем.
func (p *Preview) Restore() {
	if p.suspended || p.grid == nil {
		return
	}
	c := p.cardAt(p.grid.selected)
	if c == nil || !previewable(c.file) {
		return
	}
	p.start(p.grid.selected)
}

// Stop — принудительный стоп превью сетки: открытие полноэкранного просмотрщика,
// скрытие/закрытие главного окна, перезагрузка сетки. Только из main-loop.
func (p *Preview) Stop() {
	p.stopCurrent()
}

// Close — стоп + освобождение GStreamer-пайплайна (закрытие окна).
func (p *Preview) Close() {
	p.Stop()
	if p.player != nil {
		p.player.Close() // stop + unref пайплайна
		p.player = nil
	}
}

// Holds — картинка сейчас является целью живого превью? Для воркеров thumbnail'ов:
// не затирает играющее видео/анимацию статичным файлом (finishThumbs).
func (p *Preview) Holds(pic *gtk.Picture) bool { return p.pic == pic }

// cardAt — карточка по индексу или nil (сетка могла пересобраться в meantime).
func (p *Preview) cardAt(i int) *Card {
	if i < 0 || i >= len(p.grid.cards) {
		return nil
	}
	return p.grid.cards[i]
}

// previewable — какие карточки получают живой превью (In-Grid Focus Preview):
// видео (без звука, зацикленно) и анимированные GIF/WebP/AVIF. Статичные фото и
// аудио остаются статичными (thumbnail / аудио-панель).
func previewable(f db.File) bool {
	switch f.MediaType {
	case db.MediaVideo:
		return true
	case db.MediaImage, db.MediaAnimatedImage:
		switch strings.ToLower(filepath.Ext(f.Filename)) {
		case ".gif", ".webp", ".avif":
			return true
		}
	default: // audio и прочее — превью нет
	}
	return false
}

// start — подключение превью к карточке i (вызывается после debounce).
func (p *Preview) start(i int) {
	c := p.cardAt(i)
	if c == nil || c.pic == nil || !previewable(c.file) {
		return // сетка пересобрана или статичная карточка — thumbnail остаётся как есть
	}
	p.cur, p.hash = i, c.file.FileHash
	p.accum = 0
	c.pic.SetVisible(true)
	if c.file.MediaType == db.MediaVideo {
		p.startVideo(c) // fallback при неудаче: cur/pic сброшены, thumbnail остаётся
		return
	}
	p.startAnimation(c) // статичный файл → false: thumbnail остаётся как есть
}

// startVideo — зацикленное беззвучное видео в картинке карточки (playbin + gtk4paintablesink).
func (p *Preview) startVideo(c *Card) {
	if p.player == nil || !p.player.AttachToPicture(c.pic) {
		p.cur, p.hash, p.pic = -1, "", nil // fallback: статичный thumbnail остаётся
		return
	}
	p.pic = c.pic
	p.path = c.file.FilePath
	logNote("preview: video started (muted, loop)", "path", p.path)
	p.player.Play(p.path)
	// GstPlayBin не имеет свойства loop — опрашиваем позицию каждые 500 мс и
	// перезапускаем файл по достижении конца (бесконечный цикл).
	p.loopTimer = glib.TimeoutAdd(500, func() bool { p.checkVideoLoop(); return true })
}

// checkVideoLoop — опрос каждые 500 мс: файл доиграл (EOS на шине) → перезапуск с
// начала. Только из main-loop; активен только пока видео играет.
func (p *Preview) checkVideoLoop() {
	if p.cur < 0 || p.pic == nil || p.player == nil || p.path == "" {
		return // превью остановлено в meantime
	}
	if !p.player.PollEOS() {
		return
	}
	// Тот же паттерн, что смена video→video во вьювере: сначала Stop() (GST_STATE_NULL —
	// старый пайплайн полностью разобран), затем Play. Смена uri на ЕЩЁ РАБОТАЮЩЕМ бине
	// из main-loop фризит: set_state ждёт распространения FLUSH через gtk4paintablesink,
	// а тот в этот момент сам зависит от главного цикла GTK (мёртвая петля).
	p.player.Stop()
	logNote("preview: video looped", "path", p.path)
	p.player.Play(p.path)
}

// startAnimation — GIF (GdkPixbufAnimation), WebP (libwebpdemux), AVIF (libavif): кадры в
// картинку карточки, тайминги из файла, зацикливание внутреннее. false = статичный файл →
// thumbnail остаётся как есть.
func (p *Preview) startAnimation(c *Card) bool {
	path := c.file.FilePath
	switch strings.ToLower(filepath.Ext(path)) {
	case ".avif":
		dec, err := avif.Open(path)
		if err != nil || dec.IsStatic() {
			if dec != nil {
				dec.Close()
			}
			return false
		}
		p.avDec = dec
	case ".webp":
		dec, err := webp.Open(path)
		if err != nil || dec.IsStatic() {
			if dec != nil {
				dec.Close()
			}
			return false
		}
		p.webDec = dec
	default: // .gif — нативная GdkPixbufAnimation (лоадер сам определяет, реальный ли это мультикадровый файл)
		anim, err := gdkpixbuf.NewPixbufAnimationFromFile(path)
		if err != nil || anim.IsStaticImage() {
			return false
		}
		p.pixIter = anim.Iter(nil) // nil = «сейчас», без привязки к системному времени
	}
	p.pic = c.pic
	logNote("preview: animation started", "path", path)
	switch {
	case p.avDec != nil:
		p.showAvFrame()
	case p.webDec != nil:
		p.showWebFrame()
	default:
		p.showPixFrame()
	}
	return true
}

// showPixFrame — текущий кадр в картинку и планирование следующего через задержку кадра.
func (p *Preview) showPixFrame() {
	if p.cur < 0 || p.pic == nil || p.pixIter == nil {
		return // превью остановлено в meantime
	}
	pb := p.pixIter.Pixbuf()
	if pb == nil {
		return
	}
	p.pic.SetPaintable(gdk.NewTextureForPixbuf(pb)) // старая текстура освобождается при Set
	delay := p.pixIter.DelayTime()                  // мс текущего кадра; <0 = анимация завершена (нет loop)
	if delay < 0 {
		return
	}
	if delay == 0 { // «как можно быстрее» → ~30 fps, чтобы не крутить main-loop
		delay = 34
	}
	p.animTimer = glib.TimeoutAdd(uint(delay), func() bool { p.tickPixFrame(); return false })
}

// tickPixFrame — следующий кадр (зацикливание внутреннее). Advance возвращает false, пока
// задержка текущего кадра не истекла → повторяем через 50 мс.
func (p *Preview) tickPixFrame() {
	if p.cur < 0 || p.pic == nil || p.pixIter == nil {
		return // превью остановлено в meantime
	}
	if !p.pixIter.Advance(nil) {
		p.animTimer = glib.TimeoutAdd(50, func() bool { p.tickPixFrame(); return false })
		return
	}
	p.showPixFrame()
}

// showAvFrame — следующий кадр AVIF в картинку и планирование следующего.
func (p *Preview) showAvFrame() {
	if p.cur < 0 || p.pic == nil || p.avDec == nil {
		return
	}
	rgba, w, h, ms, err := p.avDec.Next()
	if err != nil {
		p.log.Warn("preview: avif frame", "err", err) // стоп анимации: последний кадр остаётся
		return
	}
	p.pic.SetPaintable(rgbaTexture(rgba, w, h))
	// «Невидимая куча» cgo (общий с вьювером механизм): осиротевшие обёртки Bytes/текстур
	// доживают до Go-GC — давим сборку по байтовому порогу накопленных кадров.
	p.accum += w * h * 4
	if p.accum >= gcByteThreshold {
		runtime.GC()
		p.accum = 0
	}
	p.animTimer = glib.TimeoutAdd(uint(ms), func() bool { p.tickAvFrame(); return false })
}

// tickAvFrame — следующий кадр AVIF (зацикливание внутреннее).
func (p *Preview) tickAvFrame() {
	if p.cur < 0 || p.pic == nil || p.avDec == nil {
		return
	}
	p.showAvFrame()
}

// showWebFrame — следующий кадр WebP в картинку и планирование следующего.
func (p *Preview) showWebFrame() {
	if p.cur < 0 || p.pic == nil || p.webDec == nil {
		return
	}
	rgba, w, h, ms, err := p.webDec.Next()
	if err != nil {
		p.log.Warn("preview: webp frame", "err", err) // стоп анимации: последний кадр остаётся
		return
	}
	p.pic.SetPaintable(rgbaTexture(rgba, w, h))
	p.accum += w * h * 4
	if p.accum >= gcByteThreshold {
		runtime.GC()
		p.accum = 0
	}
	p.animTimer = glib.TimeoutAdd(uint(ms), func() bool { p.tickWebFrame(); return false })
}

// tickWebFrame — следующий кадр WebP (зацикливание внутреннее).
func (p *Preview) tickWebFrame() {
	if p.cur < 0 || p.pic == nil || p.webDec == nil {
		return
	}
	p.showWebFrame()
}

// stopCurrent — немедленный стоп активного превью (In-Grid Focus Preview): debounce- и
// кадровые таймеры, декодеры (avif/webp), GStreamer → GST_STATE_NULL; в картинке карточки
// восстанавливается статичный PNG-thumbnail из кэша. Вызывается только из main-loop.
func (p *Preview) stopCurrent() {
	if p.pending > 0 {
		glib.SourceRemove(p.pending)
		p.pending = 0
	}
	c := p.cardAt(p.cur) // карточка до сброса индекса: ей возвращаем thumbnail
	if p.animTimer > 0 {
		glib.SourceRemove(p.animTimer)
		p.animTimer = 0
	}
	if p.loopTimer > 0 {
		glib.SourceRemove(p.loopTimer)
		p.loopTimer = 0
	}
	avDec, webDec := p.avDec, p.webDec
	hash := p.hash // thumbnail восстанавливаем по хешу (карточка — через c выше)
	cur := p.cur
	p.cur, p.pic, p.hash, p.path = -1, nil, "", ""
	p.pixIter = nil // pixbuf-объекты освобождаются C-refcount'ом вместе с GC обёрток
	p.avDec, p.webDec = nil, nil // ← важно: иначе stale timer от AVIF/WebP вызовет Next() на закрытом декодере
	if avDec != nil {
		avDec.Close()
	}
	if webDec != nil {
		webDec.Close() // WebPAnimDecoderDelete + Unpin битстрима
	}
	p.accum = 0
	if p.player != nil {
		p.player.Stop() // пайплайн в GST_STATE_NULL: все его треды завершаются (NULL → no-op)
	}
	if c == nil || c.pic == nil || cur < 0 {
		return
	}
	c.pic.SetPaintable(nil) // снять paintable видео/анимации (своя ссылка синка остаётся у пайплайна)
	if p.grid.gen != nil && p.grid.gen.Exists(hash) {
		c.pic.SetFilename(p.grid.gen.Path(hash)) // обратно к статичному PNG-thumbnail из кэша
	}
	// Thumbnail ещё не сгенерирован — картинка остаётся пустой, пока воркер подтянет:
	// карточка всё ещё в thumbWaiters (finishThumbs допишет SetFilename).
}
