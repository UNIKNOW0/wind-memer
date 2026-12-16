package tray

import (
	"testing"
	"time"
	"unsafe"
)

// Win32 struct sizes must match the C headers exactly (x64).
func TestStructSizes(t *testing.T) {
	if got := unsafe.Sizeof(notifyIconData{}); got != 976 {
		t.Errorf("NOTIFYICONDATAW size = %d, want 976", got)
	}
	if got := unsafe.Sizeof(wndClassEx{}); got != 80 {
		t.Errorf("WNDCLASSEXW size = %d, want 80", got)
	}
}

func TestParseHotkey(t *testing.T) {
	cases := []struct {
		in       string
		mods, vk uint32
		ok       bool
	}{
		{"Ctrl+Alt+M", modControl | modAlt, 'M', true},
		{"ctrl+alt+m", modControl | modAlt, 'M', true},
		{"Ctrl + Shift + M", modControl | modShift, 'M', true},
		{"Shift+F5", modShift, vkF1 + 4, true},
		{"Win+Shift+F12", modWin | modShift, vkF1 + 11, true},
		{"Ctrl+Alt+7", modControl | modAlt, '7', true},
		{"Ctrl+Alt", 0, 0, false},
		{"Ctrl+Alt+", 0, 0, false},
		{"Bogus+M", 0, 0, false},
		{"Ctrl+Bogus", 0, 0, false},
		{"Ctrl+F25", 0, 0, false},
		{"M", 0, 0, false},
	}
	for _, c := range cases {
		mods, vk, err := parseHotkey(c.in)
		if c.ok {
			if err != nil {
				t.Errorf("parseHotkey(%q) error: %v", c.in, err)
				continue
			}
			if mods != c.mods || vk != c.vk {
				t.Errorf("parseHotkey(%q) = (%#x, %#x), want (%#x, %#x)",
					c.in, mods, vk, c.mods, c.vk)
			}
		} else if err == nil {
			t.Errorf("parseHotkey(%q) should fail, got (%#x, %#x)", c.in, mods, vk)
		}
	}
}

// Start/Stop the tray icon and the message loop. Needs a normal Windows session.
func TestStartStop(t *testing.T) {
	svc, err := Start(Options{Tip: "memer test"}, Callbacks{})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	svc.Stop()
	svc.Stop() // second stop is a no-op: the message loop is already gone
}
