package watermark

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

func TestNormalizedAndActive(t *testing.T) {
	n := Settings{Size: 500, Opacity: 0.01, Position: "nowhere", Text: "  me  "}.Normalized()
	if n.Kind != KindText || n.Size != MaxSize || n.Opacity != MinOpacity || n.Position != DefaultPosition || n.Text != "me" {
		t.Fatalf("normalized %+v", n)
	}
	for _, c := range []struct {
		s    Settings
		want bool
	}{
		{Settings{Text: "me"}, false},
		{Settings{Enabled: true, Text: "   "}, false},
		{Settings{Enabled: true, Text: "me"}, true},
		{Settings{Enabled: true, Kind: KindImage}, false},
		{Settings{Enabled: true, Kind: KindImage, Image: "/logo.png"}, true},
	} {
		if got := c.s.Active(); got != c.want {
			t.Errorf("%+v active %v", c.s, got)
		}
	}
}

func TestPlaceKeepsMargin(t *testing.T) {
	// 3% of the shorter side, 1000×500 → 15.
	if p := Place(1000, 500, 100, 40, "bottom-right"); p != image.Pt(885, 445) {
		t.Fatalf("bottom-right %v", p)
	}
	if p := Place(1000, 500, 100, 40, "top-left"); p != image.Pt(15, 15) {
		t.Fatalf("top-left %v", p)
	}
	if p := Place(1000, 500, 100, 40, "center"); p != image.Pt(450, 230) {
		t.Fatalf("center %v", p)
	}
}

// Blend lays the mark at its place with the set opacity and leaves the
// rest of the picture as it was.
func TestBlend(t *testing.T) {
	dst := image.NewRGBA(image.Rect(0, 0, 200, 100))
	mark := image.NewNRGBA(image.Rect(0, 0, 20, 10))
	for i := range mark.Pix {
		mark.Pix[i] = 255
	}
	Blend(dst, mark, Settings{Enabled: true, Text: "x", Opacity: 0.5})
	at := Place(200, 100, 20, 10, DefaultPosition)
	if got := dst.RGBAAt(at.X+5, at.Y+5); got.R < 120 || got.R > 135 {
		t.Fatalf("half-opaque white over black: %v", got)
	}
	if got := dst.RGBAAt(5, 5); got != (color.RGBA{}) {
		t.Fatalf("outside the mark changed: %v", got)
	}
}

func TestTextMark(t *testing.T) {
	cov := image.NewGray(image.Rect(0, 0, 2, 1))
	cov.SetGray(1, 0, color.Gray{Y: 200})
	m := TextMark(cov, true)
	if m.NRGBAAt(0, 0).A != 0 || m.NRGBAAt(1, 0) != (color.NRGBA{0, 0, 0, 200}) {
		t.Fatalf("mark %v %v", m.NRGBAAt(0, 0), m.NRGBAAt(1, 0))
	}
}

func TestSVG(t *testing.T) {
	if SVG(Settings{Text: "off"}, 0, 0, 100, 100, nil, "", 0, 0) != "" {
		t.Fatal("an inactive mark wrote SVG")
	}
	text := SVG(Settings{Enabled: true, Text: "A<B>&C"}, -20, -20, 400, 200, nil, "", 0, 0)
	if !strings.Contains(text, "A&lt;B&gt;&amp;C") || !strings.Contains(text, `textLength="80.00"`) || !strings.Contains(text, `opacity="0.50"`) {
		t.Fatalf("text mark %s", text)
	}
	pic := SVG(Settings{Enabled: true, Kind: KindImage, Image: "/l.png", Size: 10}, 0, 0, 400, 200, []byte{1, 2}, "image/png", 100, 50)
	if !strings.Contains(pic, `width="40.00" height="20.00"`) || !strings.Contains(pic, "data:image/png;base64,AQI=") {
		t.Fatalf("picture mark %s", pic)
	}
}
