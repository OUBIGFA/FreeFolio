package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/imagecodec"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/svgasset"
)

const (
	// remoteImageLimit bounds a picture fetched from the web, so a link to
	// something huge cannot fill the memory or the cache.
	remoteImageLimit = 25 << 20
	remoteTimeout    = 30 * time.Second
)

// isRemoteImage reports whether an image's source is a web address.
func isRemoteImage(src string) bool {
	s := strings.ToLower(src)
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// remoteImages shows pictures linked from the web: fetched in the
// background the first time a document shows one, then kept in memory for
// the session and on disk in the cache folder, so later launches show them
// without the network. The Markdown keeps its link. Its map is the main
// thread's; fetches report back through the post they were given.
type remoteImages struct {
	order   []string
	dir     string
	client  *http.Client
	entries map[string]*remoteImage
	// maxAge opts changing account pictures into refresh on later launches.
	// Document images keep the existing persistent-cache behavior when zero.
	maxAge time.Duration
	// tweetEndpoint replaces X's embed service in tests (videoembed.go).
	tweetEndpoint string
}

type remoteImage struct {
	retryAfter     time.Time // A later view can retry a failed request without polling the open note.
	pixelsReleased bool
	resource       editor.ImageResource
	loading        bool
	// waiting are the editors to redraw once the fetch ends.
	waiting map[string]func()
}

func newRemoteImages(dir string) *remoteImages {
	return &remoteImages{dir: dir, client: &http.Client{Timeout: remoteTimeout}, entries: map[string]*remoteImage{}}
}

// cachePath is where the picture at url is kept on disk.
func (r *remoteImages) cachePath(url string) string {
	sum := sha256.Sum256([]byte(url))
	return filepath.Join(r.dir, hex.EncodeToString(sum[:]))
}

// resource is the picture at url as shown now. With post, a picture not
// yet here is fetched on a goroutine and redraw runs once it arrives; it
// shows as loading meanwhile. Without post, as for thumbnails and PDF
// export, only what is already in memory or on disk shows.
func (r *remoteImages) resource(url string, post func(func()), redraw func(), owner ...string) editor.ImageResource {
	key := "default"
	if len(owner) > 0 {
		key = owner[0]
	}
	if e := r.entries[url]; e != nil && post != nil && !e.retryAfter.IsZero() && !time.Now().Before(e.retryAfter) {
		delete(r.entries, url)
		if i := slices.Index(r.order, url); i >= 0 {
			r.order = slices.Delete(r.order, i, i+1)
		}
	}
	if e := r.entries[url]; e != nil {
		if !e.loading {
			r.touch(url)
		}
		if e.loading && redraw != nil {
			if e.waiting == nil {
				e.waiting = map[string]func(){}
			}
			e.waiting[key] = redraw
		}
		return e.resource
	}
	if isVideoFile(url) {
		// A video file plays from its address: nothing to fetch first.
		res := videoFileResource(url)
		r.entries[url] = &remoteImage{resource: res}
		r.touch(url)
		return res
	}
	if post == nil {
		if isVideoEmbed(url) {
			if res, ok := r.cachedEmbed(url); ok {
				if res.Bitmap != nil {
					r.entries[url] = &remoteImage{resource: res}
					r.touch(url)
				}
				return res
			}
			return editor.ImageResource{Problem: editor.ImageEmbed}
		}
		if data, err := os.ReadFile(r.cachePath(url)); err == nil {
			res := decodeImageData(data, false)
			if res.Bitmap != nil {
				r.entries[url] = &remoteImage{resource: res}
				r.touch(url)
				return res
			}
		}
		return editor.ImageResource{Problem: editor.ImageRemote}
	}
	e := &remoteImage{resource: editor.ImageResource{Loading: true}, loading: true}
	if redraw != nil {
		if e.waiting == nil {
			e.waiting = map[string]func(){}
		}
		e.waiting[key] = redraw
	}
	r.entries[url] = e
	go func() {
		res := r.fetch(url)
		imageDecodesDone.Add(1)
		post(func() {
			if res.Bitmap != nil {
				res.LoadedAt = time.Now()
			} else {
				e.retryAfter = time.Now().Add(time.Minute)
			}
			e.resource, e.loading = res, false
			r.touch(url)
			waiting := e.waiting
			e.waiting = nil
			for _, fn := range waiting {
				fn()
			}
		})
	}()
	return e.resource
}

// fetch reads the picture from the disk cache, or else from the web,
// keeping what it fetched. It runs off the main thread.
func (r *remoteImages) fetch(url string) editor.ImageResource {
	if isVideoEmbed(url) {
		return r.fetchEmbed(url)
	}
	path := r.cachePath(url)
	var cached editor.ImageResource
	if data, err := os.ReadFile(path); err == nil {
		cached = decodeRemoteImage(data)
		if cached.Bitmap != nil {
			if r.maxAge <= 0 {
				return cached
			}
			if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) < r.maxAge {
				return cached
			}
		}
	}
	data, err := r.download(url)
	if err != nil {
		if cached.Bitmap != nil {
			return cached // A failed refresh must not hide the last known avatar.
		}
		return editor.ImageResource{Problem: editor.ImageRemote}
	}
	res := decodeRemoteImage(data)
	if res.Bitmap == nil {
		if cached.Bitmap != nil {
			return cached
		}
		return editor.ImageResource{Problem: editor.ImageUnsupported}
	}
	// A cache that cannot be written only costs the next launch a fetch.
	if os.MkdirAll(r.dir, 0o755) == nil {
		_ = fsutil.WriteFileAtomic(path, data, 0o644)
	}
	return res
}

