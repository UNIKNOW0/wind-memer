package ui

import (
	"bytes"
	"fmt"
	"image"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	gdk "github.com/diamondburned/gotk4/pkg/gdk/v4"
	gdkpixbuf "github.com/diamondburned/gotk4/pkg/gdkpixbuf/v2"
	glib "github.com/diamondburned/gotk4/pkg/glib/v2"
	gtk "github.com/diamondburned/gotk4/pkg/gtk/v4"
	"golang.org/x/image/draw"

	"github.com/fosio/memer/internal/avif"
	"github.com/fosio/memer/internal/clipboard"
	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/layout"
	"github.com/fosio/memer/internal/player"
	"github.com/fosio/memer/internal/thumbs"
	"github.com/fosio/memer/internal/webp"
)

// Viewer — модальный полноэкранный просмотрщик (§11): отдельное окно поверх
// главного (transient + modal), Fullscreen. Картинки/анимированные → gtk.Picture
// полноразмером; видео/аудио → нативный gtk.Video с автозапуском (GStreamer,
// аппаратное декодирование по окружению; без HTTP-серверов и CPU-буферов).
//
// Ключи (§13): Enter/Esc — закрыть, ←/→ — prev/next в текущем порядке сетки
// (выделение в сетке следует за просмотрщиком), Ctrl+C — скопировать файл.
type Viewer struct {
	app       *App
	grid      *Grid
	log       *slog.Logger
	win       *gtk.Window // окно просмотрщика; nil = закрыт
	presented bool        // Present() выполнен: до этого IsVisible() ложно — окно считаем живым
	slot      *gtk.Box    // контейнер контента (чёрный фон)
	pic       *gtk.Picture
	player    *player.Player // GStreamer playbin + gtk4paintablesink; nil = недоступен (видео статично)
	ctrlHeld  bool           // gotk4 v0.4.1 не несёт модификаторов в state — считаем по Control_L/R (как в окне, Фаза 7)

	// Нативная анимация (§11+): GIF/WebP — GdkPixbufAnimation (кадры по требованию на C-уровне),
	// WebP — libwebpdemux, анимированный AVIF — libavif (потоковый декод: в RAM только
	// текущий кадр). Тайминги всех путей — из самого файла.
	pixAnim          *gdkpixbuf.PixbufAnimation
	pixIter          *gdkpixbuf.PixbufAnimationIter
	avDec            *avif.Decoder     // nil = AVIF-анимация не активна
	webDec           *webp.Decoder     // nil = WebP-анимация не активна
	accumulatedBytes int               // накопленный объём декодированных кадров для GC по байтовому порогу
	animTimer        glib.SourceHandle // one-shot таймер следующего кадра (пересоздаётся в showPixFrame/showAvFrame/showWebFrame)
}

// NewViewer — просмотрщик для окна приложения и его сетки.
func NewViewer(app *App, grid *Grid) *Viewer {
	return &Viewer{app: app, grid: grid, log: app.log}
}

