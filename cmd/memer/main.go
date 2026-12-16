// Command memer — GTK4 UI entry point (old look, fallback until the WebView2
// redesign replaces it in R9). There is no console; see memer.log.
package main

import (
	"os"

	"github.com/fosio/memer/internal/backend"
	"github.com/fosio/memer/internal/ui"
	"github.com/fosio/memer/internal/winmsg"
)

func main() {
	be, err := backend.Start()
	if err != nil {
		winmsg.Error("memer", err.Error())
		os.Exit(1)
	}
	defer be.Close()

	code := ui.Run(be.DB, be.Thumbs, be.AutoAdvance(), be.Hotkey(), be.Log, be)
	if code != 0 {
		os.Exit(code)
	}
}