// Slow web requests must not occupy the slots used to decode disk hits.
var remoteRequestSem = make(chan struct{}, 4)

func decodeRemoteImage(data []byte) editor.ImageResource {
	imageDecodeSem <- struct{}{}
	defer func() { <-imageDecodeSem }()
	return decodeImageData(data, false)
}

func (r *remoteImages) download(url string) ([]byte, error) {
	remoteRequestSem <- struct{}{}
	defer func() { <-remoteRequestSem }()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "FreeFolio")
	req.Header.Set("Accept", "image/*")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("remote image: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, remoteImageLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > remoteImageLimit {
		return nil, errors.New("remote image: too large")
	}
	return data, nil
}

// raw is the cached picture at url for drawing into a PDF, or nil.
func (r *remoteImages) raw(url string) image.Image {
	data, err := os.ReadFile(r.cachePath(url))
	if err != nil {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return img
}

// decodeImageData decodes a picture's bytes, with its frames for a GIF;
// local tells whether it is a file the user can reveal.
func decodeImageData(data []byte, local bool) editor.ImageResource {
	if imagecodec.IsAnimatedWebP(data) {
		return webpResource(data, local)
	}
	bmp, err := ui.DecodeBitmap(data)
	if err != nil {
		if isSVGData(data) {
			return decodeSVGData(data, local)
		}
		return editor.ImageResource{Problem: editor.ImageUnsupported, Local: local}
	}
	w, h := bmp.Size()
	res := editor.ImageResource{Bitmap: bmp, Width: w, Height: h, Local: local}
	if frames, delays, ok := gifFrames(data); ok {
		res.Frames, res.Delays = frames, delays
	}
	return res
}

// svgRasterScale draws SVG pictures at twice their size, so badges and
// diagrams stay sharp on high-density displays; svgRasterSide bounds the
// longer side in pixels so a huge declared size cannot exhaust memory.
const (
	svgRasterScale = 2
	svgRasterSide  = 4096
)

// isSVGData reports whether data is an SVG document, which the bitmap
// decoders reject: shields.io badges and many logos come as SVG.
func isSVGData(data []byte) bool {
	return svgasset.IsSVG(data)
}

// decodeSVGData rasterizes an SVG with MyGo's SVG renderer (shapes,
// gradients, clip paths and text; embedded raster images are left out).
// Width and Height keep the SVG's own size, which layout uses, while the
// bitmap holds more pixels for sharpness.
func decodeSVGData(data []byte, local bool) editor.ImageResource {
	s, err := ui.ParseSVG(data)
	if err != nil {
		return editor.ImageResource{Problem: editor.ImageUnsupported, Local: local}
	}
	w, h := s.Size()
	if w <= 0 || h <= 0 {
		return editor.ImageResource{Problem: editor.ImageUnsupported, Local: local}
	}
	scale := min(float32(svgRasterScale), svgRasterSide/max(w, h))
	img := s.Image(max(1, int(w*scale+0.5)), max(1, int(h*scale+0.5)), nil)
	return editor.ImageResource{Bitmap: ui.NewBitmap(img), Width: max(1, int(w+0.5)), Height: max(1, int(h+0.5)), Local: local}
}

// Only settled entries join the LRU. Every in-flight request keeps its redraw
// subscribers until it completes, even when another view requests more images.
func (r *remoteImages) touch(url string) {
	for i, key := range r.order {
		if key == url {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
	r.order = append(r.order, url)
	for len(r.order) > 64 {
		old := r.order[0]
		r.order = r.order[1:]
		delete(r.entries, old)
	}
}

// Decoded network images retain compressed disk/source data for restoration.
func (r *remoteImages) releasePixels(now time.Time) {
	for _, entry := range r.entries {
		res := entry.resource
		if entry.loading || entry.pixelsReleased || res.Bitmap == nil || res.LoadedAt.IsZero() || now.Sub(res.LoadedAt) < 200*time.Millisecond {
			continue
		}
		res.Bitmap.ReleasePixels()
		for _, frame := range res.Frames {
			if frame != nil {
				frame.ReleasePixels()
			}
		}
		entry.pixelsReleased = true
	}
}
