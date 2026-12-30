//go:build linux && !android

package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLinuxDesktopStartupDialog(t *testing.T) {
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	add := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	const msg = "a & <b>\nGTK"
	add("kdialog")
	if linuxStartupDialog(msg) != nil {
		t.Fatal("unexpected dialog without a display")
	}
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if cmd := linuxStartupDialog(msg); cmd == nil || !slices.Contains(cmd.Args, "<qt>a &amp; &lt;b&gt;<br>GTK</qt>") {
		t.Fatalf("unsafe markup in desktop error: %v", cmd)
	}
	add("zenity")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", ":1")
	if cmd := linuxStartupDialog(msg); cmd == nil || !slices.Contains(cmd.Args, "--no-markup") || !slices.Contains(cmd.Args, "--text="+msg) {
		t.Fatalf("missing plain text error: %v", cmd)
	}
}
