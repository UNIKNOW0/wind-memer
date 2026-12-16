package hash

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDeterministicAndDistinct(t *testing.T) {
	dir := t.TempDir()
	a1 := writeFile(t, dir, "a1.bin", randomBytes(t, 10_000))
	a2 := writeFile(t, dir, "a2.bin", randomBytes(t, 10_000))

	h1a, err := FastContentHash(a1)
	if err != nil {
		t.Fatal(err)
	}
	if h1b, _ := FastContentHash(a1); h1a != h1b {
		t.Errorf("hash not deterministic: %s vs %s", h1a, h1b)
	}
	h2, _ := FastContentHash(a2)
	if h1a == h2 {
		t.Error("different content produced equal hashes")
	}
}

func TestRenamePreservesHash(t *testing.T) {
	dir := t.TempDir()
	p := writeFile(t, dir, "before.bin", randomBytes(t, 200_000))
	old, _ := FastContentHash(p)

	renamed := filepath.Join(dir, "after.bin")
	if err := os.Rename(p, renamed); err != nil {
		t.Fatal(err)
	}
	new_, _ := FastContentHash(renamed)
	if old != new_ {
		t.Errorf("rename changed hash: %s → %s (spec §6.1)", old, new_)
	}
}

func TestTailSensitivity(t *testing.T) {
	dir := t.TempDir()
	data := randomBytes(t, 300*1024)
	p := writeFile(t, dir, "big.bin", data)
	h1, _ := FastContentHash(p)

	mutated := append([]byte(nil), data...)
	mutated[len(mutated)-1] ^= 0xFF // последний байт — в зоне tail
	writeFile(t, dir, "big2.bin", mutated)
	h2, _ := FastContentHash(filepath.Join(dir, "big2.bin"))
	if h1 == h2 {
		t.Error("tail change not detected")
	}
}

func TestMiddleChangeIgnored(t *testing.T) {
	dir := t.TempDir()
	data := randomBytes(t, 300*1024)
	p := writeFile(t, dir, "mid.bin", data)
	h1, _ := FastContentHash(p)

	mutated := append([]byte(nil), data...)
	mid := len(mutated) / 2 // середина: вне head(64КБ) и tail(64КБ) для 300КБ файла
	mutated[mid] ^= 0xFF
	writeFile(t, dir, "mid2.bin", mutated)
	h2, _ := FastContentHash(filepath.Join(dir, "mid2.bin"))
	if h1 != h2 {
		t.Error("middle-only change must NOT change the fast hash (documented property §6.1)")
	}
}

func TestSmallAndEmptyFiles(t *testing.T) {
	dir := t.TempDir()
	empty := writeFile(t, dir, "empty.bin", nil)
	small := writeFile(t, dir, "small.bin", []byte("hello"))

	for i := 0; i < 2; i++ { // стабильность при повторных вызовах
		e1, err := FastContentHash(empty)
		if err != nil {
			t.Fatal(err)
		}
		s1, _ := FastContentHash(small)
		if e2, _ := FastContentHash(empty); e1 != e2 {
			t.Error("empty file hash unstable")
		}
		if s2, _ := FastContentHash(small); s1 != s2 {
			t.Error("small file hash unstable")
		}
	}
	e, _ := FastContentHash(empty)
	s, _ := FastContentHash(small)
	if e == s {
		t.Error("empty and small files hashed equal")
	}
}
