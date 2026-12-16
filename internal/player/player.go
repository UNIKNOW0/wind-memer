// Package player — лёгкий GStreamer-плеер для просмотрщика: один постоянный playbin +
// gtk4paintablesink (gst-plugins-rs). Картинка видео отдаётся в существующий
// gtk.Picture через paintable-свойство синка; жёсткая остановка — GST_STATE_NULL,
// который завершает ВСЕ треды пайплайна (в отличие от встроенного GtkVideo/GtkMediaFile,
// чей glimagesink оставляет неубиваемые EGL/Vulkan-треды gstglcontext/gldisplay-event).
package player

/*
#cgo pkg-config: gstreamer-1.0 gtk4

#include <gst/gst.h>
#include <gtk/gtk.h>
#include <stdlib.h>

// gst_init возвращает void и принимает char***, который cgo не умеет мапить — обёртка.
static void do_gst_init(void) { gst_init(NULL, NULL); }

// Ставим uri (с корректным percent-encoding пути) и переходим в PLAYING.
static void set_uri_and_play(GstElement *pipeline, const char *path) {
	GFile *f = g_file_new_for_path(path);
	char *uri = g_file_get_uri(f);
	g_object_set(G_OBJECT(pipeline), "uri", uri, NULL);
	g_free(uri);
	g_object_unref(f);
	gst_element_set_state(pipeline, GST_STATE_PLAYING);
}

// Жёсткий стоп: пайплайн в NULL — все треды завершаются.
static void stop_pipeline(GstElement *pipeline) {
	gst_element_set_state(pipeline, GST_STATE_NULL);
}

// G_OBJECT — макрос, из Go его не видно.
static void unref_element(GstElement *e) { g_object_unref(G_OBJECT(e)); }

// g_object_set — varargs, cgo его не вызывает напрямую: обёртка с фиксированной сигнатурой.
static void set_video_sink(GstElement *pipeline, GstElement *sink) {
	g_object_set(G_OBJECT(pipeline), "video-sink", sink, NULL);
}

// gst_element_factory_make возвращает элемент с FLOATING-референсом: пока он не
// забран, наша «ссылка» не учитывается в refcount'е и объект может быть освобождён
// внутренними тредями GStreamer (гонка). g_object_ref() на floating-объекте —
// документированный способ забрать владение: floating превращается в обычную ссылку,
// которую снимает unref_element. (g_object_sink не экспортируется в заголовках GLib.)
static void claim_ref(GstElement *e) { if (e != NULL) { g_object_ref(e); } }

// Режим предпросмотра сетки: аудио → fakesink (устройства не инициализируются;
// свойства no-audio у GstPlayBin нет — только у playbin3). Зацикливание делает
// контроллер превью: PollEOS() → Play() заново (см. internal/ui/preview.go).
static void set_preview_props(GstElement *pipeline) {
	GstElement *mute = gst_element_factory_make("fakesink", "preview-mute"); // floating ref
	if (mute != NULL) {
		claim_ref(mute); // наша настоящая ссылка на fakesink
		g_object_set(G_OBJECT(pipeline), "audio-sink", mute, NULL); // playbin берёт свою ссылку
		unref_element(mute); // снимаем нашу — остаётся ссылка playbin
	}
}

// Непрерывный (non-blocking) опрос EOS-сообщения на шине пайплайна: playbin не
// поддерживает position-query и не имеет свойства loop, а EOS на бусе — канонический
// сигнал «конец файла» для зацикливания предпросмотра. gst_bus_poll снимает сообщение
// с шины; при timeout 0 функция возвращает сразу.
static gboolean poll_eos(GstElement *pipeline) {
	GstBus *bus = gst_element_get_bus(pipeline); // get_bus возвращает НОВУЮ ссылку
	if (bus == NULL) {
		return FALSE;
	}
	GstMessage *msg = gst_bus_poll(bus, GST_MESSAGE_EOS, 0);
	g_object_unref(bus); // get_bus вернул новую ссылку — снимаем её
	if (msg != NULL) {
		// НЕ вызываем g_object_unref(msg): эмпирика (GStreamer 1.28) — наш unref даёт
		// double-free (assertion G_IS_OBJECT failed): сообщение уже освобождено к этому
		// моменту или на него есть внутренняя ссылка шины/playbin. Попадание в очередь
		// (pop) и без того снимает его с шины; утечка/свобода одного объекта на цикл
		// предпросмотра пренебрежима.
		return TRUE;
	}
	return FALSE;
}

// paintable-свойство синка → gtk_picture_set_paintable (берёт свою ссылку).
// picture передаётся как uintptr_t — без unsafe.Pointer на Go-стороне.
static gboolean attach_sink_to_picture(uintptr_t picture, GstElement *sink) {
	GdkPaintable *p = NULL;
	g_object_get(G_OBJECT(sink), "paintable", &p, NULL);
	if (!GDK_IS_PAINTABLE(p)) {
		return FALSE;
	}
	gtk_picture_set_paintable((GtkPicture *)picture, p);
	g_object_unref(p);
	return TRUE;
}
*/
import "C"

