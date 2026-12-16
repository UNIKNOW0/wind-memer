// Package sysfonts lists the font families installed in Windows, for the
// font picker in settings. It uses the GDI font enumeration (EnumFontFamiliesExW)
// with a small C callback that appends UTF-8 face names.
package sysfonts

/*
#cgo LDFLAGS: -lgdi32 -luser32

#include <windows.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
	char *data;
	size_t len;
	size_t cap;
} FontBuf;

static void buf_append(FontBuf *b, const char *s, size_t n) {
	if (b->len + n + 1 > b->cap) {
		size_t cap = b->cap ? b->cap * 2 : 4096;
		while (cap < b->len + n + 1) { cap *= 2; }
		char *p = (char*)realloc(b->data, cap);
		if (p == NULL) { return; }
		b->data = p;
		b->cap = cap;
	}
	memcpy(b->data + b->len, s, n);
	b->len += n;
	b->data[b->len] = 0;
}

static int CALLBACK font_proc(const LOGFONTW *lf, const TEXTMETRICW *tm, DWORD type, LPARAM lParam) {
	(void)tm; (void)type;
	FontBuf *b = (FontBuf*)lParam;
	if (lf->lfFaceName[0] == L'@') { return 1; }
	char utf8[256];
	int n = WideCharToMultiByte(CP_UTF8, 0, lf->lfFaceName, -1, utf8, sizeof(utf8), NULL, NULL);
	if (n <= 1) { return 1; }
	buf_append(b, utf8, (size_t)(n - 1));
	buf_append(b, "\n", 1);
	return 1;
}

static char *memer_list_fonts(size_t *outLen) {
	HDC dc = GetDC(NULL);
	if (dc == NULL) { *outLen = 0; return NULL; }
	LOGFONTW lf;
	memset(&lf, 0, sizeof(lf));
	lf.lfCharSet = DEFAULT_CHARSET;
	FontBuf b;
	memset(&b, 0, sizeof(b));
	EnumFontFamiliesExW(dc, &lf, (FONTENUMPROCW)font_proc, (LPARAM)&b, 0);
	ReleaseDC(NULL, dc);
	if (b.data == NULL) { b.data = (char*)malloc(1); if (b.data != NULL) { b.data[0] = 0; } }
	*outLen = b.len;
	return b.data;
}

static void memer_free_fonts(char *p) { free(p); }
*/
import "C"

import (
	"sort"
	"strings"
)

// List returns the installed font family names, sorted case-insensitively.
// "Unbounded" is always present (it is bundled into the app).
func List() []string {
	var n C.size_t
	ptr := C.memer_list_fonts(&n)
	if ptr == nil {
		return []string{"Unbounded"}
	}
	text := C.GoString(ptr)
	C.memer_free_fonts(ptr)

	seen := map[string]bool{"unbounded": true}
	out := []string{"Unbounded"}
	for _, line := range strings.Split(text, "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, name)
	}
	rest := out[1:]
	sort.SliceStable(rest, func(i, j int) bool {
		return strings.ToLower(rest[i]) < strings.ToLower(rest[j])
	})
	return out
}