// Open — открыть полноэкранный просмотрщик для файла f (§11). Вызывается из
// main-loop (Enter на выделенной карточке); повторный вызов при открытом окне игнорируется.
func (v *Viewer) Open(f db.File) {
	if v.win != nil {
		if v.winAlive() {
			return // уже открыт: повторный Enter закрывает (обработчик onKey), а не «открывает заново»
		}
		// Окно убито извне (Sway kill binding): чистим состояние (плеер, превью) и открываем новое.
		v.closeWindow(false)
	}

	win := gtk.NewWindow()
	v.app.app.AddWindow(win) // отслеживание GApplication: цикл живёт, пока есть окна (главное остаётся)
	// ApplicationWindow вкладывает Window по значению — transient-родитель берём из вложенного поля.
	win.SetTransientFor(&v.app.window.Window)
	win.SetModal(true) // §11: модальный — сетка не реагирует, пока просмотрщик открыт
	win.SetTitle("memer")

	// Контент: оба виджета живут всё время просмотра; переключение между
	// картинкой и видео — через SetFilename/SetVisible (без пересоздания:
	// уничтожение играющего gtk.Video по Go-GC было бы недетерминированным).
	v.slot = gtk.NewBox(gtk.OrientationHorizontal, 0)
	v.slot.AddCSSClass("viewer-slot") // чёрный фон (§11)

	v.pic = gtk.NewPicture()
	v.pic.SetContentFit(gtk.ContentFitContain) // letterbox без искажения
	v.pic.SetHExpand(true)
	v.pic.SetVExpand(true)
	v.pic.SetVisible(false)

	// §11+: лёгкий GStreamer-плеер (playbin + gtk4paintablesink): видео рисуется в тот же v.pic,
	// что и картинки; жёсткий стоп — Stop() → GST_STATE_NULL. Без GtkVideo: его glimagesink
	// оставляет зомби-треды gstglcontext/gldisplay-event на каждое видео.
	if pl, err := player.New(); err != nil {
		logNote("viewer: GStreamer-плеер недоступен (%s) — видео показывается статично", err)
	} else {
		v.player = pl
	}

	v.slot.Append(v.pic)
	win.SetChild(v.slot)
	v.win = win

	// Ключи (§13): контроллеры и на окне, и на slot (фокус может быть где угодно;
	// двойная обработка исключена — innermost обработчик глотает событие).
	h := func(keyval uint, _ uint, state gdk.ModifierType) bool {
		logKey("viewer", keyval, state)
		return v.onKey(keyval)
	}
	kcWin := gtk.NewEventControllerKey()
	kcWin.ConnectKeyPressed(h)
	win.AddController(kcWin)
	kcSlot := gtk.NewEventControllerKey()
	kcSlot.ConnectKeyPressed(h)
	v.slot.AddController(kcSlot)

	// Release Control_L/R — сброс ctrlHeld (как в главном окне, Фаза 7).
	kd := gtk.NewEventControllerKey()
	kd.ConnectKeyReleased(func(keyval uint, _ uint, _ gdk.ModifierType) {
		if keyval == layout.KeyControlL || keyval == layout.KeyControlR {
			v.ctrlHeld = false
		}
	})
	win.AddController(kd)

	win.SetDefaultSize(1280, 720) // fallback, если WM откажет в fullscreen
	win.Fullscreen()              // §11: полноэкранный режим (WM применяет при map)
	// slot — focusable ещё до маппинга: фокус должен иметь куда попасть сразу.
	v.slot.SetCanFocus(true)
	v.showFile(f) // контент готов к моменту отображения окна
	win.Present()
	v.presented = true // дальше живость окна проверяем по IsVisible() (внешний kill → невидимо)
	v.slot.GrabFocus() // ключи гарантированно доходят до контроллера

	v.log.Info("viewer: opened", "path", f.FilePath, "type", f.MediaType)
}

// showFile — контент просмотрщика для файла (§11): картинка → Picture (анимированные GIF/WebP
// — pixbuf-анимация, AVIF — libavif), видео/аудио → Video.
func (v *Viewer) showFile(f db.File) {
	v.stopAnimations() // смена файла: таймер, объекты старой анимации и GC (внутри stopAnimations)
	switch f.MediaType {
	case db.MediaVideo, db.MediaAudio:
		// §11+: GStreamer playbin + gtk4paintablesink — видео рисуется в v.pic (тот же виджет,
		// что и картинки); жёсткий стоп через Stop() → GST_STATE_NULL. Аудио: звук идёт,
		// картинка — статичная обложка.
		if v.player == nil {
			v.showStaticImage(f) // плеер недоступен (нет плагина): первый кадр статично
			break
		}
		v.stopMedia() // video-to-video: NULL-состояние предыдущего файла перед новым
		switch f.MediaType {
		case db.MediaVideo:
			if !v.player.AttachToPicture(v.pic) {
				v.log.Warn("viewer: attach video paintable failed")
			}
			v.player.Play(f.FilePath)
			v.pic.SetVisible(true)
		default: // аудио (.opus/.mp3): звук играет, в v.pic — статичная обложка
			v.player.Play(f.FilePath)
			v.showStaticImage(f)
		}
	default: // image / animated_image (§11): полноразмерная картинка; GIF/WebP/AVIF — с нативной анимацией
		v.stopMedia() // жёстко остановить GStreamer-пайплайн (GST_STATE_NULL)
		switch {
		case v.startAvifAnimation(f.FilePath):
			v.win.SetTitle(displayName(f))
		case v.startWebpAnimation(f.FilePath):
			v.win.SetTitle(displayName(f))
		case v.startPixbufAnimationByExt(f):
			v.win.SetTitle(displayName(f)) // контекст без декораций окна
		default:
			// png/jpg — нативно; gif/webp/avif и пр. — первый кадр (DecodeAny/ffmpegthumbnailer).
			v.showStaticImage(f)
		}
	}
	logNote("viewer: show %s (%s)", f.Filename, f.MediaType)
}

