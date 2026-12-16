// Package webp — потоковое воспроизведение анимированных WebP через системные
// libwebp/libwebpdemux (C API).
//
// Кадры декодируются по одному под запросом: libwebp сама блендит каждый кадр в
// собственный переиспользуемый RGBA8-холст (canvas) с SIMD, так что в RAM живёт
// только текущий кадр + 1–3 МБ сжатого битстрима. Next() копирует холст в
// переиспользуемый Go-буфер (внутренний холст перезаписывается следующим GetNext).
package webp

/*
#cgo pkg-config: libwebpdemux libwebp

#include <webp/demux.h>
*/
import "C"

import (
	"fmt"
	"os"
	"runtime"
	"unsafe"
)

// Decoder — открытая WebP-анимация: кадры по одному, тайминги из файла.
type Decoder struct {
	dec        *C.WebPAnimDecoder
	data       []byte         // сжатый битстрим: demuxer держит на него УКАЗАТЕЛЬ → должен жить до Close()
	pin        runtime.Pinner // пинует backing-массив data (правила указателей cgo)
	canvasW    int
	canvasH    int
	frameCount int
	durs       []int64 // время показа каждого кадра, мс (WebPIterator.duration) — точные тайминги
	rgbaBuf    []byte  // переиспользуемый RGBA8-буфер холста (canvasW*canvasH*4)
	idx        int     // индекс следующего к кадра в текущем цикле
}

// Open — прочитать файл и создать аним-декодер (MODE_RGBA, многопоточный).
// Статичный WebP тоже возвращается корректно — проверяйте IsStatic().
func Open(path string) (*Decoder, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("webp: %w", err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("webp: пустой файл")
	}

	var opts C.WebPAnimDecoderOptions
	if C.WebPAnimDecoderOptionsInit(&opts) == 0 {
		return nil, fmt.Errorf("webp: OptionsInit (несовпадение версий demux?)")
	}
	opts.color_mode = C.MODE_RGBA // полный холст в RGBA8 — прямо под GdkMemoryTexture
	opts.use_threads = 1          // декод кадра по 2 потокам

	// Пиним backing-массив: указатель cgo не может ссылаться на непиненный Go-pointer.
	var pin runtime.Pinner
	pinned := unsafe.Pointer(&raw[0]) // сам Pinner живёт в структуре, Unpin в Close()
	pin.Pin(pinned)

	data := C.WebPData{bytes: (*C.uint8_t)(pinned), size: C.size_t(len(raw))}
	dec := C.WebPAnimDecoderNew(&data, &opts)
	if dec == nil {
		return nil, fmt.Errorf("webp: WebPAnimDecoderNew (файл не WebP?)")
	}

	var info C.WebPAnimInfo
	if C.WebPAnimDecoderGetInfo(dec, &info) == 0 {
		C.WebPAnimDecoderDelete(dec)
		return nil, fmt.Errorf("webp: GetInfo")
	}

	d := &Decoder{
		dec:        dec,
		pin:        pin,
		data:       raw, // удерживаем битстрим: demuxer не копирует данные (WebPDemux держит указатель)
		canvasW:    int(info.canvas_width),
		canvasH:    int(info.canvas_height),
		frameCount: int(info.frame_count),
	}

	// Тайминги: per-frame duration из демоуксера — точные даже для переменной частоты и
	// последнего кадра (из кумулятивных таймкодов длительность последнего не вычислить).
	d.durs = make([]int64, d.frameCount)
	dmux := C.WebPAnimDecoderGetDemuxer(dec) // принадлежит dec; живёт до Delete
	for i := 0; i < d.frameCount; i++ {
		var it C.WebPIterator
		if C.WebPDemuxGetFrame(dmux, C.int(i+1), &it) == 0 { // нумерация КАДРОВ 1-based (0 = последний!)
			d.durs[i] = -1 // не удалось → Next() подставит дефолт
		} else {
			d.durs[i] = int64(it.duration)
			C.WebPDemuxReleaseIterator(&it)
		}
	}

	return d, nil
}

// Close — освободить декодер (вместе с внутренним demuxer'ом). Повторный вызов безопасен.
func (d *Decoder) Close() {
	if d == nil || d.dec == nil {
		return
	}
	C.WebPAnimDecoderDelete(d.dec)
	d.pin.Unpin() // C-сторона битстримом больше не пользуется — снимаем пин
	d.dec = nil
	d.data = nil // теперь Go-срез можно собирать
	d.rgbaBuf = nil
}

// IsStatic — статичное изображение (не анимация).
func (d *Decoder) IsStatic() bool { return d.frameCount <= 1 }

// CanvasSize — размер полного холста (кадры могут быть меньше и смещены, но GetNext
// всегда возвращает полностью реконструированный холст этого размера).
func (d *Decoder) CanvasSize() (w, h int) { return d.canvasW, d.canvasH }

// FrameCount — количество кадров в файле.
func (d *Decoder) FrameCount() int { return d.frameCount }

// Next — следующий кадр: полностью реконструированный RGBA8-холст (canvasW*canvasH*4),
// его размеры и время показа в мс. В конце последовательности — Reset → снова первый
// кадр (зацикливание). Возвращаемый срез ПЕРЕИСПОЛЬЗУЕТСЯ: копировать данные нужно до
// следующего вызова Next().
func (d *Decoder) Next() (rgba []byte, w, h int, delayMs int64, err error) {
	if d.dec == nil {
		return nil, 0, 0, 0, fmt.Errorf("webp: decoder closed")
	}

	var buf *C.uint8_t
	var ts C.int
	// WebPAnimDecoderGetNext возвращает int (bool-как-int), не cgo _Bool.
	if C.WebPAnimDecoderGetNext(d.dec, &buf, &ts) == 0 {
		// Конец последовательности → зацикливание с начала.
		C.WebPAnimDecoderReset(d.dec)
		d.idx = 0
		if C.WebPAnimDecoderGetNext(d.dec, &buf, &ts) == 0 {
			return nil, 0, 0, 0, fmt.Errorf("webp: GetNext после Reset")
		}
	}

	w, h = d.canvasW, d.canvasH
	n := w * h * 4
	if cap(d.rgbaBuf) < n {
		d.rgbaBuf = make([]byte, n)
	}
	copy(d.rgbaBuf[:n], unsafe.Slice((*byte)(unsafe.Pointer(buf)), n))

	ms := d.durs[d.idx]
	d.idx++
	if ms < 0 {
		ms = 100 // тайминг не извлёкся → разумный дефолт (~10 fps)
	}
	if ms < 16 {
		ms = 16 // «как можно быстрее»/ноль → клампим, не крутим main-loop на предельной частоте
	}

	return d.rgbaBuf, w, h, ms, nil
}
