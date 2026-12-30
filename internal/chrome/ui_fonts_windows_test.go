package chrome

import (
	"bytes"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func TestDefaultUIFontUsesStaticFaces(t *testing.T) {
	stack := DefaultUIFont()
	for file, sample := range map[string]string{
		"GoogleSansCode": "0123456789",
		"GoogleSans":     "Type Ag",
		"NotoSansSC":     "排序方式",
	} {
		draw := func(family string, weight int) []byte {
			return ui.Render(func(c *ui.Context) {
				c.Root().Background(ui.RGB(255, 255, 255))
				ui.Text(c, sample).Font(family).FontSize(24).FontWeight(weight).TextColor(ui.RGB(0, 0, 0))
			}, 200, 48, 1).Pix
		}
		var previous []byte
		for i, style := range []string{"Regular", "Medium", "SemiBold"} {
			name := file + "-" + style
			data, err := interfaceFonts.ReadFile("fonts/" + name + ".ttf")
			if err != nil {
				t.Fatal(err)
			}
			// A single face requested at normal weight cannot be emboldened.
			// Compare its actual glyphs with the application's fallback chain.
			alias := "Reference " + name
			if err := ui.RegisterFont(data, alias); err != nil {
				t.Fatal(err)
			}
			want := draw(alias, 400)
			got := draw(stack, 400+i*100)
			if !bytes.Equal(want, got) || bytes.Equal(previous, got) {
				t.Errorf("%s: selected glyphs do not match the distinct static face", name)
			}
			previous = got
		}
	}
}