// startPixbufAnimationByExt — GIF по расширению, НЕ по media_type из БД (лоадер сам
// определяет, реальный ли это мультикадровый файл). WebP и AVIF идут нативными путями
// (libwebpdemux / libavif) выше в цепочке showFile. Статичный файл/чужое содержимое →
// false → вызывающий показывает первый кадр.
func (v *Viewer) startPixbufAnimationByExt(f db.File) bool {
	if strings.ToLower(filepath.Ext(f.Filename)) != ".gif" {
		return false
	}
	if !v.startPixbufAnimation(f.FilePath) {
		v.log.Debug("viewer: pixbuf animation unavailable → static first frame", "path", f.FilePath, "type", f.MediaType)
		return false
	}
	return true
}

// startAvifAnimation — анимированный AVIF через libavif (§11+): кадры декодируются по одному
// под запросом (в RAM только текущий кадр), тайминги — из файла, зацикливание внутреннее
// (Reset). false = не .avif / ошибка загрузки / статичный файл → вызывающий показывает первый кадр.
func (v *Viewer) startAvifAnimation(path string) bool {
	if strings.ToLower(filepath.Ext(path)) != ".avif" {
		return false
	}
	dec, err := avif.Open(path)
	if err != nil || dec.IsStatic() {
		if dec != nil {
			dec.Close()
		}
		v.log.Debug("viewer: avif animation unavailable → static first frame", "path", path, "err", err)
		return false
	}
	v.avDec = dec
	v.accumulatedBytes = 0 // новый файл → новый отсчёт байтового порога GC
	v.pic.SetVisible(true)
	logNote("viewer: avif animation started (libavif)")
	v.showAvFrame()
	return true
}

// startWebpAnimation — анимированный WebP через libwebpdemux (§11+): кадры декодируются по
// одному в переиспользуемый RGBA8-холст (libwebp сам блендит, SIMD), тайминги per-frame из
// файла, зацикливание внутреннее (Reset). false = не .webp / ошибка / статичный файл →
// вызывающий показывает первый кадр.
func (v *Viewer) startWebpAnimation(path string) bool {
	if strings.ToLower(filepath.Ext(path)) != ".webp" {
		return false
	}
	dec, err := webp.Open(path)
	if err != nil || dec.IsStatic() {
		if dec != nil {
			dec.Close()
		}
		v.log.Debug("viewer: webp animation unavailable → static first frame", "path", path, "err", err)
		return false
	}
	v.webDec = dec
	v.accumulatedBytes = 0 // новый файл → новый отсчёт байтового порога GC
	v.pic.SetVisible(true)
	logNote("viewer: webp animation started (libwebpdemux)")
	v.showWebFrame()
	return true
}

