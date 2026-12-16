// Package backend — shared application state for every Windows UI variant.
// It owns logging, config, the SQLite database, startup scan, thumbs,
// the folder watcher and the media roots list.
package backend

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/fosio/memer/internal/config"
	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/paths"
	"github.com/fosio/memer/internal/syncer"
	"github.com/fosio/memer/internal/thumbs"
)

// Backend owns everything behind the UI.
type Backend struct {
	DB     *db.DB
	Thumbs *thumbs.Generator
	Syncer *syncer.Syncer
	Log    *slog.Logger

	// OnChange, when set, is called after roots or scans changed the DB.
	// The Wails layer uses it to emit an event to the frontend.
	OnChange func()

	mu      sync.Mutex
	cfg     *config.Config
	cfgPath string
	cancel  context.CancelFunc
	logFile *os.File
}

// Start opens folders, logging, config, database, thumbs and media roots,
// runs the startup scan and starts the watcher.
func Start() (*Backend, error) {
	if err := paths.EnsureDirs(); err != nil {
		return nil, fmt.Errorf("dirs: %w", err)
	}
	setupRuntimeEnv()

	logFile, err := openLog(paths.LogPath())
	if err != nil {
		return nil, fmt.Errorf("log: %w", err)
	}
	level := slog.LevelInfo
	if os.Getenv("MEMER_DEBUG") != "" {
		level = slog.LevelDebug
	}
	base := slog.NewTextHandler(logFile, &slog.HandlerOptions{Level: level})
	log := slog.New(filterHandler{next: base})
	slog.SetDefault(log)

	cfg, err := config.Load(paths.ConfigPath())
	if err != nil {
		_ = logFile.Close()
		return nil, fmt.Errorf("config: %w", err)
	}
	log.Info("start", "os", "windows", "db", paths.DBPath(), "config", paths.ConfigPath())

	database, err := db.Open(paths.DBPath())
	if err != nil {
		_ = logFile.Close()
		return nil, fmt.Errorf("db: %w", err)
	}

	gen := thumbs.New(paths.ThumbsDir(), log)

	syncr := syncer.New(database, cfg.WorkDirs, log)
	syncr.Thumbs = gen

	stats, err := syncr.FullScan()
	if err != nil {
		log.Warn("startup scan", "err", err)
	}
	if stats != nil {
		log.Info("scan", "added", stats.Added, "moved", stats.Moved, "removed", stats.Removed)
	}
	count, _ := database.CountFiles()
	log.Info("db", "path", paths.DBPath(), "files", count, "roots", cfg.WorkDirs)

	b := &Backend{
		DB:      database,
		Thumbs:  gen,
		Syncer:  syncr,
		Log:     log,
		cfg:     cfg,
		cfgPath: paths.ConfigPath(),
		logFile: logFile,
	}
	b.startWatcher()
	return b, nil
}

// Close stops the watcher and closes the database and the log file.
func (b *Backend) Close() {
	b.stopWatcher()
	if b.DB != nil {
		_ = b.DB.Close()
	}
	if b.logFile != nil {
		_ = b.logFile.Close()
	}
}

// AutoAdvance reports the auto-advance config value.
func (b *Backend) AutoAdvance() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg.AutoAdvance
}

// Hotkey reports the global hotkey from config.
func (b *Backend) Hotkey() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg.Hotkey
}

// Dirs returns the current media root list.
func (b *Backend) Dirs() []string { return b.Syncer.Dirs() }

// Add adds a media root, saves config.toml, rescans and restarts the watcher.
// done runs after the rescan (from a background goroutine).
func (b *Backend) Add(dir string, done func()) error {
	if dir == "" {
		return fmt.Errorf("roots: empty folder")
	}
	return b.change(func(cfg *config.Config) {
		cfg.WorkDirs, _ = config.AddWorkDir(cfg.WorkDirs, dir)
	}, done)
}

// Remove removes a media root, deletes its rows and previews, restarts the watcher.
func (b *Backend) Remove(dir string, done func()) error {
	return b.change(func(cfg *config.Config) {
		cfg.WorkDirs = config.RemoveWorkDir(cfg.WorkDirs, dir)
	}, done)
}

// Rescan runs a full disk scan (F5). done runs after the scan.
func (b *Backend) Rescan(done func()) {
	go func() {
		stats, err := b.Syncer.FullScan()
		if err != nil {
			b.Log.Warn("rescan", "err", err)
		} else if stats != nil {
			b.Log.Info("rescan", "added", stats.Added, "moved", stats.Moved, "removed", stats.Removed)
		}
		if done != nil {
			done()
		}
		b.notify()
	}()
}

func (b *Backend) notify() {
	if b.OnChange != nil {
		b.OnChange()
	}
}

