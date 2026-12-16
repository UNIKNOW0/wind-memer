package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/fosio/memer/internal/backend"
	"github.com/fosio/memer/internal/db"
)

// mediaTypes maps media extensions to the Content-Type sent to WebView2.
var mediaTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".avif": "image/avif",
	".mp4":  "video/mp4",
	".webm": "video/webm",
	".mkv":  "video/x-matroska",
	".mov":  "video/quicktime",
	".mp3":  "audio/mpeg",
	".ogg":  "audio/ogg",
	".opus": "audio/ogg",
}

// appAssets serves the static frontend plus dynamic /thumb/ and /media/ paths.
// Requests go through the WebView2 asset handler (no network socket).
func appAssets(be *backend.Backend, static http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/thumb/"):
			serveThumb(w, r, be)
		case strings.HasPrefix(r.URL.Path, "/media/"):
			serveMedia(w, r, be)
		case strings.HasPrefix(r.URL.Path, "/play/"):
			servePlay(w, r, be)
		default:
			static.ServeHTTP(w, r)
		}
	})
}

// serveThumb serves the cached preview /thumb/<hash>.png. On a cache miss the
// preview is generated on demand (deduplicated inside the generator).
func serveThumb(w http.ResponseWriter, r *http.Request, be *backend.Backend) {
	name := strings.TrimPrefix(r.URL.Path, "/thumb/")
	hash := strings.TrimSuffix(name, ".png")
	if hash == "" || hash == name || strings.ContainsAny(hash, `/\`) || strings.Contains(hash, "..") {
		http.NotFound(w, r)
		return
	}
	p := be.Thumbs.Path(hash)
	if _, err := os.Stat(p); err != nil {
		if f, err2 := be.DB.GetFileByHash(hash); err2 == nil {
			_ = be.Thumbs.Generate(f)
		}
	}
	be.Log.Debug("assets: thumb", "hash", hash)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("Content-Type", "image/png")
	http.ServeFile(w, r, p)
}

// serveMedia serves the original file /media/<id> with range support (video
// seeking). Content-Type is set explicitly from the extension.
func serveMedia(w http.ResponseWriter, r *http.Request, be *backend.Backend) {
	f, ok := lookupFile(w, r, be, "/media/")
	if !ok {
		return
	}
	serveFile(w, r, f.FilePath, be)
}

// servePlay serves the file for the HTML5 <video> player (/play/<id>).
// MOV is remuxed to a cached MP4 first (R7); everything else is served as is.
func servePlay(w http.ResponseWriter, r *http.Request, be *backend.Backend) {
	f, ok := lookupFile(w, r, be, "/play/")
	if !ok {
		return
	}
	ext := strings.ToLower(filepath.Ext(f.FilePath))
	if ext == ".mov" {
		mp4, err := be.RemuxMP4(f)
		if err != nil {
			be.Log.Warn("assets: play remux failed", "id", f.ID, "err", err)
			http.Error(w, "cannot prepare video", http.StatusInternalServerError)
			return
		}
		be.Log.Debug("assets: play (remux)", "id", f.ID)
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, mp4)
		return
	}
	be.Log.Debug("assets: play", "id", f.ID, "ext", ext)
	serveFile(w, r, f.FilePath, be)
}

// lookupFile parses /prefix/<id> and loads the DB row plus checks the file.
func lookupFile(w http.ResponseWriter, r *http.Request, be *backend.Backend, prefix string) (db.File, bool) {
	rest := strings.TrimPrefix(r.URL.Path, prefix)
	idStr := rest
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		idStr = rest[:i]
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return db.File{}, false
	}
	f, err := be.DB.GetFileByID(id)
	if err != nil {
		http.NotFound(w, r)
		return db.File{}, false
	}
	st, err := os.Stat(f.FilePath)
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return db.File{}, false
	}
	return f, true
}

// serveFile sends a local file with a Content-Type from the extension map.
func serveFile(w http.ResponseWriter, r *http.Request, path string, be *backend.Backend) {
	if ct, ok := mediaTypes[strings.ToLower(filepath.Ext(path))]; ok {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "no-cache")
	be.Log.Debug("assets: media", "path", path, "range", r.Header.Get("Range"))
	http.ServeFile(w, r, path)
}