// showWebFrame — следующий кадр в текстуру и планирование следующего через задержку
// показанного кадра. One-shot таймер, как в AVIF/pixbuf-путях.
func (v *Viewer) showWebFrame() {
	rgba, w, h, ms, err := v.webDec.Next()
	if err != nil {
		v.log.Warn("viewer: webp frame", "err", err) // стоп анимации: последний кадр остаётся
		return
	}
	v.pic.SetPaintable(rgbaTexture(rgba, w, h))
	// «Невидимая куча» cgo (общий счётчик с AVIF-путём): осиротевшие обёртки Bytes/текстур
	// доживают до Go-GC — давим сборку по байтовому порогу накопленных кадров.
	v.accumulatedBytes += w * h * 4
	if v.accumulatedBytes >= gcByteThreshold {
		runtime.GC()
		v.accumulatedBytes = 0
	}
	v.animTimer = glib.TimeoutAdd(uint(ms), func() bool { v.tickWebFrame(); return false })
}

// tickWebFrame — следующий кадр (зацикливание внутреннее в декодере). Только из main-loop.
func (v *Viewer) tickWebFrame() {
	if v.win == nil || v.webDec == nil {
		return // просмотрщик закрыт или анимация остановлена в meantime
	}
	v.showWebFrame()
}

// showAvFrame — следующий кадр в текстуру и планирование следующего через задержку показанного
// кадра. One-shot таймер, как в pixbuf-пути.
func (v *Viewer) showAvFrame() {
	rgba, w, h, ms, err := v.avDec.Next()
	if err != nil {
		v.log.Warn("viewer: avif frame", "err", err) // стоп анимации: последний кадр остаётся
		return
	}
	v.pic.SetPaintable(rgbaTexture(rgba, w, h))
	// «Невидимая куча» cgo: память кадра живёт по C-стороне (обёртки Bytes/текстуры), Go GC
	// её не видит и может не запускаться часами — финализаторы g_object_unref не сработают.
	// Давим сборку по байтовому порогу, чтобы осиротевшие обёртки освобождались в такт проигрыванию.
	v.accumulatedBytes += w * h * 4
	if v.accumulatedBytes >= gcByteThreshold {
		runtime.GC()
		v.accumulatedBytes = 0
	}
	v.animTimer = glib.TimeoutAdd(uint(ms), func() bool { v.tickAvFrame(); return false })
}

// tickAvFrame — следующий кадр (зацикливание внутреннее в декодере). Только из main-loop.
func (v *Viewer) tickAvFrame() {
	if v.win == nil || v.avDec == nil {
		return // просмотрщик закрыт или анимация остановлена в meantime
	}
	v.showAvFrame()
}

// showStaticImage — статичная картинка в Picture (§11): png/jpg нативно через GdkPixbuf,
// остальные форматы (gif/webp/avif) — Go-декод первого кадра → GdkTexture.
func (v *Viewer) showStaticImage(f db.File) {
	if err := v.showImage(f); err != nil {
		v.log.Warn("viewer: image load failed", "path", f.FilePath, "err", err)
		v.win.SetTitle("Не удалось загрузить: " + displayName(f))
	} else {
		v.win.SetTitle(displayName(f)) // контекст без декораций окна
	}
	v.pic.SetVisible(true)
}

// showImage — полноразмерная картинка в Picture (§11). png/jpg — нативно через
// GdkPixbuf (встроенные лоадеры всегда есть); остальные форматы (gif/webp/avif и т.п.)
// pixbuf не знает — Go-декод первого кадра → GdkTexture.
func (v *Viewer) showImage(f db.File) error {
	switch strings.ToLower(filepath.Ext(f.Filename)) {
	case ".png", ".jpg", ".jpeg":
		v.pic.SetFilename(f.FilePath)
		return nil
	default:
		tex, err := imageTexture(f)
		if err != nil {
			return err
		}
		v.pic.SetPaintable(tex) // переключает источник: file → paintable (и обратно в SetFilename)
		return nil
	}
}

