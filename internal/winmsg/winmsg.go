// Package winmsg — small Win32 message boxes. There is no console, so fatal
// startup errors are shown in a native dialog.
package winmsg

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32      = windows.NewLazySystemDLL("user32.dll")
	procMessage = user32.NewProc("MessageBoxW")
)

const (
	mbOK        = 0x00000000
	mbIconError = 0x00000010
	mbIconInfo  = 0x00000040
)

func box(title, text string, flags uintptr) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	procMessage.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags)
}

// Error shows an error message box.
func Error(title, text string) {
	box(title, text, mbOK|mbIconError)
}

// Info shows an info message box.
func Info(title, text string) {
	box(title, text, mbOK|mbIconInfo)
}
