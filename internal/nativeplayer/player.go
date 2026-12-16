// Package nativeplayer plays one video in a child window of the memer
// window, rendered by GStreamer's d3d11videosink (R7 fallback).
//
// It is used when WebView2 cannot decode a file, for example HEVC without
// the Windows HEVC extension. Moving the player into the child window is a
// different trick than GTK: the window is a plain Win32 child, and GStreamer
// draws into its HWND through GstVideoOverlay. The window takes no focus and
// ignores mouse input, so keyboard stays in WebView2.
//
// All functions must run on the Wails main thread (the window message loop
// thread): see application.InvokeSyncWithError in api.go.
package nativeplayer

/*
#cgo pkg-config: gstreamer-1.0 gstreamer-video-1.0 gio-2.0
#cgo LDFLAGS: -luser32

#include <windows.h>
#include <string.h>
#include <stdlib.h>
#include <gio/gio.h>
#include <gst/gst.h>
#include <gst/video/videooverlay.h>

static void do_gst_init(void) { gst_init(NULL, NULL); }

// g_object_ref on a floating element takes ownership of the floating ref.
static void claim_ref(GstElement *e) { if (e != NULL) { g_object_ref(e); } }
static void unref_element(GstElement *e) { if (e != NULL) { g_object_unref(G_OBJECT(e)); } }

static GstElement *make_element(const char *factory, const char *name) {
	GstElement *e = gst_element_factory_make(factory, name);
	if (e != NULL) { claim_ref(e); }
	return e;
}

static GstElement *make_playbin(void) { return make_element("playbin", "native-playbin"); }
static GstElement *make_d3d_sink(void) { return make_element("d3d11videosink", "native-vsink"); }

// start_pipeline: video sink -> overlay HWND, audio+video only, play file.
static void start_pipeline(GstElement *playbin, GstElement *sink, uintptr_t hwnd, const char *path) {
	GFile *f = g_file_new_for_path(path);
	char *uri = g_file_get_uri(f);
	g_object_set(G_OBJECT(sink), "force-aspect-ratio", TRUE, NULL);
	gst_video_overlay_set_window_handle(GST_VIDEO_OVERLAY(sink), (guintptr) hwnd);
	g_object_set(G_OBJECT(playbin), "video-sink", sink, NULL);
	g_object_set(G_OBJECT(playbin), "flags", (gint)(1 | 2), NULL);
	g_object_set(G_OBJECT(playbin), "volume", 0.5, NULL);
	g_object_set(G_OBJECT(playbin), "uri", uri, NULL);
	g_free(uri);
	g_object_unref(f);
	gst_element_set_state(playbin, GST_STATE_PLAYING);
}

static void stop_pipeline(GstElement *playbin) {
	gst_element_set_state(playbin, GST_STATE_NULL);
}

// take_bus_error returns a newly allocated error text or NULL.
static char *take_bus_error(GstElement *playbin) {
	GstBus *bus = gst_element_get_bus(playbin);
	if (bus == NULL) { return NULL; }
	GstMessage *msg = gst_bus_poll(bus, GST_MESSAGE_ERROR | GST_MESSAGE_EOS, 0);
	g_object_unref(bus);
	if (msg == NULL) { return NULL; }
	char *out = NULL;
	if (GST_MESSAGE_TYPE(msg) == GST_MESSAGE_ERROR) {
		GError *err = NULL;
		gchar *dbg = NULL;
		gst_message_parse_error(msg, &err, &dbg);
		if (err != NULL) { out = g_strdup(err->message); g_error_free(err); }
		g_free(dbg);
	}
	// Do not unref msg here: gst_bus_poll already released it (empirical,
	// same as internal/player).
	return out;
}

static void free_str(char *s) { g_free(s); }

static LRESULT CALLBACK memer_video_wndproc(HWND h, UINT msg, WPARAM wp, LPARAM lp) {
	switch (msg) {
	case WM_MOUSEACTIVATE:
		return MA_NOACTIVATE;
	case WM_LBUTTONDOWN: case WM_LBUTTONUP: case WM_LBUTTONDBLCLK:
	case WM_RBUTTONDOWN: case WM_RBUTTONUP: case WM_RBUTTONDBLCLK:
	case WM_MBUTTONDOWN: case WM_MBUTTONUP:
	case WM_MOUSEMOVE: case WM_MOUSEWHEEL:
		return 0;
	case WM_ERASEBKGND:
		return 1;
	}
	return DefWindowProcW(h, msg, wp, lp);
}

static HWND make_child(uintptr_t parent) {
	HINSTANCE hi = GetModuleHandleW(NULL);
	WNDCLASSEXW wc;
	memset(&wc, 0, sizeof(wc));
	wc.cbSize = sizeof(wc);
	wc.lpfnWndProc = memer_video_wndproc;
	wc.hInstance = hi;
	wc.lpszClassName = L"MemerNativeVideo";
	if (!RegisterClassExW(&wc) && GetLastError() != ERROR_CLASS_ALREADY_EXISTS) {
		return NULL;
	}
	RECT rc;
	GetClientRect((HWND)parent, &rc);
	HWND child = CreateWindowExW(WS_EX_NOACTIVATE, L"MemerNativeVideo", L"",
		WS_CHILD | WS_VISIBLE | WS_CLIPSIBLINGS | WS_CLIPCHILDREN,
		0, 0, rc.right - rc.left, rc.bottom - rc.top,
		(HWND)parent, NULL, hi, NULL);
	if (child == NULL) { return NULL; }
	SetWindowPos(child, HWND_TOP, 0, 0, rc.right - rc.left, rc.bottom - rc.top,
		SWP_NOACTIVATE | SWP_SHOWWINDOW);
	return child;
}

static void fit_child(HWND child, uintptr_t parent) {
	RECT pr, cr;
	GetClientRect((HWND)parent, &pr);
	GetWindowRect(child, &cr);
	int w = pr.right - pr.left;
	int h = pr.bottom - pr.top;
	if (w <= 0 || h <= 0) { return; }
	if (cr.right - cr.left != w || cr.bottom - cr.top != h) {
		SetWindowPos(child, HWND_TOP, 0, 0, w, h, SWP_NOACTIVATE | SWP_SHOWWINDOW);
	} else {
		// Keep the video above the WebView2 child window.
		SetWindowPos(child, HWND_TOP, 0, 0, 0, 0,
			SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE);
	}
}

static void destroy_child(HWND child) { DestroyWindow(child); }
*/
import "C"