// imageTexture — картинка, которую GdkPixbuf не загрузит (gif/webp/avif): Go-декод
// первого кадра → GdkMemoryTexture. Fallback — ffmpegthumbnailer на полную ширину (§4:
// нативные декодеры не берут webp/avif-анимацию и пр.; ffmpegthumbnailer читает по содержимому через libav).
func imageTexture(f db.File) (gdk.Paintabler, error) {
	if img := thumbs.DecodeAny(f.FilePath); img != nil {
		return textureFromImage(img), nil
	}
	tmp, err := os.CreateTemp("", "memer-viewer-*.png")
	if err != nil {
		return nil, fmt.Errorf("imageTexture: temp file: %w", err)
	}
	tmp.Close()
	defer os.Remove(tmp.Name())

	args := []string{"-i", f.FilePath, "-o", tmp.Name(), "-c", "png"}
	if f.Width > 0 {
		args = append(args, "-s", fmt.Sprint(f.Width)) // полная ширина, а не дефолтные 200px
	}
	if out, err := exec.Command("ffmpegthumbnailer", args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("imageTexture: ffmpegthumbnailer: %v: %s", err, bytes.TrimSpace(out))
	}
	tex, err := gdk.NewTextureFromFilename(tmp.Name()) // закодированный PNG — pixbuf понимает
	if err != nil {
		return nil, fmt.Errorf("imageTexture: texture from png: %w", err)
	}
	return tex, nil
}

// rgbaTexture — сырые RGBA8 (stride w*4) → GdkMemoryTexture напрямую из памяти, без
// промежуточной GdkPixbuf: раньше было три полноразмерные C-копии на кадр (Bytes → Pixbuf →
// cairo-поверхность текстуры), теперь две (Bytes + внутренняя копия самой MemoryTexture при
// создании — gdk_memory_texture_new копирует данные). Старая текстура освобождается сразу
// по refcount'у при SetPaintable; обёртка Bytes осиротевает и доживает до GC.
func rgbaTexture(rgba []byte, w, h int) *gdk.MemoryTexture {
	return gdk.NewMemoryTexture(w, h, gdk.MemoryR8G8B8A8, glib.NewBytes(rgba), uint(w*4))
}

// textureFromImage — Go-изображение → GdkMemoryTexture (сырые RGBA-данные).
func textureFromImage(img image.Image) *gdk.MemoryTexture {
	b := img.Bounds()
	rgba, ok := img.(*image.RGBA)
	if !ok {
		rgba = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src) // любой color model → RGBA
	}
	return rgbaTexture(rgba.Pix, b.Dx(), b.Dy())
}

// onKey — клавиши просмотрщика (§13). Вызывается из main-loop.
func (v *Viewer) onKey(keyval uint) bool {
	if v.win == nil {
		return false // окно уже закрыто: чужие события игнорируем
	}
	switch {
	case keyval == layout.KeyControlL, keyval == layout.KeyControlR:
		v.ctrlHeld = true
		return false // само Ctrl не глотаем
	case keyval == 'c' && v.ctrlHeld: // §13: Ctrl+C в контексте «Zoom» — скопировать файл
		if f := v.grid.SelectedFile(); f != nil {
			v.app.copyToClipboard(*f)
		}
		return true
	case keyval == layout.KeyReturn: // §11: повторное нажатие Enter закрывает просмотрщик
		v.close()
		return true
	case keyval == layout.KeyEscape: // §13: Esc — вернуться в сетку
		v.close()
		return true
	case keyval == layout.KeyLeft: // §11: предыдущий файл в текущем порядке сетки
		if f := v.grid.Step(-1); f != nil {
			v.showFile(*f)
		}
		return true
	case keyval == layout.KeyRight: // §11: следующий файл (у края — догрузка батча, Grid.Step)
		if f := v.grid.Step(1); f != nil {
			v.showFile(*f)
		}
		return true
	}
	return false
}

