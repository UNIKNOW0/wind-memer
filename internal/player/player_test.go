package player

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	gio "github.com/diamondburned/gotk4/pkg/gio/v2"
	glib "github.com/diamondburned/gotk4/pkg/glib/v2"
	gtk "github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// New must create playbin + gtk4paintablesink on Windows (GStreamer from MSYS2).
func TestNew(t *testing.T) {
	p, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer p.Close()
	p.Mute()
	p.Stop()
}

// A real short video must play to the end (EOS on the bus) while the paintable
// sink is attached to a real GTK picture in a shown window. Needs a desktop
// session; skipped when ffmpeg is not in PATH.
func TestPlayToEndWithWindow(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not found in PATH; skip playback test")
	}
	mp4 := filepath.Join(t.TempDir(), "clip.mp4")
	cmd := exec.Command(ff, "-y", "-v", "error",
		"-f", "lavfi", "-i", "testsrc=size=160x120:rate=24",
		"-t", "0.6", "-pix_fmt", "yuv420p", mp4)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg could not make a test video: %v %s", err, out)
	}

	app := gtk.NewApplication("org.fosio.memer.playertest", gio.ApplicationFlags(0))
	eos := make(chan bool, 1)
	failed := make(chan error, 1)

	app.ConnectActivate(func() {
		win := gtk.NewApplicationWindow(app)
		pic := gtk.NewPicture()
		pic.SetHExpand(true)
		pic.SetVExpand(true)
		win.SetChild(pic)
		win.SetDefaultSize(320, 240)
		win.Present()

		pl, err := New()
		if err != nil {
			failed <- err
			app.Quit()
			return
		}
		pl.Mute()
		pl.AttachToPicture(pic)
		pl.Play(mp4)

		deadline := time.Now().Add(10 * time.Second)
		glib.TimeoutAdd(50, func() bool {
			if pl.PollEOS() {
				pl.Close()
				eos <- true
				app.Quit()
				return false
			}
			if time.Now().After(deadline) {
				pl.Close()
				eos <- false
				app.Quit()
				return false
			}
			return true
		})
	})

	code := app.Run(os.Args[:1])
	select {
	case err := <-failed:
		t.Fatalf("New: %v", err)
	default:
	}
	if code != 0 {
		t.Fatalf("application run code = %d", code)
	}
	if !<-eos {
		t.Fatal("pipeline did not reach EOS within 10s")
	}
}
