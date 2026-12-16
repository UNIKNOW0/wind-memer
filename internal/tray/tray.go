// Package tray — Win32 tray icon and global hotkey (AGENT.md §12.5, §13).
//
// A small hidden window runs a Win32 message loop in its own goroutine. It
// receives tray mouse events, menu commands and WM_HOTKEY. Callbacks are called
// from that goroutine, NOT from the GTK main loop: marshal UI work with
// glib.IdleAdd.
package tray

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")

	procRegisterClassExW       = user32.NewProc("RegisterClassExW")
	procCreateWindowExW        = user32.NewProc("CreateWindowExW")
	procDestroyWindow          = user32.NewProc("DestroyWindow")
	procDefWindowProcW         = user32.NewProc("DefWindowProcW")
	procGetMessageW            = user32.NewProc("GetMessageW")
	procTranslateMessage       = user32.NewProc("TranslateMessage")
	procDispatchMessageW       = user32.NewProc("DispatchMessageW")
	procPostQuitMessage        = user32.NewProc("PostQuitMessage")
	procPostMessageW           = user32.NewProc("PostMessageW")
	procRegisterWindowMessageW = user32.NewProc("RegisterWindowMessageW")
	procRegisterHotKey         = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey       = user32.NewProc("UnregisterHotKey")
	procLoadImageW             = user32.NewProc("LoadImageW")
	procLoadIconW              = user32.NewProc("LoadIconW")
	procDestroyIcon            = user32.NewProc("DestroyIcon")
	procCreatePopupMenu        = user32.NewProc("CreatePopupMenu")
	procAppendMenuW            = user32.NewProc("AppendMenuW")
	procTrackPopupMenu         = user32.NewProc("TrackPopupMenu")
	procDestroyMenu            = user32.NewProc("DestroyMenu")
	procSetForegroundWindow    = user32.NewProc("SetForegroundWindow")
	procGetCursorPos           = user32.NewProc("GetCursorPos")
	procGetModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
	procShellNotifyIconW       = shell32.NewProc("Shell_NotifyIconW")
)

const (
	wmApp            = 0x8000
	wmTrayCallback   = wmApp + 1
	wmDestroy        = 0x0002
	wmHotkey         = 0x0312
	wmLeftButtonUp   = 0x0202
	wmLeftButtonDbl  = 0x0203
	wmRightButtonUp  = 0x0205
	nimAdd           = 0
	nimModify        = 1
	nimDelete        = 2
	nifMessage       = 0x01
	nifIcon          = 0x02
	nifTip           = 0x04
	imageIcon        = 1
	lrLoadFromFile   = 0x0010
	idiApplication   = 32512
	mfString         = 0x0000
	tpmRightButton   = 0x0002
	tpmNonotify      = 0x0080
	tpmReturnCmd     = 0x0100
	idShow           = 101
	idHide           = 102
	idQuit           = 103
	hotkeyID         = 1
	modAlt           = 0x0001
	modControl       = 0x0002
	modShift         = 0x0004
	modWin           = 0x0008
	vkF1             = 0x70
)

// Callbacks are called from the Win32 message thread.
type Callbacks struct {
	Show   func()
	Hide   func()
	Toggle func()
	Quit   func()
}

// Options for Start.
type Options struct {
	IconPath string           // .ico next to memer.exe; empty = default Windows icon
	Hotkey   string           // for example "Ctrl+Alt+M"; empty = no hotkey
	Tip      string           // tray tooltip
	Logf     func(string, ...any) // optional logger for non-fatal errors
}

// Service is a running tray icon and hotkey.
type Service struct {
	st *state
}

// state is the single tray instance (one per process).
type state struct {
	cb      Callbacks
	opt     Options
	hwnd    uintptr
	icon    uintptr
	ownIcon bool
	tip     [128]uint16
	hkID    int
	hkOK    bool
	taskbar uint32
	done    chan struct{}
	once    sync.Once
}

var (
	mu  sync.Mutex
	cur *state
)

// notifyIconData mirrors NOTIFYICONDATAW (976 bytes on x64).
type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     uintptr
}

// wndClassEx mirrors WNDCLASSEXW.
type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct {
	x, y int32
}

var wndProcFn = syscall.NewCallback(wndProc)

func wndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	mu.Lock()
	s := cur
	mu.Unlock()

	if s != nil {
		if s.taskbar != 0 && msg == uintptr(s.taskbar) {
			_ = s.addIcon(hwnd)
			return 0
		}
		switch uint32(msg) {
		case wmTrayCallback:
			switch uint32(lparam) {
			case wmLeftButtonUp, wmLeftButtonDbl:
				fire(s.cb.Show)
			case wmRightButtonUp:
				s.showMenu(hwnd)
			}
			return 0
		case wmHotkey:
			if int(wparam) == s.hkID {
				fire(s.cb.Toggle)
			}
			return 0
		case wmDestroy:
			procPostQuitMessage.Call(0)
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

func fire(fn func()) {
	if fn != nil {
		fn()
	}
}

// Start creates the tray icon and registers the global hotkey.
func Start(opt Options, cb Callbacks) (*Service, error) {
	mu.Lock()
	if cur != nil {
		mu.Unlock()
		return nil, fmt.Errorf("tray: already started")
	}
	s := &state{
		cb:   cb,
		opt:  opt,
		hkID: hotkeyID,
		tip:  utf16Tip(opt.Tip),
		done: make(chan struct{}),
	}
	cur = s
	mu.Unlock()

	// Icon: .ico next to the exe, else the default application icon.
	if opt.IconPath != "" {
		if _, err := os.Stat(opt.IconPath); err == nil {
			p, _ := windows.UTF16PtrFromString(opt.IconPath)
			h, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(p)),
				imageIcon, 32, 32, lrLoadFromFile)
			if h != 0 {
				s.icon, s.ownIcon = h, true
			}
		}
	}
	if s.icon == 0 {
		h, _, _ := procLoadIconW.Call(0, idiApplication)
		s.icon = h
	}

	ready := make(chan error, 1)
	go s.loop(ready)
	if err := <-ready; err != nil {
		mu.Lock()
		if cur == s {
			cur = nil
		}
		mu.Unlock()
		return nil, err
	}
	return &Service{st: s}, nil
}

// Stop removes the tray icon, unregisters the hotkey and closes the window.
func (svc *Service) Stop() {
	if svc == nil || svc.st == nil {
		return
	}
	s := svc.st
	mu.Lock()
	hwnd := s.hwnd
	mu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmDestroy, 0, 0)
	}
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
	}
}

// loop runs the Win32 message loop on a locked OS thread.
func (s *state) loop(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer s.once.Do(func() { close(s.done) })

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := windows.UTF16PtrFromString("MemerTrayWindow")

	wc := wndClassEx{
		cbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
		lpfnWndProc:   wndProcFn,
		hInstance:     hInst,
		lpszClassName: className,
	}
	atom, _, e := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		ready <- fmt.Errorf("tray: RegisterClassExW: %w", callErr(e))
		return
	}

	hwnd, _, e := procCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(className)),
		0, 0, 0, 0, 0, 0, 0, hInst, 0)
	if hwnd == 0 {
		ready <- fmt.Errorf("tray: CreateWindowExW: %w", callErr(e))
		return
	}
	mu.Lock()
	s.hwnd = hwnd
	mu.Unlock()

	name, _ := windows.UTF16PtrFromString("TaskbarCreated")
	tb, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(name)))
	s.taskbar = uint32(tb)

	if err := s.addIcon(hwnd); err != nil {
		ready <- err
		return
	}

	// Global hotkey. A failure here is not fatal: the tray icon still works.
	if s.opt.Hotkey != "" {
		mods, vk, err := parseHotkey(s.opt.Hotkey)
		if err != nil {
			s.logf("tray: hotkey %q: %v", s.opt.Hotkey, err)
		} else {
			r, _, e := procRegisterHotKey.Call(hwnd, uintptr(s.hkID),
				uintptr(mods), uintptr(vk))
			if r == 0 {
				s.logf("tray: RegisterHotKey %q: %v", s.opt.Hotkey, callErr(e))
			} else {
				s.hkOK = true
			}
		}
	}

	ready <- nil

	var msg [128]byte
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg[0])))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg[0])))
	}

	if s.hkOK {
		procUnregisterHotKey.Call(hwnd, uintptr(s.hkID))
	}
	s.delIcon(hwnd)
	procDestroyWindow.Call(hwnd)
	if s.ownIcon && s.icon != 0 {
		procDestroyIcon.Call(s.icon)
	}
	mu.Lock()
	if cur == s {
		cur = nil
	}
	mu.Unlock()
}

func (s *state) logf(format string, args ...any) {
	if s.opt.Logf != nil {
		s.opt.Logf(format, args...)
	}
}

