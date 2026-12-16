// Package thumbs — генерация статичных превью (AGENT.md §5).
//
// Сетка всегда статична: для видео и анимированных картинок в кэш сохраняется
// только первый статичный кадр в формате .png, максимальная ширина 300px.
// Кэш: <cacheDir>/<file_hash>.png — хеш стабилен при переименовании (§6.1),
// поэтому превью переживает смену пути файла.
package thumbs

import (
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/gen2brain/avif"
	"golang.org/x/image/draw"
	"golang.org/x/image/webp"

	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/executil"
	"github.com/fosio/memer/internal/paths"
)

// maxThumbWidth — максимальная ширина превью в сетке (§5). Мелкие изображения
// НЕ масштабируются вверх.
const maxThumbWidth = 300

// Generator создаёт и хранит превью в кэше <cacheDir>/<file_hash>.png.
type Generator struct {
	cacheDir string
	log      *slog.Logger

	mu       sync.Mutex
	inflight map[string]struct{} // защита от параллельной генерации одного хеша
}

// New создаёт генератор и каталог кэша (best-effort: при ошибке MkdirAll
// ошибки проявятся при первой же генерации).
func New(cacheDir string, log *slog.Logger) *Generator {
	if log == nil {
		log = slog.Default()
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		log.Warn("thumbs: create cache dir", "dir", cacheDir, "err", err)
	}
	return &Generator{cacheDir: cacheDir, log: log, inflight: make(map[string]struct{})}
}

// CacheDir — каталог кэша.
func (g *Generator) CacheDir() string { return g.cacheDir }

// Path — путь превью в кэше для хеша (§5: <hash>.png).
func (g *Generator) Path(fileHash string) string {
	return filepath.Join(g.cacheDir, fileHash+".png")
}

// Exists — есть ли превью уже в кэше.
func (g *Generator) Exists(fileHash string) bool {
	_, err := os.Stat(g.Path(fileHash))
	return err == nil
}

// Delete удаляет превью из кэша при удалении файла (§6.2 Remove).
// Отсутствие файла — не ошибка.
func (g *Generator) Delete(fileHash string) {
	if err := os.Remove(g.Path(fileHash)); err != nil && !os.IsNotExist(err) {
		g.log.Warn("thumbs: delete", "hash", fileHash, "err", err)
	}
}

// Generate создаёт превью для файла, если его ещё нет в кэше (§5).
// Аудио — превью не генерируется (вернётся nil без файла на диске).
func (g *Generator) Generate(f db.File) error {
	if f.MediaType == db.MediaAudio {
		return nil // §5: у аудио нет превью-изображения
	}

	path := g.Path(f.FileHash)
	if _, err := os.Stat(path); err == nil {
		return nil // уже в кэше — идемпотентно
	}

	// Дедепликация параллельных вызовов (watch-события + backfill при старте).
	g.mu.Lock()
	if _, busy := g.inflight[f.FileHash]; busy {
		g.mu.Unlock()
		return nil // другая goroutine уже генерирует
	}
	g.inflight[f.FileHash] = struct{}{}
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		delete(g.inflight, f.FileHash)
		g.mu.Unlock()
	}()

	if _, err := os.Stat(path); err == nil {
		return nil // повторная проверка после захвата слота
	}

	// Видео — только через ffmpegthumbnailer (Go-декодеров видео нет).
	if f.MediaType == db.MediaVideo {
		return g.generateExternal(f, path)
	}

	// Картинки и анимированные картинки: нативный Go-декод первого кадра.
	img, err := decodeFirstFrame(f.FilePath)
	if img != nil && err == nil {
		return g.saveImage(img, path)
	}
	// Нативный декодер не справился (анимированный webp и т.п.) —
	// fallback на ffmpegthumbnailer.
	g.log.Debug("thumbs: native decode failed, falling back", "path", f.FilePath, "err", err)
	return g.generateExternal(f, path)
}

