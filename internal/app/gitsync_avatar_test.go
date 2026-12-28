package app

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/gitsync"
)

// The real settings page must replace its initial only after an image arrives,
// without sharing the login token or losing the account on a download failure.
func TestGitAccountAvatarLoadsAndCaches(t *testing.T) {
	pic := image.NewRGBA(image.Rect(0, 0, 96, 96))
	ink := color.RGBA{R: 198, G: 35, B: 72, A: 255}
	draw.Draw(pic, pic.Bounds(), image.NewUniform(ink), image.Point{}, draw.Src)
	var data bytes.Buffer
	if err := png.Encode(&data, pic); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("avatar request included credentials")
		}
		if r.URL.Query().Get("s") != "96" {
			t.Error("avatar request did not bound the requested size")
		}
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(data.Bytes())
	}))
	defer server.Close()
	a, _ := newTestApp(t)
	a.gitSync.initGitSync()
	a.gitSync.loaded = true
	a.gitSync.avatars.client = server.Client()
	a.gitSync.accounts = []gitsync.Account{{ID: "42", Login: "octo", AvatarURL: server.URL + "/avatar"}}
	posted := make(chan func(), 2)
	a.search.async = true
	a.runAsync = func(fn func()) { posted <- fn }
	tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.gitSync.settingsGitSync(c) }) }, 1000, 2400)
	tt.Frame()
	if !slices.Contains(tt.Texts(), "O") || !tt.HasText("已连接") {
		t.Fatal("loading avatar lost the initial or account state")
	}
	select {
	case done := <-posted:
		done()
	case <-time.After(5 * time.Second):
		t.Fatal("avatar did not load in the background")
	}
	settle(tt)
	avatar, ok := tt.AccessByRole(ui.RoleImage, "octo")
	if !ok || slices.Contains(tt.Texts(), "O") {
		t.Fatal("loaded avatar did not replace the initial", tt.Texts())
	}
	x, y := int(avatar.Bounds.X+avatar.Bounds.W/2), int(avatar.Bounds.Y+avatar.Bounds.H/2)
	if got := tt.Image().RGBAAt(x, y); got != ink {
		if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
			writePNG(t, filepath.Join(dir, "avatar-render.png"), tt.Image())
		}
		t.Fatalf("avatar pixels = %v, want %v; bounds=%+v, image=%v", got, ink, avatar.Bounds, tt.Image().Bounds())
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		// Render the actual window too, so the settings navigation is visible.
		a.search.async = false
		a.openSettings(tabGit)
		window := ui.NewTester(a.View, 1240, 760)
		settle(window)
		writePNG(t, filepath.Join(dir, "github-avatar-settings.png"), window.Image())
		a.search.async = true
	}
	// A later offline launch can display the cached picture.
	server.Close()
	a.gitSync.avatars = newRemoteImages(a.gitSync.avatars.dir)
	tt.Frame()
	select {
	case done := <-posted:
		done()
	case <-time.After(5 * time.Second):
		t.Fatal("cached avatar did not load")
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, "octo"); !ok {
		t.Fatal("offline launch lost the cached avatar")
	}
	// A failed first download keeps a usable account and its initial.
	a.gitSync.accounts[0].AvatarURL = server.URL + "/missing"
	tt.Frame()
	select {
	case done := <-posted:
		done()
	case <-time.After(5 * time.Second):
		t.Fatal("failed avatar request did not finish")
	}
	tt.Frame()
	if !slices.Contains(tt.Texts(), "O") || !tt.HasText("已连接") || a.gitSync.failed {
		t.Fatal("avatar failure changed the account state")
	}
}

func TestGitAccountAvatarForExistingLogin(t *testing.T) {
	a, _ := newTestApp(t)
	a.gitSync.initGitSync()
	a.gitSync.loaded = true
	a.gitSync.accounts = []gitsync.Account{{ID: "42", Login: "octo"}}
	// Existing profiles only contain the verified numeric GitHub account ID.
	cache := a.gitSync.avatars.cachePath("https://avatars.githubusercontent.com/u/42?s=96&v=4")
	if err := os.MkdirAll(filepath.Dir(cache), 0700); err != nil {
		t.Fatal(err)
	}
	writePNG(t, cache, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.gitSync.settingsGitSync(c) }) }, 1000, 2400)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, "octo"); !ok {
		t.Fatal("existing login requires reconnection to show its avatar")
	}
}
