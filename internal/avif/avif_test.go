package avif

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// writeTestPNG — монохромный PNG w×h.
func writeTestPNG(t *testing.T, dir, name string, c color.Color) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 4))
	for x := 0; x < 8; x++ {
		for y := 0; y < 4; y++ {
			img.Set(x, y, c)
		}
	}
	path := filepath.Join(dir, name)
	fh, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	if err := png.Encode(fh, img); err != nil {
		t.Fatal(err)
	}
	return path
}

// writeTestAVIF — анимированный AVIF (2 кадра: красный/зелёный, ~10 fps) через avifenc.
func writeTestAVIF(t *testing.T, dir string, frames ...string) string {
	t.Helper()
	if _, err := exec.LookPath("avifenc"); err != nil {
		t.Skip("avifenc не в PATH (libavif-пакет?) — пропуск")
	}
	out := filepath.Join(dir, "anim.avif")
	// timescale=100, длительность кадра 10 тик → 10*1000/100 = 100 мс на кадр.
	args := append([]string{"-q", "60", "--timescale", "100", "--duration", "10"}, frames...)
	args = append(args, out)
	if o, err := exec.Command("avifenc", args...).CombinedOutput(); err != nil {
		t.Skipf("avifenc: %v: %s", err, o)
	}
	return out
}

// TestAvifAnimation — полный путь §11+: Open → кадры по Next() с таймингами из файла,
// пиксели кадра 0/кадра 1 различаются, в конце — зацикливание (Reset → первый кадр).
func TestAvifAnimation(t *testing.T) {
	dir := t.TempDir()
	f1 := writeTestPNG(t, dir, "red.png", color.RGBA{255, 0, 0, 255})
	f2 := writeTestPNG(t, dir, "green.png", color.RGBA{0, 255, 0, 255})
	path := writeTestAVIF(t, dir, f1, f2)

	dec, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer dec.Close()

	if dec.IsStatic() {
		t.Fatal("want animated (2 frames), got static")
	}

	// Три Next(): кадр 0 (красный), кадр 1 (зелёный), кадр 2 = wrap после конца (Reset → снова красный).
	var px [3]struct{ r, g uint8 }
	msTotal := int64(0)
	for i := 0; i < 3; i++ {
		rgba, w, h, ms, err := dec.Next()
		if err != nil {
			t.Fatalf("Next #%d: %v", i+1, err)
		}
		if w != 8 || h != 4 {
			t.Fatalf("size = %dx%d, want 8x4", w, h)
		}
		if ms <= 0 || ms > 2000 {
			t.Fatalf("delayMs = %d, want (0, 2000]", ms)
		}
		msTotal += ms
		px[i].r, px[i].g = rgba[0], rgba[1] // пиксель (0,0)
	}

	isRed := func(p struct{ r, g uint8 }) bool { return p.r > 200 && p.g < 64 }
	isGreen := func(p struct{ r, g uint8 }) bool { return p.r < 64 && p.g > 200 }
	if !isRed(px[0]) {
		t.Fatalf("frame 0: pixel(0,0) = R%d G%d, want red", px[0].r, px[0].g)
	}
	if !isGreen(px[1]) {
		t.Fatalf("frame 1: pixel(0,0) = R%d G%d, want green", px[1].r, px[1].g)
	}
	if !isRed(px[2]) {
		t.Fatalf("wrap frame: pixel(0,0) = R%d G%d, want red again (Reset)", px[2].r, px[2].g)
	}
	t.Logf("delays sum=%d ms over 3 frames", msTotal)
}

// TestAvifStatic — одиночное изображение → IsStatic.
func TestAvifStatic(t *testing.T) {
	dir := t.TempDir()
	f1 := writeTestPNG(t, dir, "red.png", color.RGBA{255, 0, 0, 255})
	path := writeTestAVIF(t, dir, f1)

	dec, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer dec.Close()
	if !dec.IsStatic() {
		t.Fatal("want static (1 frame), got animated")
	}
}

// writeTestPNG4x2Quadrants — 64×32: четыре квадранта с разной яркостью (серая шкала),
// чтобы ошибки координат в подвыборке были видны по содержимому.
func writeTestPNG4x2(t *testing.T, dir string) string {
	t.Helper()
	const w, h = 64, 32
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			var v uint8
			switch {
			case y < h/2 && x < w/2:
				v = 0 // TL — чёрный
			case y < h/2:
				v = 85 // TR — тёмно-серый
			case x < w/2:
				v = 170 // BL — средне-серый
			default:
				v = 255 // BR — белый
			}
			img.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	path := filepath.Join(dir, "quad.png")
	fh, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	if err := png.Encode(fh, img); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestAvifYuv420Subsampling — регрессия: Y-плоскость в 420 имеет ПОЛНОЕ разрешение и
// адресуется по (x,y), а не по подвыбранным (x/2,y/2) (тогда «правый нижний» квадрант
// читался бы из левого верхнего — «картинка в картинке»). Файл форсится в 420 флагом -y.
func TestAvifYuv420Subsampling(t *testing.T) {
	dir := t.TempDir()
	in := writeTestPNG4x2(t, dir)
	out := filepath.Join(dir, "quad.avif")
	args := []string{"-q", "60", "-y", "420", in, out}
	if o, err := exec.Command("avifenc", args...).CombinedOutput(); err != nil {
		t.Skipf("avifenc: %v: %s", err, o)
	}

	dec, err := Open(out)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer dec.Close()

	rgba, w, h, _, err := dec.Next()
	if err != nil {
		t.Fatal(err)
	}
	if w != 64 || h != 32 {
		t.Fatalf("size = %dx%d, want 64x32", w, h)
	}

	px := func(x, y int) uint8 { return rgba[(y*w+x)*4] } // серая шкала: R==G==B
	want := map[[2]int]uint8{{8, 4}: 0, {56, 4}: 85, {8, 27}: 170, {56, 27}: 255}
	for pos, exp := range want {
		got := px(pos[0], pos[1])
		if d := int(got) - int(exp); d < -30 || d > 30 {
			t.Fatalf("px(%d,%d) = %d, want ~%d (±30): Y-плоскость адресуется по неверным координатам?", pos[0], pos[1], got, exp)
		}
	}
}

// TestAvifMissingFile — отсутствующий файл = ошибка, не паника.
func TestAvifMissingFile(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "nope.avif")); err == nil {
		t.Fatal("want error for missing file")
	}
}
