// Package hash — fast content hash (AGENT.md §6.1).
package hash

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"

	"github.com/zeebo/xxh3"
)

// chunk — размер хешируемых фрагментов head/tail (§6.1: по 64 КБ).
const chunk = 64 * 1024

// FastContentHash вычисляет быстрый content hash по формуле AGENT.md §6.1:
//
//	Hash = XXH3(file_size + первые 64 КБ + последние 64 КБ)
//
// Файл целиком не читается (важно для 4K-видео на гигабайты): хеш стабилен при
// переименовании/перемещении файла и позволяет узнать «это тот же файл» по
// новому пути, сохранив теги, рейтинг и кастомное имя. Изменение содержимого
// в зоне head/tail меняет хеш; изменение только посередине — нет (осознанная
// жертва алгоритма: цель — дешёвое обнаружение переименований).
func FastContentHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("hash: open %s: %w", path, err)
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("hash: stat %s: %w", path, err)
	}
	size := st.Size()

	h := xxh3.New()

	// Размер файла — часть входных данных (разные размеры → разные хеши).
	var sizeBuf [8]byte
	binary.BigEndian.PutUint64(sizeBuf[:], uint64(size))
	if _, err := h.Write(sizeBuf[:]); err != nil {
		return "", fmt.Errorf("hash: %s: %w", path, err)
	}

	// Первые 64 КБ (для мелких файлов — весь файл).
	headLen := chunk
	if size < int64(headLen) {
		headLen = int(size)
	}
	head := make([]byte, headLen)
	n, err := f.ReadAt(head, 0)
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("hash: read head %s: %w", path, err)
	}
	if _, err := h.Write(head[:n]); err != nil {
		return "", fmt.Errorf("hash: %s: %w", path, err)
	}

	// Последние 64 КБ. Для файлов до 128 КБ хвост пересекается с головой —
	// это детерминированно и не влияет на корректность.
	if size > int64(chunk) {
		tail := make([]byte, chunk)
		n, err := f.ReadAt(tail, size-int64(chunk))
		if err != nil && err != io.EOF {
			return "", fmt.Errorf("hash: read tail %s: %w", path, err)
		}
		if _, err := h.Write(tail[:n]); err != nil {
			return "", fmt.Errorf("hash: %s: %w", path, err)
		}
	}

	return fmt.Sprintf("%016x", h.Sum64()), nil
}
