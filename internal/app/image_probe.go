package app

import (
	"image"
	"maps"
	"os"

	"github.com/OUBIGFA/FreeFolio/internal/editor"
)

// probeImage reads local image headers away from the frame thread. A separate
// cache avoids mistaking known dimensions for a completed pixel decode.
func (d *document) probeImage(url string, post func(func())) editor.ImageResource {
	if d == nil || d.closed.Load() {
		return editor.ImageResource{}
	}
	if cached, ok := d.imgCache[url]; ok {
		return cached.resource
	}
	if cached, ok := d.imgProbes[url]; ok {
		return cached
	}
	placeholder := editor.ImageResource{Loading: true, Deferred: true, Local: !isRemoteImage(url)}
	if isRemoteImage(url) || post == nil {
		return placeholder
	}
	if d.imgProbes == nil {
		d.imgProbes = map[string]editor.ImageResource{}
	}
	d.imgProbes[url] = placeholder
	sp := *d.space
	sp.ExternalFiles = maps.Clone(sp.ExternalFiles)
	source := &document{space: &sp, rel: d.rel}
	go func() {
		full, err := source.localImage(url)
		if err == nil {
			if f, e := os.Open(full); e == nil {
				if cfg, _, e := image.DecodeConfig(f); e == nil {
					placeholder.Width, placeholder.Height = cfg.Width, cfg.Height
				}
				_ = f.Close()
			}
		}
		post(func() {
			if d.closed.Load() || d.imgProbes == nil {
				return
			}
			d.imgProbes[url] = placeholder
			if d.ed != nil {
				d.ed.InvalidateImage(url)
			}
		})
	}()
	return placeholder
}
