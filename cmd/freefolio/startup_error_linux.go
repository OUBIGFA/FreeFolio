//go:build linux && !android

package main

import (
	"html"
	"os"
	"os/exec"
	"strings"

	"golang.org/x/sys/unix"
)

// A desktop launch has no visible stderr, and the toolkit may itself have
// failed to initialize. Never hold the instance lock waiting for the dialog.
func showStartupError(err error) {
	if _, tty := unix.IoctlGetTermios(int(os.Stderr.Fd()), unix.TCGETS); tty == nil {
		return
	}
	if cmd := linuxStartupDialog(err.Error()); cmd != nil && cmd.Start() == nil {
		_ = cmd.Process.Release()
	}
}

func linuxStartupDialog(message string) *exec.Cmd {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return nil
	}
	if path, err := exec.LookPath("zenity"); err == nil {
		return exec.Command(path, "--error", "--no-markup", "--title=FreeFolio", "--text="+message)
	}
	if path, err := exec.LookPath("kdialog"); err == nil {
		text := strings.ReplaceAll(html.EscapeString(message), "\n", "<br>")
		return exec.Command(path, "--title", "FreeFolio", "--error", "<qt>"+text+"</qt>")
	}
	return nil
}