func (b *Backend) change(mutate func(*config.Config), done func()) error {
	b.mu.Lock()
	cfg := *b.cfg
	cfg.WorkDirs = append([]string(nil), b.cfg.WorkDirs...)
	mutate(&cfg)
	// An empty list means the default root (AGENT.md §3).
	if len(cfg.WorkDirs) == 0 {
		if d := paths.DefaultWorkDir(); d != "" {
			cfg.WorkDirs = []string{filepath.Clean(d)}
		}
	}
	if err := config.Save(b.cfgPath, &cfg); err != nil {
		b.mu.Unlock()
		return err
	}
	b.cfg = &cfg
	removed, err := b.Syncer.SetDirs(cfg.WorkDirs)
	if err != nil {
		b.Log.Warn("roots: set dirs", "err", err)
	}
	if removed > 0 {
		b.Log.Info("roots: removed files", "count", removed)
	}
	b.restartWatcherLocked()
	b.Log.Info("roots changed", "dirs", cfg.WorkDirs)
	b.mu.Unlock()

	go func() {
		stats, err := b.Syncer.FullScan()
		if err != nil {
			b.Log.Warn("roots scan", "err", err)
		} else if stats != nil {
			b.Log.Info("roots scan", "added", stats.Added, "moved", stats.Moved, "removed", stats.Removed)
		}
		if done != nil {
			done()
		}
		b.notify()
	}()
	return nil
}

// startWatcher starts the fsnotify watcher for the current roots.
func (b *Backend) startWatcher() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.restartWatcherLocked()
}

// stopWatcher stops the watcher (app exit).
func (b *Backend) stopWatcher() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
}

// restartWatcherLocked cancels the old watcher and starts a new one.
// Caller holds b.mu.
func (b *Backend) restartWatcherLocked() {
	if b.cancel != nil {
		b.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel = cancel
	go func() {
		if err := b.Syncer.Watch(ctx); err != nil {
			b.Log.Warn("watch", "err", err)
		}
	}()
}

// setupRuntimeEnv points GStreamer (and the GTK fallback runtime, when
// present) at the files that ship next to memer.exe in the dist layout.
func setupRuntimeEnv() {
	exe := paths.ExeDir()
	isDir := func(p string) bool {
		st, err := os.Stat(p)
		return err == nil && st.IsDir()
	}

	if d := filepath.Join(exe, "lib", "gstreamer-1.0"); isDir(d) {
		os.Setenv("GST_PLUGIN_SYSTEM_PATH", d)
		os.Setenv("GST_PLUGIN_SYSTEM_PATH_1_0", d)
		os.Setenv("GST_PLUGIN_PATH", d)
	}
	if f := filepath.Join(exe, "gst-plugin-scanner.exe"); isDir(exe) {
		if st, err := os.Stat(f); err == nil && !st.IsDir() {
			os.Setenv("GST_PLUGIN_SCANNER", f)
		}
	}

	cacheIn := filepath.Join(exe, "lib", "gdk-pixbuf-2.0", "2.10.0", "loaders.cache")
	if data, err := os.ReadFile(cacheIn); err == nil {
		loaderDir := filepath.Join(exe, "lib", "gdk-pixbuf-2.0", "2.10.0", "loaders") + `\`
		escDir := strings.ReplaceAll(loaderDir, `\`, `\\`)
		text := strings.ReplaceAll(string(data),
			`lib\\gdk-pixbuf-2.0\\2.10.0\\loaders\\`, escDir)
		cacheOut := filepath.Join(paths.DataDir(), "loaders.cache")
		if err := os.WriteFile(cacheOut, []byte(text), 0o644); err == nil {
			os.Setenv("GDK_PIXBUF_MODULE_FILE", cacheOut)
		}
	}

	if d := filepath.Join(exe, "share", "glib-2.0", "schemas"); isDir(d) {
		os.Setenv("GSETTINGS_SCHEMA_DIR", d)
	}
}

// filterHandler drops noisy GLib INFO records. Warnings and errors pass through.
type filterHandler struct{ next slog.Handler }

func (h filterHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.next.Enabled(ctx, l)
}

func (h filterHandler) Handle(ctx context.Context, r slog.Record) error {
	drop := false
	r.Attrs(func(a slog.Attr) bool {
		switch a.Key {
		case "glib_domain":
			if r.Level < slog.LevelWarn {
				drop = true
				return false
			}
		case "glib_old_log_api":
			if r.Level < slog.LevelError {
				drop = true
				return false
			}
		}
		return true
	})
	if drop {
		return nil
	}
	return h.next.Handle(ctx, r)
}

func (h filterHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return filterHandler{next: h.next.WithAttrs(attrs)}
}

func (h filterHandler) WithGroup(name string) slog.Handler {
	return filterHandler{next: h.next.WithGroup(name)}
}

// openLog opens memer.log for appending. When the file is over 5 MB it is
// rotated to memer.log.1 (AGENT.md §16).
func openLog(path string) (*os.File, error) {
	const maxLogSize = 5 * 1024 * 1024
	if st, err := os.Stat(path); err == nil && st.Size() > maxLogSize {
		old := path + ".1"
		_ = os.Remove(old)
		_ = os.Rename(path, old)
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
}
