// Package imagecodec extends Go's registered still-image decoders with animated WebP.
package imagecodec

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"io"
	"time"

	"golang.org/x/image/riff"
	"golang.org/x/image/webp"
)

// MaxAnimationCanvasPixels bounds the full-resolution compositing canvas.
const MaxAnimationCanvasPixels = 64 << 20

var errWebP = errors.New("invalid WebP animation")

// IsAnimatedWebP checks the animation flag in the extended WebP header.
func IsAnimatedWebP(data []byte) bool {
	return len(data) >= 21 && string(data[:4]) == "RIFF" && string(data[8:16]) == "WEBPVP8X" && data[20]&2 != 0
}

// Decode returns the first displayed frame for callers that need a still image.
func Decode(r io.Reader) (image.Image, string, error) {
	buf := bufio.NewReader(r)
	head, _ := buf.Peek(21)
	if !IsAnimatedWebP(head) {
		return image.Decode(buf)
	}
	frame, err := FirstWebPFrame(buf)
	if err != nil {
		return nil, "webp", err
	}
	return frame, "webp", nil
}

// WebPDecoder composites ANMF fragments on a single reusable canvas (RFC 9649 §2.7).
type WebPDecoder struct {
	Bounds    image.Rectangle
	LoopCount uint16

	chunks     *riff.Reader
	background *image.Uniform
	canvas     *image.RGBA
	dispose    image.Rectangle
}

func uint24(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }

func newWebPDecoder(r io.Reader) (*WebPDecoder, error) {
	form, chunks, err := riff.NewReader(r)
	if err != nil || string(form[:]) != "WEBP" {
		return nil, errWebP
	}
	id, size, payload, err := chunks.Next()
	var header [10]byte
	if err != nil || string(id[:]) != "VP8X" || size != 10 {
		return nil, errWebP
	}
	if _, err = io.ReadFull(payload, header[:]); err != nil || header[0]&2 == 0 {
		return nil, errWebP
	}
	w, h := uint24(header[4:])+1, uint24(header[7:])+1
	if int64(w)*int64(h) > MaxAnimationCanvasPixels {
		return nil, errors.New("WebP animation canvas exceeds pixel limit")
	}
	for {
		id, size, payload, err = chunks.Next()
		if err != nil || string(id[:]) == "ANMF" {
			return nil, errWebP
		}
		if string(id[:]) == "ANIM" {
			var anim [6]byte
			if size != 6 {
				return nil, errWebP
			}
			if _, err = io.ReadFull(payload, anim[:]); err != nil {
				return nil, err
			}
			bg := color.NRGBA{R: anim[2], G: anim[1], B: anim[0], A: anim[3]}
			return &WebPDecoder{
				Bounds: image.Rect(0, 0, w, h), LoopCount: binary.LittleEndian.Uint16(anim[4:]),
				chunks: chunks, background: image.NewUniform(bg),
			}, nil
		}
	}
}

// FirstWebPFrame decodes only the first frame at its position on the full canvas.
func FirstWebPFrame(r io.Reader) (*image.RGBA, error) {
	d, err := newWebPDecoder(r)
	if err != nil {
		return nil, err
	}
	frame, _, err := d.NextFrame()
	return frame, err
}

// OpenWebPAnimation counts the frames before pixel decoding so playback can
// choose a thumbnail size and sampling rate within its memory budget.
func OpenWebPAnimation(data []byte) (*WebPDecoder, int, error) {
	d, err := newWebPDecoder(bytes.NewReader(data))
	if err != nil {
		return nil, 0, err
	}
	_, chunks, err := riff.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, 0, err
	}
	count := 0
	for {
		id, _, _, err := chunks.Next()
		if err == io.EOF && count > 0 {
			return d, count, nil
		}
		if err != nil {
			return nil, 0, err
		}
		if string(id[:]) == "ANMF" {
			count++
		}
	}
}

// NextFrame returns the composited canvas, valid until the next call.
func (d *WebPDecoder) NextFrame() (*image.RGBA, time.Duration, error) {
	for {
		id, size, payload, err := d.chunks.Next()
		if err != nil {
			return nil, 0, err
		}
		if string(id[:]) == "ANMF" {
			return d.drawFrame(size, payload)
		}
	}
}

func (d *WebPDecoder) drawFrame(size uint32, payload io.Reader) (*image.RGBA, time.Duration, error) {
	// Read the 16-byte frame header and the FourCC of its first subchunk.
	var f [20]byte
	if size < 24 || size > ^uint32(0)-6 {
		return nil, 0, errWebP
	}
	if _, err := io.ReadFull(payload, f[:]); err != nil {
		return nil, 0, err
	}
	x, y := 2*uint24(f[:]), 2*uint24(f[3:])
	w, h := uint24(f[6:])+1, uint24(f[9:])+1
	rect := image.Rect(x, y, x+w, y+h)
	if !rect.In(d.Bounds) {
		return nil, 0, errWebP
	}

	// Feed the frame's original VP8/VP8L and optional ALPH chunks to x/image
	// as a still WebP. VP8X supplies the dimensions for separate alpha planes
	// and lets the decoder check the bitstream size against the frame bounds.
	var header [30]byte
	copy(header[:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:], size-16+22)
	copy(header[8:], "WEBPVP8X")
	header[16] = 10
	if string(f[16:]) == "ALPH" {
		header[20] = 0x10
	}
	copy(header[24:30], f[6:12])
	img, err := webp.Decode(io.MultiReader(bytes.NewReader(header[:]), bytes.NewReader(f[16:]), payload))
	if err != nil {
		return nil, 0, err
	}
	if d.canvas == nil {
		d.canvas = image.NewRGBA(d.Bounds)
		d.dispose = d.Bounds
	}
	if !d.dispose.Empty() {
		draw.Draw(d.canvas, d.dispose, d.background, image.Point{}, draw.Src)
	}
	op := draw.Over
	if f[15]&2 != 0 {
		op = draw.Src
	}
	draw.Draw(d.canvas, rect, img, img.Bounds().Min, op)
	d.dispose = image.Rectangle{}
	if f[15]&1 != 0 {
		d.dispose = rect
	}
	return d.canvas, time.Duration(uint24(f[12:])) * time.Millisecond, nil
}