// generateExternal — ffmpeg: first still frame, max width 300px (§5).
// Windows has no ffmpegthumbnailer, so ffmpeg.exe does the same job.
func (g *Generator) generateExternal(f db.File, outPath string) error {
	// ffmpeg picks the output format from the extension, so the temp file ends with .png.
	tmp := strings.TrimSuffix(outPath, ".png") + ".tmp.png"
	cmd := exec.Command(paths.FindTool("ffmpeg.exe"),
		"-y", "-v", "error",
		"-i", f.FilePath,
		"-frames:v", "1",
		"-vf", fmt.Sprintf("scale='min(%d,iw)':-2", maxThumbWidth),
		tmp,
	)
	executil.NoConsole(cmd)
	if err := cmd.Run(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("thumbs: ffmpeg %s: %w", f.FilePath, err)
	}
	if err := os.Rename(tmp, outPath); err != nil { // atomic in the same folder
		os.Remove(tmp)
		return fmt.Errorf("thumbs: rename %s: %w", outPath, err)
	}
	return nil
}

// saveImage — ресайз (только уменьшение до maxThumbWidth) и запись PNG.
func (g *Generator) saveImage(img image.Image, outPath string) error {
	bounds := img.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return errors.New("thumbs: empty image")
	}

	var dst image.Image
	if srcW > maxThumbWidth {
		dstH := (srcH*maxThumbWidth + srcW/2) / srcW // округление в большую сторону
		scaled := image.NewRGBA(image.Rect(0, 0, maxThumbWidth, dstH))
		draw.CatmullRom.Scale(scaled, scaled.Bounds(), img, bounds, draw.Over, nil)
		dst = scaled
	} else {
		dst = img // мелкие изображения не масштабируются вверх (§5: «максимальная ширина»)
	}

	tmp := outPath + ".tmp"
	fh, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("thumbs: create %s: %w", tmp, err)
	}
	err = func() error {
		defer fh.Close()
		if err := png.Encode(fh, dst); err != nil {
			return fmt.Errorf("thumbs: encode %s: %w", tmp, err)
		}
		return fh.Sync()
	}()
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, outPath); err != nil { // атомарно в пределах каталога
		os.Remove(tmp)
		return fmt.Errorf("thumbs: rename %s: %w", outPath, err)
	}
	return nil
}

// DecodeFirstFrame — нативный Go-декод первого кадра по расширению (§5): png,
// jpg, gif, webp, avif. Публичный для просмотрщика (§11).
func DecodeFirstFrame(path string) (image.Image, error) {
	return decodeFirstFrame(path)
}

// allDecoders — все нативные декодеры (для поиска по содержимому, см. DecodeAny).
var allDecoders = []func(io.Reader) (image.Image, error){
	jpeg.Decode, png.Decode, gif.Decode, webp.Decode,
	func(r io.Reader) (image.Image, error) { return avif.Decode(r) }, // у avif.Decode вариадический аргумент
}

// DecodeAny — Go-декод первого кадра без доверия к расширению (§11): быстрый путь
// по расширению; при неудаче пробует все декодеры по содержимому (файлы с лгущим
// расширением, например JPEG внутри .gif). nil = ни один не справился.
func DecodeAny(path string) image.Image {
	if img, err := decodeFirstFrame(path); err == nil && img != nil {
		return img
	}
	fh, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer fh.Close()
	for _, dec := range allDecoders {
		// Каждый декодер начинает с начала файла: предыдущий мог прочитать часть.
		if _, err := fh.Seek(0, io.SeekStart); err != nil {
			return nil // обычный файл всегда seek'ится; прочее — не наш случай
		}
		if img, err := dec(fh); err == nil && img != nil {
			return img
		}
	}
	return nil
}

// decodeFirstFrame — нативный Go-декод первого кадра по расширению (§5):
// png, jpg, gif, webp, avif (stdlib + gen2brain/avif).
func decodeFirstFrame(path string) (image.Image, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()

	var img image.Image
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		img, err = png.Decode(fh)
	case ".jpg", ".jpeg":
		img, err = jpeg.Decode(fh)
	case ".gif":
		img, err = gif.Decode(fh) // первый кадр
	case ".webp":
		img, err = webp.Decode(fh)
	case ".avif":
		img, err = avif.Decode(fh)
	default:
		return nil, fmt.Errorf("thumbs: unsupported extension %q", filepath.Ext(path))
	}
	if err != nil {
		return nil, err
	}
	return img, nil
}
