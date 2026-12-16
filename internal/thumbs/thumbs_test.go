package thumbs

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/fosio/memer/internal/db"
)

func newGen(t *testing.T) (*Generator, string) {
	t.Helper()
	cacheDir := t.TempDir()
	return New(cacheDir, nil), cacheDir
}

// writePNG создаёт PNG заданного размера и цвета.
func writePNG(t *testing.T, dir, name string, w, h int, c color.Color) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	p := filepath.Join(dir, name)
	fh, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	if err := png.Encode(fh, img); err != nil {
		t.Fatal(err)
	}
	return p
}

func decodePng(t *testing.T, path string) image.Image {
	t.Helper()
	fh, err := os.Open(path)
	if err != nil {
		t.Fatalf("open thumb %s: %v", path, err)
	}
	defer fh.Close()
	img, err := png.Decode(fh)
	if err != nil {
		t.Fatalf("decode thumb %s: %v", path, err)
	}
	return img
}

func TestGeneratePNGScaledDown(t *testing.T) {
	g, cacheDir := newGen(t)
	src := writePNG(t, t.TempDir(), "big.png", 800, 600, color.RGBA{255, 0, 0, 255})

	f := db.File{FilePath: src, FileHash: "hash1", MediaType: db.MediaImage}
	if err := g.Generate(f); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	img := decodePng(t, filepath.Join(cacheDir, "hash1.png"))
	b := img.Bounds()
	if b.Dx() != 300 || b.Dy() != 225 { // 600 × (300/800) = 225
		t.Errorf("thumb size = %dx%d, want 300x225", b.Dx(), b.Dy())
	}
	r, gch, bch, _ := img.At(b.Dx()/2, b.Dy()/2).RGBA()
	if r < 0xF800 || gch > 0x100 || bch > 0x100 { // центр остался красным (CatmullRom на однотоне)
		t.Errorf("center pixel = rgba(%d,%d,%d), want red", r, gch, bch)
	}

	// Идемпотентность: повторный вызов не роняет и не трогает файл.
	if err := g.Generate(f); err != nil {
		t.Errorf("second Generate: %v", err)
	}
}

func TestNoUpscale(t *testing.T) {
	g, cacheDir := newGen(t)
	src := writePNG(t, t.TempDir(), "small.png", 100, 50, color.RGBA{0, 255, 0, 255})

	f := db.File{FilePath: src, FileHash: "hash2", MediaType: db.MediaImage}
	if err := g.Generate(f); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	b := decodePng(t, filepath.Join(cacheDir, "hash2.png")).Bounds()
	if b.Dx() != 100 || b.Dy() != 50 {
		t.Errorf("small image must NOT be upscaled: got %dx%d", b.Dx(), b.Dy())
	}
}

// TestAnimatedFirstFrameOnly проверяет правило §5 «сетка всегда статична»:
// для анимированного изображения в кэше — только первый кадр.
func TestAnimatedFirstFrameOnly(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not in PATH (cannot generate animated fixture)")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "anim.gif") // кадр 1 — красный, кадр 2 — синий
	cmd := exec.Command("ffmpeg", "-v", "error",
		"-f", "lavfi", "-i", "color=c=red:s=64x64:d=1",
		"-f", "lavfi", "-i", "color=c=blue:s=64x64:d=1",
		"-filter_complex", "[0][1]concat=n=2:v=1:a=0", "-y", src)
	if err := cmd.Run(); err != nil {
		t.Skipf("ffmpeg animated gif failed: %v", err)
	}

	g, cacheDir := newGen(t)
	f := db.File{FilePath: src, FileHash: "anim1", MediaType: db.MediaAnimatedImage}
	if err := g.Generate(f); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	img := decodePng(t, filepath.Join(cacheDir, "anim1.png"))
	b := img.Bounds()
	r, _, bch, _ := img.At(b.Dx()/2, b.Dy()/2).RGBA()
	if r < 0xF800 || bch > 0x100 {
		t.Errorf("center = rgba(%d,*%d), want FIRST frame (red); got blue → second frame leaked", r, bch)
	}
}

func TestAudioSkipped(t *testing.T) {
	g, _ := newGen(t)
	f := db.File{FilePath: "/nonexistent/whatever.opus", FileHash: "audio1", MediaType: db.MediaAudio}
	if err := g.Generate(f); err != nil { // аудио не трогает диск — путь может быть чем угодно
		t.Fatalf("Generate(audio): %v", err)
	}
	if g.Exists("audio1") {
		t.Error("audio must not produce a thumbnail (§5)")
	}
}

func TestDelete(t *testing.T) {
	g, _ := newGen(t)
	src := writePNG(t, t.TempDir(), "d.png", 64, 64, color.RGBA{1, 2, 3, 255})
	f := db.File{FilePath: src, FileHash: "h-del", MediaType: db.MediaImage}
	if err := g.Generate(f); err != nil {
		t.Fatal(err)
	}
	if !g.Exists("h-del") {
		t.Fatal("thumb not created")
	}
	g.Delete("h-del")
	if g.Exists("h-del") {
		t.Error("Delete did not remove the thumb")
	}
	g.Delete("does-not-exist") // отсутствие файла — не ошибка (§6.2)
}

func TestVideoFFmpegThumbnailer(t *testing.T) {
	if _, err := exec.LookPath("ffmpegthumbnailer"); err != nil {
		t.Skip("ffmpegthumbnailer not in PATH")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not in PATH (cannot generate fixture)")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "gen.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error",
		"-f", "lavfi", "-i", "color=c=blue:s=640x360:d=1:r=10",
		"-frames:v", "10", "-pix_fmt", "yuv420p", "-y", out)
	if err := cmd.Run(); err != nil {
		t.Skipf("ffmpeg fixture failed: %v", err)
	}

	g, cacheDir := newGen(t)
	f := db.File{FilePath: out, FileHash: "vid1", MediaType: db.MediaVideo}
	if err := g.Generate(f); err != nil {
		t.Fatalf("Generate(video): %v", err)
	}
	b := decodePng(t, filepath.Join(cacheDir, "vid1.png")).Bounds()
	if b.Dx() > 300 || b.Dy() > 300 {
		t.Errorf("video thumb too large: %dx%d (max side must be ≤300)", b.Dx(), b.Dy())
	}
	r, _, bch, _ := decodePng(t, filepath.Join(cacheDir, "vid1.png")).At(b.Dx()/2, b.Dy()/2).RGBA()
	if r > 0x200 || bch < 0xF800 { // исходник синий: red мал, blue велик
		t.Errorf("center = rgba(%d,*,%d), want blue-ish", r, bch)
	}
}
