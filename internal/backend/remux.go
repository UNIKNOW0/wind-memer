package backend

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/executil"
	"github.com/fosio/memer/internal/paths"
)

// Remux cache: one in-flight conversion per file hash.
var (
	remuxMu   sync.Mutex
	remuxWait = map[string]chan struct{}{}
)

// RemuxMP4 converts a MOV file into a cached MP4 for the HTML5 video player
// (R7). The first try is a lossless stream copy; if the codecs do not fit an
// MP4 container, audio is re-encoded to AAC; as a last resort the video is
// transcoded to H.264. The result lives in <cache>/remux/<hash>.mp4 and is
// reused by later opens and seeks.
func (b *Backend) RemuxMP4(f db.File) (string, error) {
	dir := filepath.Join(paths.CacheDir(), "remux")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("remux dir: %w", err)
	}
	out := filepath.Join(dir, f.FileHash+".mp4")
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		return out, nil
	}

	remuxMu.Lock()
	if ch, busy := remuxWait[f.FileHash]; busy {
		remuxMu.Unlock()
		<-ch
		if st, err := os.Stat(out); err == nil && st.Size() > 0 {
			return out, nil
		}
		return "", fmt.Errorf("remux %s: conversion failed", f.Filename)
	}
	ch := make(chan struct{})
	remuxWait[f.FileHash] = ch
	remuxMu.Unlock()
	defer func() {
		remuxMu.Lock()
		delete(remuxWait, f.FileHash)
		remuxMu.Unlock()
		close(ch)
	}()

	ffmpeg := paths.FindTool("ffmpeg.exe")
	attempts := [][]string{
		{"-c", "copy"},
		{"-c:v", "copy", "-c:a", "aac", "-b:a", "192k"},
		{"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-c:a", "aac", "-b:a", "192k"},
	}
	tmp := filepath.Join(dir, f.FileHash+".part.mp4")
	var lastErr error
	for i, codec := range attempts {
		args := []string{"-y", "-hide_banner", "-loglevel", "error", "-i", f.FilePath,
			"-map", "0:v:0?", "-map", "0:a:0?"}
		args = append(args, codec...)
		args = append(args, "-movflags", "+faststart", "-f", "mp4", tmp)
		cmd := exec.Command(ffmpeg, args...)
		executil.NoConsole(cmd)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		msg := strings.TrimSpace(stderr.String())
		if err := cmd.Run(); err == nil {
			if renameErr := os.Rename(tmp, out); renameErr != nil {
				lastErr = fmt.Errorf("remux rename: %w", renameErr)
				_ = os.Remove(tmp)
				continue
			}
			b.Log.Info("remux ok", "file", f.Filename, "attempt", i+1)
			return out, nil
		} else {
			lastErr = fmt.Errorf("ffmpeg: %w: %s", err, msg)
			_ = os.Remove(tmp)
		}
	}
	b.Log.Warn("remux failed", "file", f.Filename, "err", lastErr)
	return "", fmt.Errorf("remux %s: %w", f.Filename, lastErr)
}