import (
	"fmt"
	"runtime"
	"unsafe"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	gtk "github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// Player — постоянный playbin + gtk4paintablesink, создаётся один раз на вьювер.
type Player struct {
	pipeline *C.GstElement
	sink     *C.GstElement
}

// New создаёт пайплайн. Ошибка — если плагин gtk4paintablesink не зарегистрирован
// (нет GST_PLUGIN_SYSTEM_PATH_1_0 с gst-plugins-rs).
func New() (*Player, error) {
	C.do_gst_init()

	pipeline := C.gst_element_factory_make(C.CString("playbin"), C.CString("player"))
	if pipeline == nil {
		return nil, fmt.Errorf("factory make playbin failed")
	}
	C.claim_ref(pipeline) // floating ref → наша настоящая ссылка
	sink := C.gst_element_factory_make(C.CString("gtk4paintablesink"), C.CString("vsink"))
	if sink == nil {
		C.unref_element(pipeline)
		return nil, fmt.Errorf("плагин gtk4paintablesink не найден (GST_PLUGIN_SYSTEM_PATH_1_0?)")
	}
	C.claim_ref(sink) // floating ref → наша настоящая ссылка
	C.set_video_sink(pipeline, sink)
	return &Player{pipeline: pipeline, sink: sink}, nil
}

// Play запускает файл (видео или аудио) с нуля.
func (p *Player) Play(path string) {
	cs := C.CString(path)
	defer C.free(unsafe.Pointer(cs))
	C.set_uri_and_play(p.pipeline, cs)
}

// Stop переводит пайплайн в GST_STATE_NULL — все треды завершаются немедленно.
func (p *Player) Stop() {
	if p != nil && p.pipeline != nil {
		C.stop_pipeline(p.pipeline)
	}
}

// AttachToPicture подвешивает paintable синка на Picture (видео рисуется в v.pic).
func (p *Player) AttachToPicture(pic *gtk.Picture) bool {
	native := coreglib.BaseObject(pic).Native()
	ok := C.attach_sink_to_picture(C.uintptr_t(native), p.sink)
	runtime.KeepAlive(pic)
	return int32(ok) != 0
}

// Mute — режим предпросмотра сетки: звук отключён полностью (аудио → fakesink,
// аудиоустройства не инициализируются). Вызывается один раз после New().
func (p *Player) Mute() {
	if p == nil || p.pipeline == nil {
		return
	}
	C.set_preview_props(p.pipeline)
}

// PollEOS — неблокирующий опрос: файл доиграл (EOS на шине)? Для зацикливания
// предпросмотра: при TRUE вызывающий делает Play(path) заново.
func (p *Player) PollEOS() bool {
	if p == nil || p.pipeline == nil {
		return false
	}
	return int32(C.poll_eos(p.pipeline)) != 0
}

// Close освобождает пайплайн (вызывается при закрытии вьювера).
func (p *Player) Close() {
	if p == nil || p.pipeline == nil {
		return
	}
	C.stop_pipeline(p.pipeline)
	C.unref_element(p.sink) // наша ссылка на синк (playbin держит свою)
	p.pipeline = nil
	p.sink = nil
}
