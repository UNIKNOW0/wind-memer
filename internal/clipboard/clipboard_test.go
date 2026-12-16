package clipboard

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func decodeDropList(t *testing.T, data []byte) []uint16 {
	t.Helper()
	if len(data) < dropFilesHeader {
		t.Fatalf("payload too short: %d bytes", len(data))
	}
	if got := binary.LittleEndian.Uint32(data[0:]); got != dropFilesHeader {
		t.Fatalf("pFiles = %d, want %d", got, dropFilesHeader)
	}
	if got := binary.LittleEndian.Uint32(data[16:]); got != 1 {
		t.Fatalf("fWide = %d, want 1", got)
	}
	raw := data[dropFilesHeader:]
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(raw[i*2 : i*2+2])
	}
	return units
}

// CF_HDROP payload: DROPFILES header + UTF-16 path list with NUL after each
// path and one more NUL at the end.
func TestBuildHDrop(t *testing.T) {
	data := BuildHDrop([]string{`C:\memes\cat.mp4`})
	units := decodeDropList(t, data)
	want := append(utf16.Encode([]rune(`C:\memes\cat.mp4`)), 0, 0)
	if len(units) != len(want) {
		t.Fatalf("units len = %d, want %d", len(units), len(want))
	}
	for i := range want {
		if units[i] != want[i] {
			t.Fatalf("unit %d = %d, want %d", i, units[i], want[i])
		}
	}
}

// Non-ASCII path: UTF-16 must survive (Cyrillic and emoji).
func TestBuildHDropUnicode(t *testing.T) {
	path := `C:\memes\кот орёт 🐱.mp4`
	data := BuildHDrop([]string{path})
	units := decodeDropList(t, data)
	want := append(utf16.Encode([]rune(path)), 0, 0)
	if len(units) != len(want) {
		t.Fatalf("units len = %d, want %d", len(units), len(want))
	}
	for i := range want {
		if units[i] != want[i] {
			t.Fatalf("unit %d = %d, want %d", i, units[i], want[i])
		}
	}
}

// Two files: a NUL after each path, two NULs at the very end.
func TestBuildHDropTwoFiles(t *testing.T) {
	data := BuildHDrop([]string{`C:\a.jpg`, `C:\b.mp4`})
	units := decodeDropList(t, data)
	want := append(utf16.Encode([]rune(`C:\a.jpg`)), 0)
	want = append(want, utf16.Encode([]rune(`C:\b.mp4`))...)
	want = append(want, 0, 0)
	if len(units) != len(want) {
		t.Fatalf("units len = %d, want %d", len(units), len(want))
	}
	for i := range want {
		if units[i] != want[i] {
			t.Fatalf("unit %d = %d, want %d", i, units[i], want[i])
		}
	}
}

// Real clipboard round trip: write a file list, read it back with
// GetClipboardData(CF_HDROP) + DragQueryFileW.
func TestClipboardRoundTrip(t *testing.T) {
	path := `C:\memes\кот орёт.mp4`
	if err := CopyFile(path); err != nil {
		t.Fatalf("CopyFile: %v", err)
	}
	got, err := ReadPaths()
	if err != nil {
		t.Fatalf("ReadPaths: %v", err)
	}
	if len(got) != 1 || got[0] != path {
		t.Fatalf("ReadPaths = %q, want [%q]", got, path)
	}
}
