// Генератор тестовых фикстур testdata/*.webp (libwebpmux, 100% lossless).
// Исключён из сборки тегом; запуск: go run gen_testdata.go [outdir]
//
// Фикстуры (кадры 8×4 RGBA):
//   anim.webp   — 3 кадра: красный(255,0,0,255) @ts=0, зелёный(0,255,0,255) @ts=100,
//                 полупрозрачный синий(30,50,200,128) @ts=300 → длительности 100/200/оценка;
//   static.webp — один красный кадр (статичный WebP).
//go:build ignore

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"unsafe"
)

/*
#cgo pkg-config: libwebpmux libwebp

#include <webp/mux.h>
#include <webp/encode.h>
#include <stdlib.h>
*/
import "C"

// solid — кадр с пикселем (r,g,b,a). ВАЖНО: энкодер libwebp читает argb-плоскость
// (use_argb=1) в байтовом порядке [B,G,R,A] (эмпирически проверено: вход [10,20,30,40]
// → пиксель r=30,g=20,b=10,a=40), а не «RGBA» — поэтому каналы записываем в этом порядке.
func solid(w, h int, r, g, b, a uint8) []byte {
	buf := make([]byte, w*h*4)
	for i := 0; i < w*h; i++ {
		buf[i*4] = b
		buf[i*4+1] = g
		buf[i*4+2] = r
		buf[i*4+3] = a
	}
	return buf
}

func encodeAnim(w, h int, frames [][]byte, timestamps []int) []byte {
	var opts C.WebPAnimEncoderOptions
	if C.WebPAnimEncoderOptionsInit(&opts) == 0 {
		panic("WebPAnimEncoderOptionsInit")
	}
	opts.anim_params.loop_count = 0 // бесконечный цикл

	enc := C.WebPAnimEncoderNew(C.int(w), C.int(h), &opts)
	if enc == nil {
		panic("WebPAnimEncoderNew")
	}
	defer C.WebPAnimEncoderDelete(enc)

	var config C.WebPConfig
	if C.WebPConfigInit(&config) == 0 {
		panic("WebPConfigInit")
	}
	config.lossless = 1

	for i, fr := range frames {
		var pic C.WebPPicture
		if C.WebPPictureInit(&pic) == 0 {
			panic("WebPPictureInit")
		}
		pic.width = C.int(w)
		pic.height = C.int(h)
		pic.use_argb = 1 // иначе энкодер ждёт YUV-плоскости (y/u/v/a) и падает на их конвертации
		// C-копия буфера: правила указателей cgo запрещают Go-pointer на Go-pointer.
		cfr := (*C.uint8_t)(C.CBytes(fr)) // C-копия (правила указателей cgo); порядок каналов — см. solid()
		pic.argb = (*C.uint32_t)(unsafe.Pointer(cfr))
		pic.argb_stride = C.int(w) // СТРАЙД В ПИКСЕЛЯХ, не байтах
		if C.WebPAnimEncoderAdd(enc, &pic, C.int(timestamps[i]), &config) == 0 {
			panic(fmt.Sprintf("frame %d: %s", i, C.GoString(C.WebPAnimEncoderGetError(enc))))
		}
		C.free(unsafe.Pointer(cfr)) // stdlib.h
	}
	// Терминатор (NULL-кадр): таймкод не меньше последнего — иначе «non-decreasing».
	if C.WebPAnimEncoderAdd(enc, nil, C.int(timestamps[len(timestamps)-1]), nil) == 0 {
		panic(fmt.Sprintf("terminate: %s", C.GoString(C.WebPAnimEncoderGetError(enc))))
	}

	var out C.WebPData
	if C.WebPAnimEncoderAssemble(enc, &out) == 0 {
		panic(fmt.Sprintf("assemble: %s", C.GoString(C.WebPAnimEncoderGetError(enc))))
	}
	defer C.WebPDataClear(&out)
	return C.GoBytes(unsafe.Pointer(out.bytes), C.int(out.size))
}

func main() {
	out := "testdata"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	const w, h = 8, 4
	must := func(name string, data []byte) {
		path := filepath.Join(out, name)
		if err := os.WriteFile(path, data, 0644); err != nil {
			panic(err)
		}
		fmt.Printf("%s: %d bytes\n", path, len(data))
	}

	must("anim.webp", encodeAnim(w, h, [][]byte{
		solid(w, h, 255, 0, 0, 255),   // красный непрозрачный
		solid(w, h, 0, 255, 0, 255),   // зелёный непрозрачный
		solid(w, h, 30, 50, 200, 128), // полупрозрачный синий
	}, []int{0, 100, 300}))

	must("static.webp", encodeAnim(w, h, [][]byte{solid(w, h, 255, 0, 0, 255)}, []int{0}))
}
