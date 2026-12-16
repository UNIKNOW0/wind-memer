package ui

import (
	"image"
	"image/color"
	"image/gif"
	"os"
	"path/filepath"
	"testing"
	"time"

	gdkpixbuf "github.com/diamondburned/gotk4/pkg/gdkpixbuf/v2"
)

// writeTestGIF — валидный 2-кадровый GIF (4×2, задержки 50/100 мс, бесконечный loop).
// ВАЖНО: без Config с палитрой Go-энкодер пишет файл БЕЗ таблиц цветов (writer.go),
// который gdk-pixbuf парсит как статичную картинку — анимация в нём «зависает».
func writeTestGIF(t *testing.T, dir string) string {
	t.Helper()
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}}
	f1 := image.NewPaletted(image.Rect(0, 0, 4, 2), pal)
	f2 := image.NewPaletted(image.Rect(0, 0, 4, 2), pal)
	for x := 0; x < 4; x++ {
		f1.SetColorIndex(x, 0, 0) // кадр 1 — красное
	}
	for x := 2; x < 4; x++ {
		f2.SetColorIndex(x, 0, 1) // кадр 2 — зелёная половина
	}
	g := &gif.GIF{
		Image: []*image.Paletted{f1, f2},
		Delay: []int{5, 10}, // 1/100 с → 50 и 100 мс
		Config: image.Config{
			ColorModel: pal, // GCT в заголовке (writer.go) — без этого файл невалиден
			Width:      4,
			Height:     2,
		},
	}

	path := filepath.Join(dir, "anim.gif")
	fh, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	if err := gif.EncodeAll(fh, g); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestPixbufAnimationGif — нативный путь §11+: GdkPixbufAnimation грузит анимированный GIF,
// кадры идут по Iter (Advance/DelayTime/Pixbuf), зацикливание внутреннее.
func TestPixbufAnimationGif(t *testing.T) {
	path := writeTestGIF(t, t.TempDir())

	anim, err := gdkpixbuf.NewPixbufAnimationFromFile(path)
	if err != nil {
		t.Skipf("gdk-pixbuf без GIF-лоадера в этом окружении (GDK_PIXBUF_MODULE_FILE?): %v", err)
	}
	if anim.IsStaticImage() {
		t.Fatal("want animated, got static")
	}
	if anim.Width() != 4 || anim.Height() != 2 {
		t.Fatalf("size = %dx%d, want 4x2", anim.Width(), anim.Height())
	}

	iter := anim.Iter(nil) // nil = «сейчас», без привязки к системному времени

	// Первый кадр доступен сразу; его задержка — 50 мс (5/100 с).
	if pb := iter.Pixbuf(); pb == nil || pb.Width() != 4 {
		t.Fatal("first frame missing or wrong size")
	}

	// СЕМАНТИКА: Advance(nil) = «перейти к кадру, который должен показываться сейчас» по
	// внутренним часам анимации; true только если кадр реально сменился. Точное совпадение
	// фаз (например, сон ровно на полный цикл 150 мс) даёт false — поэтому опрашиваем с
	// интервалом 20 мс по содержимому пикселя: за окно 900 мс (≫ цикла 150 мс) обязаны
	// наблюдаться оба варианта кадра. Кадр 1 — всё красное; кадр 2 — правая половина зелёная.
	isGreenRight := func(pb *gdkpixbuf.Pixbuf) bool {
		n := pb.NChannels()
		px := pb.Pixels() // (3,0): x=3, y=0
		return px[3*n] < 128 && px[3*n+1] > 128
	}
	var sawRed, sawGreen bool
	start := time.Now()
	for time.Since(start) < 900*time.Millisecond {
		iter.Advance(nil)
		if pb := iter.Pixbuf(); pb != nil && pb.Width() == 4 {
			if isGreenRight(pb) {
				sawGreen = true
			} else {
				sawRed = true
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !sawRed || !sawGreen {
		t.Fatalf("want both frame variants within 900ms (cycle=150ms), got red=%v green=%v", sawRed, sawGreen)
	}
}

// TestPixbufAnimationMissingFile — отсутствующий файл = ошибка, не паника.
func TestPixbufAnimationMissingFile(t *testing.T) {
	if _, err := gdkpixbuf.NewPixbufAnimationFromFile(filepath.Join(t.TempDir(), "nope.gif")); err == nil {
		t.Fatal("want error for missing file")
	}
}
