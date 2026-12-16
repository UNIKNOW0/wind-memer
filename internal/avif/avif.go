// Package avif — потоковое воспроизведение анимированных AVIF через системную libavif (C API).
//
// В отличие от «выгрузить все кадры в память» (DecodeAll), здесь в RAM живёт только
// ТЕКУЩИЙ кадр: libavif декодирует кадры по одному под запросом (avifDecoderNextImage)
// и переиспользует собственные буферы. YUV→RGBA конвертация — в C, в переиспользуемом
// буфере декодера (GdkPixbuf из него копирует данные, поэтому буфер можно перезаписать).
package avif

/*
#cgo pkg-config: libavif

#include <avif/avif.h>
#include <stdlib.h>

// YUV→RGBA конвертер (thin wrapper вокруг avifImageYUVToRGB — нативный
// SIMD-путь libavif при сборке с libyuv). Встроен в preamble, как cgo-helpers
// в player.go: static, single-translation-unit.
static void avif_yuv_to_rgba(const avifImage *img, uint8_t *out) {
	avifRGBImage rgb;
	avifRGBImageSetDefaults(&rgb, img); // width/height из img, alphaValue=255, format по умолчанию
	rgb.format = AVIF_RGB_FORMAT_RGBA;
	rgb.depth = 8;              // рендерим RGBA8 даже для 16-битных источников
	rgb.pixels = out;
	rgb.rowBytes = img->width * 4;
	(void)avifImageYUVToRGB(img, &rgb);
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// Decoder — открытая AVIF-анимация: один текущий кадр в RAM, кадры по запросу.
type Decoder struct {
	dec     *C.avifDecoder
	rgbaBuf []byte // переиспользуемый RGBA8 буфер текущего кадра (w*h*4)
}

// Open — открыть файл и распарсить контейнер (avifDecoderCreate + SetIOFile + Parse).
// Статичный AVIF тоже возвращается корректно — проверяйте IsStatic().
func Open(path string) (*Decoder, error) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	dec := C.avifDecoderCreate()
	if dec == nil {
		return nil, fmt.Errorf("avif: avifDecoderCreate")
	}
	dec.maxThreads = 1
	if r := C.avifDecoderSetIOFile(dec, cpath); r != C.AVIF_RESULT_OK {
		C.avifDecoderDestroy(dec)
		return nil, fmt.Errorf("avif: SetIOFile: %s", resultName(r))
	}
	if r := C.avifDecoderParse(dec); r != C.AVIF_RESULT_OK {
		C.avifDecoderDestroy(dec)
		return nil, fmt.Errorf("avif: Parse (файл не AVIF?): %s", resultName(r))
	}
	return &Decoder{dec: dec}, nil
}

// Close — освободить декодер. Повторный вызов безопасен.
func (d *Decoder) Close() {
	if d == nil || d.dec == nil {
		return
	}
	C.avifDecoderDestroy(d.dec)
	d.dec = nil
	d.rgbaBuf = nil
}

// IsStatic — статичное изображение (не анимация).
func (d *Decoder) IsStatic() bool { return int(d.dec.imageCount) <= 1 }

// Next — декодировать следующий кадр в переиспользуемый буфер и вернуть RGBA8 (w*h*4),
// размеры и время показа кадра в мс (из decoder->imageTiming.durationInTimescales / timescale).
// В конце файла — avifDecoderReset() → снова первый кадр (зацикливание).
func (d *Decoder) Next() (rgba []byte, w, h int, delayMs int64, err error) {
	dec := d.dec
	if dec == nil {
		return nil, 0, 0, 0, fmt.Errorf("avif: decoder closed")
	}

	if r := C.avifDecoderNextImage(dec); r != C.AVIF_RESULT_OK {
		// Конец последовательности → зацикливание с начала (Reset возвращает состояние после Parse).
		C.avifDecoderReset(dec)
		if r = C.avifDecoderNextImage(dec); r != C.AVIF_RESULT_OK {
			return nil, 0, 0, 0, fmt.Errorf("avif: NextImage: %s", resultName(r))
		}
	}

	img := dec.image // в libavif 1.x — указатель на текущее изображение
	w, h = int(img.width), int(img.height)
	if cap(d.rgbaBuf) < w*h*4 {
		d.rgbaBuf = make([]byte, w*h*4)
	}
	C.avif_yuv_to_rgba(img, (*C.uchar)(unsafe.Pointer(&d.rgbaBuf[0])))

	// Тайминг: timescale — «Гц» медиа (единиц времени в секунду).
	timescale := uint64(dec.timescale)
	frameDur := dec.imageTiming.durationInTimescales
	if timescale > 0 && frameDur > 0 {
		delayMs = int64(frameDur) * 1000 / int64(timescale)
	} else {
		delayMs = 100 // таймингов в файле нет → разумный дефолт
	}
	if delayMs < 34 {
		delayMs = 34 // «как можно быстрее» → ~30 fps, не крутим main-loop (как в pixbuf-пути)
	}

	return d.rgbaBuf, w, h, delayMs, nil
}

// resultName — человекочитаемое имя результата (libavif 1.x: avifResultToString).
func resultName(r C.avifResult) string { return C.GoString(C.avifResultToString(r)) }
