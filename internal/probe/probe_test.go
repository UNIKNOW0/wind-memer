package probe

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// png/jpg/gif размеры читаются Go-декодером, без запуска ffprobe.
func TestProbeImageFastPath(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pic.png")
	fh, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 123, 45))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	if err := png.Encode(fh, img); err != nil {
		t.Fatal(err)
	}
	fh.Close()

	info := Probe(p)
	if info.Width != 123 || info.Height != 45 {
		t.Errorf("image size = %dx%d, want 123x45", info.Width, info.Height)
	}
	if info.Duration != 0 {
		t.Errorf("image duration = %v, want 0", info.Duration)
	}
}

func TestProbeGeneratedVideo(t *testing.T) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not in PATH")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not in PATH (cannot generate fixture)")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "gen.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error",
		"-f", "lavfi", "-i", "color=c=red:s=320x240:d=1:r=10",
		"-frames:v", "10", "-pix_fmt", "yuv420p", "-y", out)
	if err := cmd.Run(); err != nil {
		t.Skipf("ffmpeg fixture generation failed: %v", err)
	}

	info := Probe(out)
	if info.Width != 320 || info.Height != 240 {
		t.Errorf("dimensions = %dx%d, want 320x240", info.Width, info.Height)
	}
	if math.Abs(info.Duration-1.0) > 0.3 {
		t.Errorf("duration = %.3f, want ~1.0s", info.Duration)
	}
}

func TestProbeMissingFileIsEmpty(t *testing.T) {
	info := Probe(filepath.Join(t.TempDir(), "nope.mp4"))
	if info == nil || info.Width != 0 || info.Duration != 0 {
		t.Errorf("expected empty MediaInfo for missing file, got %+v", info)
	}
}

func TestClassifyByExtension(t *testing.T) {
	cases := []struct {
		path string
		info *MediaInfo
		want string
	}{
		{"a.png", nil, "image"},
		{"b.jpg", &MediaInfo{Width: 10}, "image"},
		{"c.gif", nil, "animated_image"}, // gif — всегда анимированный (§5)
		{"d.mp4", nil, "video"},
		{"e.mkv", nil, "video"},
		{"f.mov", nil, "video"},
		{"g.opus", nil, "audio"},
		{"h.mp3", nil, "audio"},
		{"i.ogg", nil, "audio"},
		// мультифреймовые форматы: длительность от ffprobe → animated_image.
		{"anim.webp", &MediaInfo{Duration: 2.5}, "animated_image"},
		{"anim.avif", &MediaInfo{Duration: 0.4}, "animated_image"},
		{"static.webp", nil, "image"},
	}
	for _, c := range cases {
		if got := Classify(c.path, c.info); got != c.want {
			t.Errorf("Classify(%q, %+v) = %q, want %q", c.path, c.info, got, c.want)
		}
	}
}

func TestSupported(t *testing.T) {
	for _, p := range []string{"x.png", "X.JPG", "y.GIF", "z.webp", "v.avif", "a.mp4", "b.mkv", "c.webm", "d.mov", "e.opus", "f.mp3", "g.ogg"} {
		if !Supported(p) {
			t.Errorf("Supported(%q) = false, want true", p)
		}
	}
	for _, p := range []string{"doc.txt", "noext", "x.pdf", "y.exe"} {
		if Supported(p) {
			t.Errorf("Supported(%q) = true, want false", p)
		}
	}
}