// close — закрыть просмотрщик (§13): окно уничтожается вместе с контентом
// (gtk.Video останавливает пайплайн при dispose), фокус возвращается в сетку.
// clearVideo — полное уничтожение видео-виджета и его пайплайна GStreamer.
// Эмпирика (GTK 4.22): сам Remove из контейнера пайплайн НЕ убивает (треды demux/decode/audio
// живут вечно) — нужно сначала снять файл: GTK отпускает внутренний media stream, и только
// затем dispose виджета завершает треды. ВАЖНО: никогда не вызывать MediaStream() — cgo-аксессор
// gotk4 добавляет лишний g_object_ref, который держит стрим (и пайплайн) в живых навсегда.
// gcByteThreshold — порог накопленного объёма кадров для принудительного GC: 60 МБ. По
// байтам, а не по счётчику кадров: маленькие WebP не дергают GC лишний раз, тяжёлые 4K
// кадры не доводят кучу до гигабайта мусора.
const gcByteThreshold = 60 * 1024 * 1024 // 60 MB

// stopMedia — жёсткая остановка GStreamer: пайплайн в GST_STATE_NULL, все его треды завершаются.
func (v *Viewer) stopMedia() {
	if v.player != nil {
		v.player.Stop()
	}
}

// winAlive — окно просмотрщика живо. WM может уничтожить его извне (Sway kill binding):
// C-объект при этом НЕ умирает полностью (Go-обёртка gotk4 держит toggle-ref), поэтому
// запрос IsVisible() безопасен; после внешнего kill окно снимается с отображения → false.
// До Present() видимость асинхронная — считаем окно живым по флагу, чтобы двойной Enter
// не «убил» только что созданное окно.
func (v *Viewer) winAlive() bool {
	if v.win == nil {
		return false
	}
	if !v.presented {
		return true // ещё не мапилось: IsVisible() ложно, но окно наше и живое
	}
	return v.win.IsVisible()
}

// watchExternalKill — watchdog (раз в секунду из main-loop): окно убито извне → звук
// продолжает играть, а состояние «зависает» (v.win != nil). Чистим без Destroy:
// win.Destroy() на уже уничтоженном извне окне = assertion.
func (v *Viewer) watchExternalKill() {
	if v.win != nil && !v.winAlive() {
		logNote("viewer: window killed externally, cleaning up")
		v.closeWindow(false)
	}
}

// close — закрыть просмотрщик (§13): окно живо (наш Esc/Enter) → Destroy.
func (v *Viewer) close() {
	if v.win != nil && !v.winAlive() {
		v.closeWindow(false) // убито извне в meantime: чистим без Destroy
		return
	}
	v.closeWindow(true)
}

// closeWindow — cleanup просмотрщика. destroy=true — окно живо, вызываем win.Destroy();
// false — окно уже уничтожено внешне: Destroy не трогаем (assertion), mёртвые виджеты
// (pic) не используем. Идемпотентно.
func (v *Viewer) closeWindow(destroy bool) {
	if v.win == nil {
		return
	}
	win := v.win
	v.presented = false
	if !destroy {
		v.pic = nil // мёртвый виджет: stopAnimations не вызовет по нему SetPaintable
	}
	v.stopAnimations()
	if v.player != nil {
		v.player.Close() // stop + unref пайплайна — иначе звук играет и треды живут после kill'а
		v.player = nil
	}
	v.win, v.slot, v.pic = nil, nil, nil
	logNote("viewer: closed")
	if destroy {
		win.Destroy() // детерминированное освобождение (включая pipeline видео)
	}
	v.grid.GrabFocus() // клавиатурный режим снова в сетке (§11)
	if v.app.preview != nil {
		v.app.preview.Resume()
		v.app.preview.Restore() // autoplay возвращается на текущей карточке (видео/анимация)
	}
}

// startPixbufAnimation — нативная анимация GIF/WebP через GdkPixbufAnimation (§11+):
// кадры декодируются по требованию на C-уровне (в Go-куче только текущая текстура),
// задержки кадров — из самого файла, зацикливание — внутреннее. false = ошибка загрузки
// или статичное изображение → вызывающий переходит в showStaticImage.
func (v *Viewer) startPixbufAnimation(path string) bool {
	anim, err := gdkpixbuf.NewPixbufAnimationFromFile(path)
	if err != nil || anim.IsStaticImage() {
		return false
	}
	v.stopAnimations() // освобождаем предыдущие (таймер + объекты)
	v.pixAnim = anim
	v.pixIter = anim.Iter(nil) // nil = «сейчас», без привязки к системному времени
	v.pic.SetVisible(true)
	logNote("viewer: pixbuf animation started (%dx%d)", anim.Width(), anim.Height())
	v.showPixFrame()
	return true
}

