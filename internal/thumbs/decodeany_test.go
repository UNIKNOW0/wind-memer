package thumbs

import (
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// smallImage — 2×2 RGBA с известными пикселями.
func smallImage() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(i % 251)
	}
	return img
}

// Быстрый путь: расширение .png → декодер по расширению.
func TestDecodeAnyByExtension(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.png")
	fh, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	if err := png.Encode(fh, smallImage()); err != nil {
		t.Fatal(err)
	}

	img := DecodeAny(path)
	if img == nil {
		t.Fatal("DecodeAny: nil for valid .png")
	}
	if b := img.Bounds(); b.Dx() != 2 || b.Dy() != 2 {
		t.Fatalf("bounds = %v, want 2×2", b)
	}
}

// Лгущее расширение: JPEG-байты внутри файла .gif → найден по содержимому.
func TestDecodeAnyLyingExtension(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lying.gif")
	fh, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	if err := jpeg.Encode(fh, smallImage(), nil); err != nil {
		t.Fatal(err)
	}

	img := DecodeAny(path)
	if img == nil {
		t.Fatal("DecodeAny: JPEG inside .gif not found by content")
	}
	if b := img.Bounds(); b.Dx() != 2 || b.Dy() != 2 {
		t.Fatalf("bounds = %v, want 2×2", b)
	}
}
