// Command memer — Windows UI on WebView2 (Wails v3).
//
// The Go backend (config, DB, scan, watcher, log, roots) is shared with the
// old GTK4 entry point in cmd/memer, which stays as a fallback until R9.
package main

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/fosio/memer/internal/backend"
	"github.com/fosio/memer/internal/paths"
	"github.com/fosio/memer/internal/webviewmem"
	"github.com/fosio/memer/internal/winmsg"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend
var frontendFiles embed.FS

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "startup error:", err)
		winmsg.Error("memer", err.Error())
		os.Exit(1)
	}
}

func run() error {
	be, err := backend.Start()
	if err != nil {
		return err
	}
	defer be.Close()

	sub, err := fs.Sub(frontendFiles, "frontend")
	if err != nil {
		return err
	}

	api := &Api{be: be}

	appOpts := application.Options{
		Name:        "memer",
		Description: "meme library manager",
		Logger:      be.Log,
		Services: []application.Service{
			application.NewService(api),
		},
		Assets: application.AssetOptions{
			Handler: appAssets(be, application.AssetFileServerFS(sub)),
		},
	}
	// Dev/verification helper: MEMER_CDP_PORT opens the WebView2 remote
	// debugging port, so a test can run JS in the real window.
	if port := os.Getenv("MEMER_CDP_PORT"); port != "" {
		appOpts.Windows.AdditionalBrowserArgs = append(appOpts.Windows.AdditionalBrowserArgs,
			"--remote-debugging-port="+port)
	}
	app := application.New(appOpts)

	be.OnChange = func() { app.Event.Emit("changed") }

	url := "/"
	if h := os.Getenv("MEMER_UI_HASH"); h != "" {
		url += "#" + h
	}
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "memer",
		Width:            1200,
		Height:           760,
		Frameless:        true,
		BackgroundColour: application.NewRGB(11, 11, 12),
		Windows: application.WindowsWindow{
			DisableFramelessWindowDecorations: true,
		},
		URL: url,
	})
	api.app = app
	api.win = win
	webviewmem.Install(win, be.Log)

	showWindow := func() {
		win.Show()
		win.Focus()
		// Let the frontend put focus back into the search box after every show
		// (tray click, tray menu, global hotkey).
		app.Event.Emit("shown")
	}
	hideWindow := func() {
		_ = api.CloseNative()
		win.Hide()
	}
	toggleWindow := func() {
		if win.IsVisible() {
			hideWindow()
		} else {
			showWindow()
		}
	}

	setupTray(app, be, win, showWindow, hideWindow, toggleWindow, api)

	win.Show()

	// Dev/verification helpers: hide/show the window on a timer, so the
	// memory bridge (R8) can be measured without a user click.
	if ms := envMillis("MEMER_TEST_HIDE_MS"); ms > 0 {
		go func() {
			time.Sleep(ms)
			application.InvokeAsync(hideWindow)
		}()
	}
	if ms := envMillis("MEMER_TEST_SHOW_MS"); ms > 0 {
		go func() {
			time.Sleep(ms)
			application.InvokeAsync(showWindow)
		}()
	}

	if err := app.Run(); err != nil {
		return err
	}
	return nil
}

// envMillis reads a positive delay in milliseconds from an env variable.
func envMillis(name string) time.Duration {
	v := os.Getenv(name)
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(n) * time.Millisecond
}

// setupTray creates the Wails system tray (show / hide / quit + click shows
// the window) and registers the global hotkey (re-registered on settings save).
func setupTray(app *application.App, be *backend.Backend, win application.Window,
	show, hide, toggle func(), api *Api) {

	tray := app.SystemTray.New()
	tray.SetTooltip("memer")
	if icon, err := os.ReadFile(filepath.Join(paths.ExeDir(), "memer.ico")); err == nil {
		tray.SetIcon(icon)
	}

	menu := application.NewMenu()
	menu.Add("Показать").OnClick(func(*application.Context) { show() })
	menu.Add("Скрыть").OnClick(func(*application.Context) { hide() })
	menu.Add("Выход").OnClick(func(*application.Context) { app.Quit() })
	tray.SetMenu(menu)
	tray.OnClick(func() { show() })

	registerHotkey := func(key string) error {
		if key == "" {
			return nil
		}
		return app.GlobalShortcut.Register(key, toggle)
	}

	hotkey := be.Hotkey()
	if err := registerHotkey(hotkey); err != nil {
		be.Log.Warn("hotkey", "key", hotkey, "err", err)
	}

	api.onHotkeyChanged = func(oldKey, newKey string) {
		if oldKey != "" {
			_ = app.GlobalShortcut.Unregister(oldKey)
		}
		if err := registerHotkey(newKey); err != nil {
			be.Log.Warn("hotkey", "key", newKey, "err", err)
		}
	}
}
