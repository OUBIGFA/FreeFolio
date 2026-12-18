package imagecodec

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"io"
	"testing"
	"time"
)

func TestWebPFrames(t *testing.T) {
	// webpmux fixture: an offset VP8L still, a blended VP8+ALPH rectangle
	// disposed to transparent, then a smaller opaque VP8L rectangle.
	data, err := base64.StdEncoding.DecodeString("UklGRqgBAABXRUJQVlA4WAoAAAASAAAAqwAAXwAAQU5JTQYAAAAAAAAAAABBTk1GyAAAAAQAAAIAAJ8AAFkAAHgAAAJWUDhMrwAAAC+fQBYAN6AkAALk/0poREtMUdi2kbL/rsf4/EoCIED+72ERjWiJNv+Bj1L5uY0h0Ma4DG5j21aqg+VaCBGFaOz0X4Wde9AvE9F/RW7bNuqeNzt5w/wpLinMSzguk0OgZMv4CmB5cCToFoEE7fWid0XvIzkdCer8o1waF5xS8AjAKhMNl0ZPgxibrhe9K3ofyenoZfNxUykEMCwTzzdsrcQ2/b9e9K7ofaSnoz8fZQYAQU5NRnoAAAAQAAAKAABfAAAzAADwAAABQUxQSBAAAAABB1DTiAgACeH/fCmi/6kbVlA4IEoAAABQBACdASpgADQAPjEYi0QiIaEQtAAgAwS0gDsAfgAACzIkSJEiRIkSJEfQAP7yqX///EhfiQvxIX/iQv//2d36d36d3+NoAAAAAEFOTUYqAAAARgAAJgAAHwAAEwAAUAAAAlZQOEwRAAAALx/ABAAH0LzGVLD/gYjofwAA")
	if err != nil {
		t.Fatal(err)
	}
	d, count, err := OpenWebPAnimation(data)
	if err != nil || count != 3 {
		t.Fatalf("open: %d frames, %v", count, err)
	}
	poster, format, err := Decode(bytes.NewReader(data))
	if err != nil || format != "webp" || poster.Bounds() != image.Rect(0, 0, 172, 96) {
		t.Fatalf("poster: %v, %v", format, err)
	}
	base := color.RGBA{190, 113, 75, 255}
	for i, wantDelay := range []time.Duration{120, 240, 80} {
		frame, delay, err := d.NextFrame()
		if err != nil || delay != wantDelay*time.Millisecond {
			t.Fatalf("frame %d: delay %v, err %v", i, delay, err)
		}
		if frame.RGBAAt(0, 0).A != 0 || frame.RGBAAt(9, 5) != base {
			t.Fatalf("frame %d lost its offset or preceding pixels", i)
		}
		px := frame.RGBAAt(34, 31)
		switch i {
		case 0:
			if px != base || poster.At(34, 31) != base {
				t.Fatalf("first frame = %v, poster = %v", px, poster.At(34, 31))
			}
		case 1:
			if px.A != 255 || px.R >= base.R || px.R <= 25 || px.B <= base.B || px.B >= 211 {
				t.Fatalf("lossy overlay did not blend over the first frame: %v", px)
			}
		case 2:
			if px.A != 0 || frame.RGBAAt(171, 95) != (color.RGBA{49, 121, 130, 255}) {
				t.Fatalf("frame disposal or final rectangle is incorrect: %v, %v", px, frame.RGBAAt(171, 95))
			}
		}
	}
	if _, _, err := d.NextFrame(); err != io.EOF {
		t.Fatalf("after final frame: %v", err)
	}
}

func TestWebPPosterAndInvalidData(t *testing.T) {
	still, err := base64.StdEncoding.DecodeString("UklGRrwAAABXRUJQVlA4TK8AAAAvn0AWADegJAAC5P9KaERLTFHYtpGy/67H+PxKAiBA/u9hEY1oiTb/gY9S+bmNIdDGuAxuY9tWqoPlWggRhWjs9F+FnXvQLxPRf0Vu2zbqnjc7ecP8KS4pzEs4LpNDoGTL+ApgeXAk6BaBBO31ondF7yM5HQnq/KNcGhecUvAIwCoTDZdGT4MYm64XvSt6H8np6GXzcVMpBDAsE883bK3ENv2/XvSu6H2kp6M/H2UGAA==")
	if err != nil {
		t.Fatal(err)
	}
	img, format, err := Decode(bytes.NewReader(still))
	if err != nil || IsAnimatedWebP(still) || format != "webp" || img.Bounds() != image.Rect(0, 0, 160, 90) {
		t.Fatalf("still WebP: format %q, err %v", format, err)
	}
	data, err := base64.StdEncoding.DecodeString("UklGRqgBAABXRUJQVlA4WAoAAAASAAAAqwAAXwAAQU5JTQYAAAAAAAAAAABBTk1GyAAAAAQAAAIAAJ8AAFkAAHgAAAJWUDhMrwAAAC+fQBYAN6AkAALk/0poREtMUdi2kbL/rsf4/EoCIED+72ERjWiJNv+Bj1L5uY0h0Ma4DG5j21aqg+VaCBGFaOz0X4Wde9AvE9F/RW7bNuqeNzt5w/wpLinMSzguk0OgZMv4CmB5cCToFoEE7fWid0XvIzkdCer8o1waF5xS8AjAKhMNl0ZPgxibrhe9K3ofyenoZfNxUykEMCwTzzdsrcQ2/b9e9K7ofaSnoz8fZQYAQU5NRnoAAAAQAAAKAABfAAAzAADwAAABQUxQSBAAAAABB1DTiAgACeH/fCmi/6kbVlA4IEoAAABQBACdASpgADQAPjEYi0QiIaEQtAAgAwS0gDsAfgAACzIkSJEiRIkSJEfQAP7yqX///EhfiQvxIX/iQv//2d36d36d3+NoAAAAAEFOTUYqAAAARgAAJgAAHwAAEwAAUAAAAlZQOEwRAAAALx/ABAAH0LzGVLD/gYjofwAA")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := OpenWebPAnimation(data[:len(data)-1]); err == nil {
		t.Fatal("truncated WebP passed the frame scan")
	}
	if _, _, err := Decode(bytes.NewReader(data[:30])); err == nil {
		t.Fatal("WebP without a first frame produced a poster")
	}
}
