// Package webviewmem lowers the WebView2 memory target while the memer window
// is hidden to tray (R8), and puts it back when the window is shown.
//
// Wails v3.1.0 has no public API for the WebView2 memory calls. This package
// reaches the ICoreWebView2 pointer through the Wails window object
// (reflection walk WebviewWindow.impl -> windowsWebviewWindow.chromium ->
// edge.Chromium.webview, valid for the pinned wails v3.1.0 in go.mod) and
// calls the COM vtable with syscall.SyscallN, the same route magpie uses.
//
// Only MemoryUsageTargetLevel (Low while hidden, Normal while shown) is used.
// Microsoft advises not to mix it with TrySuspend/Resume: "An app should
// choose to use either the combination of TrySuspendAsync and Resume or the
// combination of setting MemoryUsageTargetLevel to Low and Normal. It is not
// advisable to mix them." TrySuspend was measured on this machine: WebView2
// reported suspend success, but the process tree fell only 4 MB (414 -> 410
// MB) and the page stops running. The memory target keeps the page alive and
// is the variant that drops the working set in practice.
package webviewmem

import (
	"fmt"
	"log/slog"
	"reflect"
	"syscall"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows"
)

// ICoreWebView2_19 interface id (WebView2.h, SDK 1.0.2210.55).
var iidCoreWebView2_19 = windows.GUID{
	Data1: 0x6921f954,
	Data2: 0x79b0,
	Data3: 0x437f,
	Data4: [8]byte{0xa9, 0x97, 0xc8, 0x58, 0x11, 0x89, 0x7c, 0x68},
}

// Vtable slots in ICoreWebView2_19Vtbl, which holds every inherited method:
// IUnknown's three, then ICoreWebView2 to _18's, then
// get_MemoryUsageTargetLevel (119) and put_MemoryUsageTargetLevel (120),
// counted in WebView2.h of SDK 1.0.2210.55.
const (
	slotQueryInterface    = 0
	slotRelease           = 2
	slotPutMemoryTarget   = 120
	memoryTargetNormal    = 0
	memoryTargetLow       = 1
	unsupportedRuntimeErr = "old WebView2 runtime"
)

// Install hooks window events: Low target on hide (or when a page finishes
// loading while hidden), Normal target on show.
func Install(win *application.WebviewWindow, log *slog.Logger) {
	if win == nil {
		return
	}
	if log == nil {
		log = slog.Default()
	}
	apply := func(low bool) {
		application.InvokeAsync(func() {
			if low && win.IsVisible() {
				return // shown again meanwhile
			}
			if err := setTarget(win, low); err != nil {
				log.Warn("webviewmem: memory target", "low", low, "err", err)
			} else {
				log.Debug("webviewmem: memory target set", "low", low)
			}
		})
	}
	win.OnWindowEvent(events.Windows.WindowHide, func(*application.WindowEvent) { apply(true) })
	win.OnWindowEvent(events.Windows.WindowShow, func(*application.WindowEvent) { apply(false) })
	win.OnWindowEvent(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
		apply(!win.IsVisible())
	})
}

// setTarget sets MemoryUsageTargetLevel on the WebView2 behind win.
func setTarget(win *application.WebviewWindow, low bool) error {
	wv := chromiumPart(win, "webview")
	if wv == nil {
		return nil // no WebView2 yet: its page's coming sets it
	}
	var wv19 unsafe.Pointer
	hr, _, _ := syscall.SyscallN(comMethod(wv, slotQueryInterface),
		uintptr(wv),
		uintptr(unsafe.Pointer(&iidCoreWebView2_19)),
		uintptr(unsafe.Pointer(&wv19)))
	if int32(hr) < 0 || wv19 == nil {
		return fmt.Errorf("ICoreWebView2_19 (%s): %w", unsupportedRuntimeErr, windows.Errno(hr))
	}
	defer syscall.SyscallN(comMethod(wv19, slotRelease), uintptr(wv19))
	level := uintptr(memoryTargetNormal)
	if low {
		level = memoryTargetLow
	}
	if hr, _, _ := syscall.SyscallN(comMethod(wv19, slotPutMemoryTarget), uintptr(wv19), level); int32(hr) < 0 {
		return fmt.Errorf("put_MemoryUsageTargetLevel(%d): %w", level, windows.Errno(hr))
	}
	return nil
}

// comMethod is the slot'th method in the COM object at p's vtable.
func comMethod(p unsafe.Pointer, slot uintptr) uintptr {
	vtbl := *(*unsafe.Pointer)(p)
	return *(*uintptr)(unsafe.Add(vtbl, slot*unsafe.Sizeof(uintptr(0))))
}

// chromiumPart returns one of the COM pointers Wails' edge.Chromium holds for
// win ("controller", "webview"), nil before WebView2 made it. Wails keeps
// them unexported: WebviewWindow.impl (a *windowsWebviewWindow) holds chromium
// (*edge.Chromium). A Wails without that path gives nil.
func chromiumPart(win *application.WebviewWindow, part string) unsafe.Pointer {
	if win == nil {
		return nil
	}
	v := reflect.ValueOf(win).Elem()
	for _, name := range []string{"impl", "chromium", part} {
		if v.Kind() != reflect.Struct {
			return nil
		}
		v = v.FieldByName(name)
		for v.IsValid() && v.Kind() == reflect.Interface {
			if v.IsNil() {
				return nil
			}
			v = v.Elem()
		}
		if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() {
			return nil
		}
		if name != part {
			v = v.Elem()
		}
	}
	return v.UnsafePointer()
}
