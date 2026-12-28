//go:build !linux

package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/egoist/mygo"
)

func newAppWindow(opts mygo.WindowOptions, view func(*ui.Context)) *mygo.Window {
	opts.Content = ui.View(view)
	return mygo.NewWindow(opts)
}

func hasAppWindowControls() bool { return false }
