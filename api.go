package main

import (
	"fmt"
	"sync"

	"github.com/fosio/memer/internal/backend"
	"github.com/fosio/memer/internal/clipboard"
	"github.com/fosio/memer/internal/db"
	"github.com/fosio/memer/internal/nativeplayer"
	"github.com/fosio/memer/internal/paths"
	"github.com/fosio/memer/internal/sysfonts"
	"github.com/fosio/memer/internal/systemtheme"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Api is the Wails service exposed to the frontend through generated bindings.
type Api struct {
	be *backend.Backend

	// Wails handles for native dialogs (R5).
	app *application.App
	win application.Window

	// nativeMu guards the native GStreamer fallback player (R7).
	nativeMu sync.Mutex

	// onHotkeyChanged is called after settings with a new hotkey were saved.
	onHotkeyChanged func(oldKey, newKey string)
}

// OpenNative plays a video in a native GStreamer child window (R7 fallback
// for codecs WebView2 cannot decode, for example HEVC without the Windows
// HEVC extension). The child window covers the whole app window, so the
// frontend hides its own viewer content before calling this.
func (a *Api) OpenNative(id int64) error {
	f, err := a.be.DB.GetFileByID(id)
	if err != nil {
		return err
	}
	if a.win == nil {
		return fmt.Errorf("native video: no window")
	}
	a.nativeMu.Lock()
	defer a.nativeMu.Unlock()
	parent := uintptr(a.win.NativeWindow())
	err = application.InvokeSyncWithError(func() error {
		return nativeplayer.Show(parent, f.FilePath)
	})
	if err != nil {
		return err
	}
	a.be.Log.Info("native video start", "file", f.Filename)
	return nil
}

// CloseNative stops the native fallback player and destroys its child window.
func (a *Api) CloseNative() error {
	a.nativeMu.Lock()
	defer a.nativeMu.Unlock()
	return application.InvokeSyncWithError(nativeplayer.Hide)
}

// Fonts returns the font families installed in Windows for the font picker
// in settings. "Unbounded" (bundled) is always the first entry.
func (a *Api) Fonts() ([]string, error) {
	return sysfonts.List(), nil
}

// PickFolder opens the native Windows folder picker and returns the chosen
// folder. Cancel gives ok=false.
func (a *Api) PickFolder() (string, bool) {
	if a.app == nil {
		return "", false
	}
	d := a.app.Dialog.OpenFile().
		CanChooseFiles(false).
		CanChooseDirectories(true).
		SetTitle("Выберите папку с мемами")
	if a.win != nil {
		d.AttachToWindow(a.win)
	}
	dir, err := d.PromptForSingleSelection()
	if err != nil || dir == "" {
		return "", false
	}
	return dir, true
}

// FileDTO — file data sent to the frontend.
type FileDTO struct {
	ID          int64   `json:"id"`
	Path        string  `json:"path"`
	Filename    string  `json:"filename"`
	DisplayName string  `json:"displayName"`
	CustomName  string  `json:"customName"` // display_name only; empty when it falls back to the file name
	Name        string  `json:"name"`
	MediaType   string  `json:"mediaType"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	Duration    float64 `json:"duration"`
	Size        int64   `json:"size"`
	Rating      int     `json:"rating"`
	Hash        string  `json:"hash"`
	ThumbURL    string  `json:"thumbUrl"`
	MediaURL    string  `json:"mediaUrl"`
}

// ListResponse — one page of files for the grid.
type ListResponse struct {
	Files   []FileDTO `json:"files"`
	HasMore bool      `json:"hasMore"`
}

// FileInfo — file plus its tags (for the edit dialog).
type FileInfo struct {
	File FileDTO  `json:"file"`
	Tags []string `json:"tags"`
}

// TagCount — tag with file count.
type TagCount struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

// SettingsDTO — UI settings for the settings overlay.
type SettingsDTO struct {
	ThemeID     string `json:"themeId"`
	TextColor   string `json:"textColor"`
	BgColor     string `json:"bgColor"`
	Font        string `json:"font"`
	Columns     int    `json:"columns"`
	RatingFirst bool   `json:"ratingFirst"`
	Sort        int    `json:"sort"`
	SortReverse bool   `json:"sortReverse"`
	Hotkey      string `json:"hotkey"`
	AutoAdvance bool   `json:"autoAdvance"`
}

// AppInfo — static info for the frontend.
type AppInfo struct {
	Dirs      []string `json:"dirs"`
	ThumbsDir string   `json:"thumbsDir"`
	DBPath    string   `json:"dbPath"`
}

func toDTO(f db.File, be *backend.Backend) FileDTO {
	name := f.Filename
	custom := ""
	if f.DisplayName != nil && *f.DisplayName != "" {
		name = *f.DisplayName
		custom = name
	}
	thumb := ""
	if f.MediaType != db.MediaAudio {
		thumb = "/thumb/" + f.FileHash + ".png"
	}
	return FileDTO{
		ID:          f.ID,
		Path:        f.FilePath,
		Filename:    f.Filename,
		DisplayName: name,
		CustomName:  custom,
		Name:        name,
		MediaType:   f.MediaType,
		Width:       f.Width,
		Height:      f.Height,
		Duration:    f.Duration,
		Size:        f.FileSize,
		Rating:      f.Rating,
		Hash:        f.FileHash,
		ThumbURL:    thumb,
		MediaURL:    fmt.Sprintf("/media/%d", f.ID),
	}
}

// ListFiles returns one page of files for the grid.
// query — search text (same syntax as before), sort — secondary sort key 0..3.
func (a *Api) ListFiles(query string, ratingFirst bool, sort int, sortReverse bool, limit int, offset int) (ListResponse, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	order := db.Order{RatingFirst: ratingFirst, Secondary: db.SecondaryKey(sort), Reverse: sortReverse}
	if order.Secondary < 0 || order.Secondary > db.MaxSecondaryKey {
		order.Secondary = 0
	}
	rows, err := a.be.DB.SearchFiles(db.ParseSearch(query), order, limit, int64(offset))
	if err != nil {
		return ListResponse{}, err
	}
	files := make([]FileDTO, 0, len(rows))
	for _, f := range rows {
		files = append(files, toDTO(f, a.be))
	}
	a.be.Log.Debug("api: list files", "query", query, "limit", limit, "offset", offset, "got", len(rows))
	return ListResponse{Files: files, HasMore: len(rows) == limit}, nil
}

// FileInfo returns one file plus its tags.
func (a *Api) FileInfo(id int64) (FileInfo, error) {
	f, err := a.be.DB.GetFileByID(id)
	if err != nil {
		return FileInfo{}, err
	}
	tags, err := a.be.DB.GetTagsForFile(id)
	if err != nil {
		tags = nil
	}
	return FileInfo{File: toDTO(f, a.be), Tags: tags}, nil
}

// SetRating sets the file rating (0..10).
func (a *Api) SetRating(id int64, rating int) error {
	return a.be.DB.SetRating(id, rating)
}

// EditFile applies the edit dialog: display name, real filename, rating, tags.
func (a *Api) EditFile(id int64, displayName, filename string, rating int, tags []string) (FileDTO, error) {
	f, err := a.be.ApplyEdit(id, displayName, filename, rating, tags)
	if err != nil {
		return FileDTO{}, err
	}
	return toDTO(f, a.be), nil
}

// EditFileUnique is EditFile for the filter window: when the new real file
// name is taken, 1, 2, ... is appended to the base name before the extension
// instead of failing the rename. Returns the file with the actual name.
func (a *Api) EditFileUnique(id int64, displayName, filename string, rating int, tags []string) (FileDTO, error) {
	f, err := a.be.ApplyEditUnique(id, displayName, filename, rating, tags)
	if err != nil {
		return FileDTO{}, err
	}
	return toDTO(f, a.be), nil
}

// FilterQueue returns new media that were not filtered yet: no rating, no
// tags and no custom display name. Newest first. The filter window walks this
// list.
func (a *Api) FilterQueue(limit int) ([]FileDTO, error) {
	rows, err := a.be.DB.FilterQueue(limit)
	if err != nil {
		return nil, err
	}
	out := make([]FileDTO, 0, len(rows))
	for _, f := range rows {
		out = append(out, toDTO(f, a.be))
	}
	a.be.Log.Debug("api: filter queue", "got", len(out))
	return out, nil
}

// Tags returns all tags with file counts (for the tag panel).
func (a *Api) Tags() ([]TagCount, error) {
	rows, err := a.be.DB.GetTagsWithCount()
	if err != nil {
		return nil, err
	}
	out := make([]TagCount, 0, len(rows))
	for _, t := range rows {
		out = append(out, TagCount{ID: t.ID, Name: t.Name, Count: t.Count})
	}
	return out, nil
}

// SuggestTags returns tags matching a prefix (autocomplete).
func (a *Api) SuggestTags(prefix string, limit int) ([]TagCount, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := a.be.DB.SearchTags(prefix, limit)
	if err != nil {
		return nil, err
	}
	out := make([]TagCount, 0, len(rows))
	for _, t := range rows {
		out = append(out, TagCount{ID: t.ID, Name: t.Name, Count: t.Count})
	}
	return out, nil
}

// RenameTag renames a tag across the whole library.
func (a *Api) RenameTag(oldName, newName string) error {
	return a.be.DB.RenameTag(oldName, newName)
}

// DeleteTag deletes a tag.
func (a *Api) DeleteTag(id int64) error {
	return a.be.DB.DeleteTag(id)
}

// Dirs returns the media roots.
func (a *Api) Dirs() []string { return a.be.Dirs() }

// AddRoot adds a media root, saves config, rescans, restarts the watcher.
func (a *Api) AddRoot(dir string) error {
	return a.be.Add(dir, nil)
}

// RemoveRoot removes a media root, deletes its rows and previews.
func (a *Api) RemoveRoot(dir string) error {
	return a.be.Remove(dir, nil)
}

// Rescan runs a full disk scan (F5).
func (a *Api) Rescan() {
	a.be.Rescan(nil)
}

// CopyFile copies a file to the Windows clipboard as CF_HDROP and marks it copied.
func (a *Api) CopyFile(id int64) error {
	f, err := a.be.DB.GetFileByID(id)
	if err != nil {
		return err
	}
	if err := clipboard.CopyFile(f.FilePath); err != nil {
		return err
	}
	return a.be.DB.MarkCopied(id)
}

// SystemTheme returns "light" or "dark" (Windows app theme).
func (a *Api) SystemTheme() string {
	mode := systemtheme.Mode()
	a.be.Log.Debug("api: system theme", "mode", mode)
	return mode
}

// AppInfo returns paths for the frontend.
func (a *Api) AppInfo() AppInfo {
	info := AppInfo{Dirs: a.be.Dirs(), ThumbsDir: a.be.Thumbs.CacheDir(), DBPath: paths.DBPath()}
	a.be.Log.Debug("api: app info", "dirs", info.Dirs)
	return info
}

// Settings returns the saved UI settings.
func (a *Api) Settings() SettingsDTO {
	s := a.be.Settings()
	return SettingsDTO{
		ThemeID:     s.ThemeID,
		TextColor:   s.TextColor,
		BgColor:     s.BgColor,
		Font:        s.Font,
		Columns:     s.Columns,
		RatingFirst: s.RatingFirst,
		Sort:        s.Sort,
		SortReverse: s.SortReverse,
		Hotkey:      s.Hotkey,
		AutoAdvance: s.AutoAdvance,
	}
}

// SaveSettings stores UI settings in config.toml and re-registers the hotkey
// when it changed. Returns the normalized settings.
func (a *Api) SaveSettings(s SettingsDTO) (SettingsDTO, error) {
	old := a.be.Settings()
	cfg := old
	cfg.ThemeID = s.ThemeID
	cfg.TextColor = s.TextColor
	cfg.BgColor = s.BgColor
	cfg.Font = s.Font
	cfg.Columns = s.Columns
	cfg.RatingFirst = s.RatingFirst
	cfg.Sort = s.Sort
	cfg.SortReverse = s.SortReverse
	cfg.Hotkey = s.Hotkey
	cfg.AutoAdvance = s.AutoAdvance

	saved, err := a.be.SaveSettings(cfg)
	if err != nil {
		return SettingsDTO{}, err
	}
	if saved.Hotkey != old.Hotkey && a.onHotkeyChanged != nil {
		a.onHotkeyChanged(old.Hotkey, saved.Hotkey)
	}
	return SettingsDTO{
		ThemeID:     saved.ThemeID,
		TextColor:   saved.TextColor,
		BgColor:     saved.BgColor,
		Font:        saved.Font,
		Columns:     saved.Columns,
		RatingFirst: saved.RatingFirst,
		Sort:        saved.Sort,
		SortReverse: saved.SortReverse,
		Hotkey:      saved.Hotkey,
		AutoAdvance: saved.AutoAdvance,
	}, nil
}
