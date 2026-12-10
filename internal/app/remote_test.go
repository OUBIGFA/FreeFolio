package app

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/editor"
)

func TestRemoteBurstKeepsSubscribersAndCachedImagesBypassSlowDownloads(t *testing.T) {
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}, 90), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-release
		_, _ = w.Write(pic.Bytes())
	}))
	defer srv.Close()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	r := newRemoteImages(t.TempDir())
	posted := make(chan func(), 96)
	post := func(f func()) { posted <- f }
	completed := 0
	for i := range 80 {
		r.resource(fmt.Sprintf("%s/%d", srv.URL, i), post, func() { completed++ })
	}
	for range 4 {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("downloads did not start")
		}
	}
	url := srv.URL + "/on-disk"
	if err := os.WriteFile(r.cachePath(url), pic.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	r.resource(url, post, nil)
	select {
	case apply := <-posted:
		apply()
	case <-time.After(2 * time.Second):
		t.Fatal("disk hit waited for unrelated network downloads")
	}
	if res := r.resource(url, post, nil); res.Bitmap == nil {
		t.Fatal("disk hit did not display")
	}
	close(release)
	deadline := time.After(5 * time.Second)
	for completed < 80 {
		select {
		case apply := <-posted:
			apply()
		case <-deadline:
			t.Fatalf("only %d of 80 completion notifications delivered", completed)
		}
	}
	if len(r.entries) > 64 {
		t.Fatal("completed image cache exceeded its bound")
	}
}

func TestRemoteAvatarCacheRefreshAndOfflineFallback(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	hits := 0
	available := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if !available {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(picture.Bytes())
	}))
	defer server.Close()
	r := newRemoteImages(t.TempDir())
	r.maxAge = 24 * time.Hour
	address := server.URL + "/avatar.png"
	if res := r.fetch(address); res.Bitmap == nil || hits != 1 {
		t.Fatal("first download failed", res, hits)
	}
	if res := r.fetch(address); res.Bitmap == nil || hits != 1 {
		t.Fatal("fresh cache should not download again", res, hits)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(r.cachePath(address), old, old); err != nil {
		t.Fatal(err)
	}
	picture.Reset()
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 5, 4))); err != nil {
		t.Fatal(err)
	}
	if res := r.fetch(address); res.Bitmap == nil || res.Width != 5 || res.Height != 4 || hits != 2 {
		t.Fatal("expired avatar was not refreshed", res, hits)
	}
	if err := os.Chtimes(r.cachePath(address), old, old); err != nil {
		t.Fatal(err)
	}
	available = false
	if res := r.fetch(address); res.Bitmap == nil || res.Width != 5 || hits != 3 {
		t.Fatal("offline refresh discarded the last avatar", res, hits)
	}
	// A zero maxAge preserves the document cache contract, even for old files.
	r.maxAge = 0
	if res := r.fetch(address); res.Bitmap == nil || hits != 3 {
		t.Fatal("document image unexpectedly refreshed", res, hits)
	}
}

func TestRemoteImagesFetchCacheAndFail(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var pic bytes.Buffer
	png.Encode(&pic, img)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a.png":
			hits++
			w.Write(pic.Bytes())
		case "/huge.png":
			w.Write(make([]byte, remoteImageLimit+1))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "images")
	posted := make(chan func(), 4)
	post := func(fn func()) { posted <- fn }
	r := newRemoteImages(dir)
	if !isRemoteImage(srv.URL+"/a.png") || isRemoteImage("assets/a.png") {
		t.Fatal("remote addresses")
	}
	redrawn := 0
	if res := r.resource(srv.URL+"/a.png", post, func() { redrawn++ }); !res.Loading {
		t.Fatal("a picture being fetched shows as loading", res)
	}
	(<-posted)()
	res := r.resource(srv.URL+"/a.png", post, nil)
	if res.Bitmap == nil || res.Width != 3 || res.Height != 2 || res.Local || redrawn != 1 {
		t.Fatalf("fetched: %#v, redrawn %d", res, redrawn)
	}
	if _, err := os.Stat(r.cachePath(srv.URL + "/a.png")); err != nil {
		t.Fatal("kept on disk", err)
	}
	// A later launch shows it from the disk, without the network, even
	// where only what is cached shows.
	later := newRemoteImages(dir)
	if res := later.resource(srv.URL+"/a.png", nil, nil); res.Bitmap == nil || hits != 1 {
		t.Fatal("from the cache", res, hits)
	}
	if res := later.resource(srv.URL+"/new.png", nil, nil); res.Problem != editor.ImageRemote || res.Loading {
		t.Fatal("not fetched without post", res)
	}
	for _, name := range []string{"/missing.png", "/huge.png"} {
		r.resource(srv.URL+name, post, nil)
		(<-posted)()
		if res := r.resource(srv.URL+name, post, nil); res.Bitmap != nil || res.Problem != editor.ImageRemote {
			t.Fatal(name, res)
		}
	}
}

// An SVG picture, as a shields.io badge, which the bitmap decoders reject,
// shows rasterized at twice its size and lays out at its own size; bytes
// that are neither stay unsupported.
func TestDecodeImageDataRasterizesSVG(t *testing.T) {
	const badge = `<svg xmlns="http://www.w3.org/2000/svg" width="60" height="20"><rect width="30" height="20" fill="#555"/><rect x="30" width="30" height="20" fill="#f21158"/><text x="15" y="14" fill="#fff" font-size="11" text-anchor="middle">MIT</text></svg>`
	res := decodeImageData([]byte(badge), false)
	if res.Bitmap == nil || res.Width != 60 || res.Height != 20 || res.Problem != 0 {
		t.Fatalf("svg: %+v", res)
	}
	if w, h := res.Bitmap.Size(); w != 120 || h != 40 {
		t.Fatalf("raster %dx%d", w, h)
	}
	if res := decodeImageData([]byte("not a picture"), true); res.Bitmap != nil || res.Problem != editor.ImageUnsupported || !res.Local {
		t.Fatalf("junk: %+v", res)
	}

	var base bytes.Buffer
	if err := png.Encode(&base, image.NewRGBA(image.Rect(0, 0, 12, 8))); err != nil {
		t.Fatal(err)
	}
	payload := []byte("c2pa.icon\x00<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>")
	var chunk bytes.Buffer
	_ = binary.Write(&chunk, binary.BigEndian, uint32(len(payload)))
	chunk.WriteString("tEXt")
	chunk.Write(payload)
	_ = binary.Write(&chunk, binary.BigEndian, crc32.ChecksumIEEE(append([]byte("tEXt"), payload...)))
	raw := base.Bytes()
	c2pa := append(append(append([]byte{}, raw[:33]...), chunk.Bytes()...), raw[33:]...)
	res = decodeImageData(c2pa, true)
	if res.Bitmap == nil || res.Width != 12 || res.Height != 8 || res.Problem != 0 {
		t.Fatalf("C2PA PNG misdecoded: %+v", res)
	}
}