func (s *state) addIcon(hwnd uintptr) error {
	var data notifyIconData
	data.cbSize = uint32(unsafe.Sizeof(data))
	data.hWnd = hwnd
	data.uID = 1
	data.uFlags = nifMessage | nifIcon | nifTip
	data.uCallbackMessage = wmTrayCallback
	data.hIcon = s.icon
	data.szTip = s.tip

	r, _, e := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&data)))
	if r == 0 {
		// Maybe already added (after Explorer restart) — try modify.
		r2, _, e2 := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&data)))
		if r2 == 0 {
			if e2 != nil {
				e = e2
			}
			return fmt.Errorf("tray: Shell_NotifyIcon: %w", callErr(e))
		}
	}
	return nil
}

func (s *state) delIcon(hwnd uintptr) {
	var data notifyIconData
	data.cbSize = uint32(unsafe.Sizeof(data))
	data.hWnd = hwnd
	data.uID = 1
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&data)))
}

func (s *state) showMenu(hwnd uintptr) {
	hmenu, _, _ := procCreatePopupMenu.Call()
	if hmenu == 0 {
		return
	}
	appendMenuItem(hmenu, idShow, "Показать")
	appendMenuItem(hmenu, idHide, "Скрыть")
	appendMenuItem(hmenu, idQuit, "Выход")

	procSetForegroundWindow.Call(hwnd)
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))

	r, _, _ := procTrackPopupMenu.Call(hmenu,
		uintptr(tpmReturnCmd|tpmNonotify|tpmRightButton),
		uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
	procPostMessageW.Call(hwnd, 0, 0, 0)
	procDestroyMenu.Call(hmenu)

	switch r {
	case idShow:
		fire(s.cb.Show)
	case idHide:
		fire(s.cb.Hide)
	case idQuit:
		fire(s.cb.Quit)
	}
}

func appendMenuItem(hmenu, id uintptr, text string) {
	p, _ := windows.UTF16PtrFromString(text)
	procAppendMenuW.Call(hmenu, mfString, id, uintptr(unsafe.Pointer(p)))
}

func utf16Tip(s string) [128]uint16 {
	var out [128]uint16
	u := utf16.Encode([]rune(s))
	if len(u) > len(out)-1 {
		u = u[:len(out)-1]
	}
	copy(out[:], u)
	return out
}

// parseHotkey parses "Ctrl+Alt+M" style strings into Win32 modifier flags and
// a virtual key code.
func parseHotkey(s string) (mods uint32, vk uint32, err error) {
	parts := strings.Split(s, "+")
	if len(parts) < 2 {
		return 0, 0, fmt.Errorf("want MOD+KEY, for example Ctrl+Alt+M")
	}
	for i, p := range parts {
		p = strings.ToUpper(strings.TrimSpace(p))
		if p == "" {
			return 0, 0, fmt.Errorf("empty part")
		}
		if i < len(parts)-1 {
			switch p {
			case "CTRL", "CONTROL":
				mods |= modControl
			case "ALT":
				mods |= modAlt
			case "SHIFT":
				mods |= modShift
			case "WIN", "SUPER":
				mods |= modWin
			default:
				return 0, 0, fmt.Errorf("unknown modifier %q", p)
			}
			continue
		}
		// Last part: the key.
		switch {
		case len(p) == 1 && p[0] >= 'A' && p[0] <= 'Z':
			vk = uint32(p[0])
		case len(p) == 1 && p[0] >= '0' && p[0] <= '9':
			vk = uint32(p[0])
		case len(p) >= 2 && p[0] == 'F':
			n := 0
			for _, c := range p[1:] {
				if c < '0' || c > '9' {
					return 0, 0, fmt.Errorf("unknown key %q", p)
				}
				n = n*10 + int(c-'0')
			}
			if n < 1 || n > 24 {
				return 0, 0, fmt.Errorf("unknown key %q", p)
			}
			vk = uint32(vkF1 + n - 1)
		default:
			return 0, 0, fmt.Errorf("unknown key %q", p)
		}
	}
	if mods == 0 || vk == 0 {
		return 0, 0, fmt.Errorf("want MOD+KEY")
	}
	return mods, vk, nil
}

func callErr(e error) error {
	if e == nil {
		return fmt.Errorf("Win32 error")
	}
	if errno, ok := e.(windows.Errno); ok && errno == 0 {
		return fmt.Errorf("Win32 error")
	}
	return e
}