import (
	"errors"
	"log/slog"
	"sync"
	"time"
	"unsafe"
)

// Player is one active native video window plus its playbin.
type Player struct {
	parent  uintptr
	hwnd    C.HWND
	playbin *C.GstElement
	sink    *C.GstElement
	stop    chan struct{}
	done    chan struct{}
	once    sync.Once
}

var (
	mu      sync.Mutex
	current *Player
)

// Show starts playing path in an already existing player window. The caller
// must call Hide first (Show does it too, to be safe).
func Show(parent uintptr, path string) error {
	_ = Hide()
	if parent == 0 {
		return errors.New("native video: no parent window")
	}
	C.do_gst_init()

	hwnd := C.make_child(C.uintptr_t(parent))
	if hwnd == nil {
		return errors.New("native video: cannot create child window")
	}
	sink := C.make_d3d_sink()
	if sink == nil {
		C.destroy_child(hwnd)
		return errors.New("native video: d3d11videosink plugin not found")
	}
	playbin := C.make_playbin()
	if playbin == nil {
		C.unref_element(sink)
		C.destroy_child(hwnd)
		return errors.New("native video: playbin element not found")
	}

	cs := C.CString(path)
	C.start_pipeline(playbin, sink, C.uintptr_t(uintptr(unsafe.Pointer(hwnd))), cs)
	C.free(unsafe.Pointer(cs))

	p := &Player{
		parent:  parent,
		hwnd:    hwnd,
		playbin: playbin,
		sink:    sink,
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	mu.Lock()
	current = p
	mu.Unlock()
	go p.tick()
	return nil
}

// tick keeps the child window fitted to the parent and logs playback errors.
func (p *Player) tick() {
	defer close(p.done)
	t := time.NewTicker(150 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-t.C:
			C.fit_child(p.hwnd, C.uintptr_t(p.parent))
			if msg := C.take_bus_error(p.playbin); msg != nil {
				slog.Warn("native video error", "msg", C.GoString(msg))
				C.free_str(msg)
			}
		}
	}
}

// Hide stops the pipeline and destroys the child window.
func Hide() error {
	mu.Lock()
	p := current
	current = nil
	mu.Unlock()
	if p == nil {
		return nil
	}
	p.once.Do(func() { close(p.stop) })
	<-p.done
	C.stop_pipeline(p.playbin)
	C.unref_element(p.sink)
	C.unref_element(p.playbin)
	C.destroy_child(p.hwnd)
	p.playbin = nil
	p.sink = nil
	p.hwnd = nil
	return nil
}
