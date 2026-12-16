package webp

import (
	"os"
	"path/filepath"
	"testing"
)

// Фикстуры testdata/*.webp — lossless WebP 8×4, сгенерированы gen_testdata.go
// (libwebpmux): anim.webp = красный(255,0,0,255) @ts=0 → зелёный(0,255,0,255) @ts=100 →
// полупрозрачный синий(30,50,200,128) @ts=300; static.webp = один красный кадр.

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("fixture %s: %v (сгенерировать: go run gen_testdata.go testdata)", name, err)
	}
	return data
}

func writeWebP(t *testing.T, dir string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, "anim.webp")
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

type px struct{ r, g, b, a uint8 }

func isRed(p px) bool   { return p.r > 200 && p.g < 64 }
func isGreen(p px) bool { return p.g > 200 && p.r < 64 }

// TestWebPAnimation — полный путь: Open → кадры по Next(), точные per-frame тайминги
// (в т.ч. переменная длительность), пиксели, зацикливание (Reset → первый кадр).
func TestWebPAnimation(t *testing.T) {
	const w, h = 8, 4
	path := writeWebP(t, t.TempDir(), fixture(t, "anim.webp"))

	dec, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer dec.Close()

	if dec.IsStatic() {
		t.Fatal("want animated (3 frames), got static")
	}
	if n := dec.FrameCount(); n != 3 {
		t.Fatalf("FrameCount = %d, want 3", n)
	}
	cw, ch := dec.CanvasSize()
	if cw != w || ch != h {
		t.Fatalf("canvas = %dx%d, want %dx%d", cw, ch, w, h)
	}

	var got [4]px
	for i := 0; i < 4; i++ { // 4-й Next() = wrap после Reset
		rgba, rw, rh, ms, err := dec.Next()
		if err != nil {
			t.Fatalf("Next #%d: %v", i+1, err)
		}
		if rw != w || rh != h {
			t.Fatalf("size = %dx%d, want %dx%d", rw, rh, w, h)
		}
		p := px{rgba[0], rgba[1], rgba[2], rgba[3]} // пиксель (0,0)
		got[i] = p
		t.Logf("frame %d: RGBA(%d,%d,%d,%d) delay=%d ms", i, p.r, p.g, p.b, p.a, ms)

		switch i {
		case 0:
			if !isRed(p) {
				t.Fatalf("frame 0 = R%d G%d B%d A%d, want red opaque", p.r, p.g, p.b, p.a)
			}
			if ms != 100 { // ts[1]-ts[0] = 100 мс — точный тайминг из файла
				t.Fatalf("delay frame 0 = %d, want 100", ms)
			}
		case 1:
			if !isGreen(p) {
				t.Fatalf("frame 1 = R%d G%d B%d A%d, want green opaque", p.r, p.g, p.b, p.a)
			}
			if ms != 200 { // ts[2]-ts[1] = 200 мс — переменная длительность
				t.Fatalf("delay frame 1 = %d, want 200", ms)
			}
		case 2:
			if p.b < 150 || p.r > 96 {
				t.Fatalf("frame 2 = R%d G%d B%d A%d, want blue-ish translucent", p.r, p.g, p.b, p.a)
			}
			if ms <= 0 { // длительность последнего кадра (оценка энкодером/кламп ≥16)
				t.Fatalf("delay frame 2 = %d, want > 0", ms)
			}
		default: // wrap
			if !isRed(p) {
				t.Fatalf("wrap frame = R%d G%d B%d A%d, want red again (Reset)", p.r, p.g, p.b, p.a)
			}
			if ms != 100 {
				t.Fatalf("delay wrap = %d, want 100", ms)
			}
		}
	}

	// Полупрозрачный кадр: alpha не должен быть «слит» в непрозрачность.
	if got[2].a < 64 || got[2].a > 255 {
		t.Fatalf("frame 2 alpha = %d, want translucent (0..255)", got[2].a)
	}
}

// TestWebPStatic — одиночное изображение → IsStatic.
func TestWebPStatic(t *testing.T) {
	dir := t.TempDir()
	path := writeWebP(t, dir, fixture(t, "static.webp"))

	dec, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer dec.Close()
	if !dec.IsStatic() {
		t.Fatal("want static (1 frame), got animated")
	}
}

// TestWebPMissingFile — отсутствующий файл = ошибка, не паника.
func TestWebPMissingFile(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "nope.webp")); err == nil {
		t.Fatal("want error for missing file")
	}
}
