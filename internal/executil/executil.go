// Package executil — helpers for child processes on Windows.
package executil

import (
	"os/exec"
	"syscall"
)

// CREATE_NO_WINDOW: do not create a console window for a console child process.
const createNoWindow = 0x08000000

// NoConsole hides the console window of a child process. memer.exe is a GUI
// app, so ffmpeg/ffprobe must not pop up a black window (AGENT.md §5).
func NoConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}
