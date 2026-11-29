package app

import (
	"image/color"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// Turning the system appearance dark takes callouts to the dark paper's
// fills at once, without frames to ease them: light fills under the dark
// paper's light text could not be read.
func TestCalloutsTakeDarkPaperAtOnce(t *testing.T) {
	a, tt := newTestApp(t)
	doc := editor.ImportMarkdown("# 高亮块\n\n> [!NOTE]\n> 说明：文档会自动保存。")
	encoded, err := doc.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(root(a), "Writing.arcmd", encoded); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Writing.arcmd")
	tt.SetSize(1240, 940)
	for range 3 {
		tt.Frame()
	}
	tt.SetDark(true)
	for range 3 {
		tt.Frame()
	}
	r, ok := tt.Find("文档")
	if !ok {
		t.Fatal("writing surface missing")
	}
	// The callout runs under the title, across the column; its fill shows
	// at the column's right end, past the short line of text.
	got := color.NRGBAModel.Convert(tt.Image().At(int(r.X+r.W-120), int(r.Y+130))).(color.NRGBA)
	want := pageStyle(true).Callouts[""].Fill
	if got.R != want.R || got.G != want.G || got.B != want.B {
		t.Fatalf("callout fill on dark paper = %v, want %v", got, want)
	}
}
