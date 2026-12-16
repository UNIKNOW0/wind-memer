// Package clipboard — Windows clipboard support for copying files (AGENT.md §12).
//
// Format: CF_HDROP (a file list, the same format Explorer uses). Telegram
// Desktop, Discord and Explorer paste files from it. No external process and
// no text/uri-list on Windows.
package clipboard

/*
#cgo LDFLAGS: -luser32 -lshell32

#include <windows.h>
#include <shellapi.h>
#include <string.h>

static int openClip(void) {
    for (int i = 0; i < 20; i++) {
        if (OpenClipboard(NULL)) return 1;
        Sleep(10);
    }
    return 0;
}

// Put a ready CF_HDROP payload on the clipboard. Returns 1 on success.
static int memer_set_hdrop(const void *data, size_t len) {
    HGLOBAL h = GlobalAlloc(GMEM_MOVEABLE, len);
    if (!h) return 0;
    void *p = GlobalLock(h);
    if (!p) { GlobalFree(h); return 0; }
    memcpy(p, data, len);
    GlobalUnlock(h);

    if (!openClip()) { GlobalFree(h); return 0; }
    EmptyClipboard();
    if (!SetClipboardData(CF_HDROP, h)) {
        GlobalFree(h);
        CloseClipboard();
        return 0;
    }
    // Preferred DropEffect = DROPEFFECT_COPY: other apps offer "Paste", not "Move".
    UINT fmt = RegisterClipboardFormatW(L"Preferred DropEffect");
    if (fmt != 0) {
        HGLOBAL he = GlobalAlloc(GMEM_MOVEABLE, sizeof(DWORD));
        if (he) {
            void *pe = GlobalLock(he);
            if (pe) {
                *(DWORD *)pe = DROPEFFECT_COPY;
                GlobalUnlock(he);
                if (!SetClipboardData(fmt, he)) GlobalFree(he);
            } else {
                GlobalFree(he);
            }
        }
    }
    CloseClipboard();
    return 1;
}

// Number of files in the clipboard CF_HDROP list.
// -1 = no CF_HDROP data, -2 = cannot open the clipboard.
static int memer_hdrop_count(void) {
    if (!IsClipboardFormatAvailable(CF_HDROP)) return -1;
    if (!openClip()) return -2;
    HDROP h = (HDROP)GetClipboardData(CF_HDROP);
    int n = -3;
    if (h != NULL) n = (int)DragQueryFileW(h, 0xFFFFFFFF, NULL, 0);
    CloseClipboard();
    return n;
}

// Copy one path from the clipboard CF_HDROP list into buf (UTF-16).
// Returns the number of characters, 0 on error.
static int memer_hdrop_get(int index, WCHAR *buf, int cch) {
    if (!openClip()) return 0;
    HDROP h = (HDROP)GetClipboardData(CF_HDROP);
    int len = 0;
    if (h != NULL) len = (int)DragQueryFileW(h, (UINT)index, buf, (UINT)cch);
    CloseClipboard();
    return len;
}
*/
import "C"

import (
	"fmt"
	"path/filepath"
	"unicode/utf16"
	"unsafe"
)

const dropFilesHeader = 20 // sizeof(DROPFILES) on x64

// CopyFile puts one file path on the clipboard as CF_HDROP.
func CopyFile(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("clipboard: abs %q: %w", path, err)
	}
	return CopyFiles([]string{abs})
}

// CopyFiles puts a list of file paths on the clipboard as CF_HDROP.
func CopyFiles(paths []string) error {
	if len(paths) == 0 {
		return fmt.Errorf("clipboard: empty file list")
	}
	abs := make([]string, 0, len(paths))
	for _, p := range paths {
		a, err := filepath.Abs(p)
		if err != nil {
			return fmt.Errorf("clipboard: abs %q: %w", p, err)
		}
		abs = append(abs, a)
	}

	payload := BuildHDrop(abs)
	if len(payload) == 0 {
		return fmt.Errorf("clipboard: empty payload")
	}
	if C.memer_set_hdrop(unsafe.Pointer(&payload[0]), C.size_t(len(payload))) == 0 {
		return fmt.Errorf("clipboard: SetClipboardData(CF_HDROP) failed")
	}
	return nil
}

// BuildHDrop builds the CF_HDROP payload: a DROPFILES header plus a
// UTF-16 path list with a NUL after every path and one more NUL at the end.
// Wide (Unicode) format is set in the header.
func BuildHDrop(paths []string) []byte {
	var list []uint16
	for _, p := range paths {
		list = append(list, utf16.Encode([]rune(p))...)
		list = append(list, 0)
	}
	list = append(list, 0) // extra NUL at the end of the list

	buf := make([]byte, dropFilesHeader+len(list)*2)
	putU32(buf[0:], uint32(dropFilesHeader)) // pFiles
	// pt.x, pt.y and fNC stay zero.
	putU32(buf[16:], 1) // fWide = 1
	for i, v := range list {
		putU16(buf[dropFilesHeader+i*2:], v)
	}
	return buf
}

// ReadPaths returns the file list from the clipboard (CF_HDROP).
// Used by tests and diagnostics.
func ReadPaths() ([]string, error) {
	n := int(C.memer_hdrop_count())
	if n < 0 {
		if n == -1 {
			return nil, fmt.Errorf("clipboard: no CF_HDROP data")
		}
		return nil, fmt.Errorf("clipboard: cannot open clipboard")
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		buf := make([]uint16, 1024)
		for {
			l := int(C.memer_hdrop_get(C.int(i), (*C.WCHAR)(unsafe.Pointer(&buf[0])), C.int(len(buf))))
			if l == 0 {
				break
			}
			if l < len(buf) {
				out = append(out, string(utf16.Decode(buf[:l])))
				break
			}
			buf = make([]uint16, l+1) // buffer too small — grow and retry
		}
	}
	return out, nil
}

func putU16(b []byte, v uint16) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
}

func putU32(b []byte, v uint32) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
}