// showPixFrame — текущий кадр в текстуру и планирование следующего через задержку
// показанного кадра. One-shot таймер: каждый кадр пересоздаёт его со своей задержкой.
func (v *Viewer) showPixFrame() {
	pb := v.pixIter.Pixbuf()
	if pb == nil {
		return // нет кадра — таймер не планируем
	}
	v.pic.SetPaintable(gdk.NewTextureForPixbuf(pb)) // старая текстура освобождается при Set
	delay := v.pixIter.DelayTime()                  // мс текущего кадра; <0 = анимация завершена (нет loop)
	if delay < 0 {
		return // последний кадр остаётся на экране — таймер не планируем
	}
	if delay == 0 { // «как можно быстрее» → ограничиваем ~30 fps, чтобы не крутить main-loop
		delay = 34
	}
	v.animTimer = glib.TimeoutAdd(uint(delay), func() bool { v.tickPixFrame(); return false })
}

// tickPixFrame — следующий кадр (анимация зацикливается внутренне) и перепланирование.
// Вызывается только из main-loop. Advance возвращает false, если задержка текущего кадра
// ещё не истекла («not ready» — так устроена семантика GdkPixbufAnimationIter: GtkImage
// вызывает его ровно по таймеру DelayTime()) → повторяем через 50 мс.
func (v *Viewer) tickPixFrame() {
	if v.win == nil || v.pixIter == nil {
		return // просмотрщик закрыт или анимация остановлена в meantime
	}
	if !v.pixIter.Advance(nil) { // nil = «сейчас»
		v.animTimer = glib.TimeoutAdd(50, func() bool { v.tickPixFrame(); return false })
		return
	}
	v.showPixFrame()
}

// stopAnimations — снять таймер и освободить объекты анимации (pixbuf + libavif + libwebpdemux)
// (смена файла / закрытие).
func (v *Viewer) stopAnimations() {
	if v.animTimer > 0 { // g_source_remove(0) → «assertion 'tag > 0' failed» в логах
		glib.SourceRemove(v.animTimer)
	}
	v.pixAnim, v.pixIter = nil, nil
	if v.avDec != nil {
		v.avDec.Close()
		v.avDec = nil
	}
	if v.webDec != nil {
		v.webDec.Close() // WebPAnimDecoderDelete + Unpin битстрима
		v.webDec = nil
	}
	v.animTimer = 0
	v.accumulatedBytes = 0 // сброс счётчика байтового порога GC
	runtime.GC()           // сразу вернуть память к базовому уровню при закрытии/смене файла
	// Сбрасываем paintable: последняя C-текстура освобождается сразу по refcount'у (unref),
	// а не дожидается закрытия окна. Сборка идёт на каждой смене файла (showFile) и
	// периодически в циклах кадров AVIF/WebP.
	if v.pic != nil {
		v.pic.SetPaintable(nil)
	}
}

// copyToClipboard — Ctrl+C (§12): file list on the Windows clipboard (CF_HDROP),
// last_copied_at in the DB, green outline on the card for 400 ms. The window stays open.
func (a *App) copyToClipboard(f db.File) {
	if err := clipboard.CopyFile(f.FilePath); err != nil {
		a.log.Warn("clipboard", "path", f.FilePath, "err", err)
		return
	}
	if err := a.db.MarkCopied(f.ID); err != nil {
		a.log.Warn("mark copied", "id", f.ID, "err", err)
	}
	if a.grid != nil {
		a.grid.FlashSelected() // §12: зелёный контур на 400 мс
	}
	a.log.Info("copied to clipboard", "path", f.FilePath)
}
