// Package probe — метаданные медиафайлов через ffprobe (WxH, длительность).
package probe

import (
	"encoding/json"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/fosio/memer/internal/executil"
	"github.com/fosio/memer/internal/paths"
)

// MediaInfo — результаты проба. Нулевые значения — «не удалось узнать».
type MediaInfo struct {
	Width    int // 0 для аудио и неподдерживаемых форматов
	Height   int
	Duration float64 // сек; > 0 у анимированных картинок (webp/avif)
}

// Probe извлекает метаданные через ffprobe. Best-effort: при ошибке
// возвращает пустой MediaInfo (синхронизация не должна падать на одном файле).
func Probe(path string) *MediaInfo {
	// Fast path for png/jpg/gif: read the size with Go decoders instead of
	// spawning ffprobe (50-80 ms per file on Windows).
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif":
		if info, ok := imageConfig(path); ok {
			return info
		}
	}
	cmd := exec.Command(
		paths.FindTool("ffprobe.exe"), "-v", "error",
		"-show_entries", "format=duration:stream=codec_type,width,height,duration",
		"-of", "json", path,
	)
	executil.NoConsole(cmd)
	out, err := cmd.Output()
	if err != nil {
		return &MediaInfo{}
	}

	var payload struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			CodecType string `json:"codec_type"`
			Width     int    `json:"width"`
			Height    int    `json:"height"`
			Duration  string `json:"duration"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &payload); err != nil {
		return &MediaInfo{}
	}

	info := &MediaInfo{}
	for _, s := range payload.Streams {
		switch s.CodecType {
		case "video":
			if info.Width == 0 { // первый видеопоток
				info.Width, info.Height = s.Width, s.Height
				if d := parseDuration(s.Duration); d > 0 {
					info.Duration = d
				}
			}
		case "audio":
			if d := parseDuration(s.Duration); d > 0 && info.Duration == 0 {
				info.Duration = d
			}
		}
	}
	if info.Duration == 0 {
		info.Duration = parseDuration(payload.Format.Duration)
	}
	return info
}

// imageConfig reads width/height of png/jpg/gif without ffprobe.
func imageConfig(path string) (*MediaInfo, bool) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer fh.Close()

	var cfg image.Config
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		cfg, err = png.DecodeConfig(fh)
	case ".jpg", ".jpeg":
		cfg, err = jpeg.DecodeConfig(fh)
	case ".gif":
		cfg, err = gif.DecodeConfig(fh)
	default:
		return nil, false
	}
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, false
	}
	return &MediaInfo{Width: cfg.Width, Height: cfg.Height}, true
}

// IsSupported — поддерживаемые расширения (AGENT.md §5).
var supportedExts = map[string]bool{
	// Изображения (PNG/JPG всегда статичные; GIF — анимированный).
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	// Анимированные изображения (определяются по duration через ffprobe).
	".webp": true, ".avif": true,
	// Видео (H.264/HEVC/AV1/VP9 в контейнерах).
	".mp4": true, ".mkv": true, ".webm": true, ".mov": true,
	// Аудио.
	".opus": true, ".mp3": true, ".ogg": true,
}

// Supported отвечает, поддерживается ли файл по расширению (§5).
func Supported(path string) bool { return supportedExts[strings.ToLower(ext(path))] }

// Classify определяет media_type по расширению и результату проба (§5):
// gif — всегда анимированный; для webp/avif длительность > 0.1 с от ffprobe
// означает мультифреймовый формат (анимированный webp/AVIF). PNG всегда статичный
// (APNG не поддерживается — см. решение в PLAN.md).
func Classify(path string, info *MediaInfo) string {
	switch strings.ToLower(ext(path)) {
	case ".mp4", ".mkv", ".webm", ".mov":
		return "video"
	case ".opus", ".mp3", ".ogg":
		return "audio"
	case ".gif":
		return "animated_image"
	case ".png", ".jpg", ".jpeg":
		return "image"
	}
	if info != nil && info.Duration > 0.1 {
		return "animated_image"
	}
	return "image"
}

func ext(path string) string {
	i := strings.LastIndexByte(path, '.')
	if i < 0 {
		return ""
	}
	return path[i:]
}

func parseDuration(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "N/A" {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v
}
