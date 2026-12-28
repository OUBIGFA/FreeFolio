package app

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/watermark"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func smallPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// With a watermark set, "图片另存为" suggests the extension the marked file
// will have and writes the marked picture.
func TestSaveBoardImageCopyWatermarks(t *testing.T) {
	data := smallPNG(t, 400, 200)
	dest := filepath.Join(t.TempDir(), "out.png")
	mark := watermark.Settings{Enabled: true, Text: "mark", Opacity: 1}
	var suggested string
	err := saveBoardImageCopy("assets/pic.webp", func(string) ([]byte, error) { return data, nil }, func(name string) (string, error) {
		suggested = name
		return dest, nil
	}, mark)
	if err != nil {
		t.Fatal(err)
	}
	if suggested != "pic.png" {
		t.Fatalf("suggested %q", suggested)
	}
	got, _ := os.ReadFile(dest)
	if bytes.Equal(got, data) {
		t.Fatal("saved the picture without its mark")
	}
}

// "导出所选图片" writes each picture, marked, without replacing files.
func TestWriteExportImages(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "image-01.png"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	images := []editor.BoardExportImage{{Name: "image-01.png", Data: smallPNG(t, 60, 30)}, {Name: "a/b:c.png", Data: smallPNG(t, 60, 30)}}
	n, err := writeExportImages(dir, images, watermark.Settings{})
	if err != nil || n != 2 {
		t.Fatalf("wrote %d: %v", n, err)
	}
	if kept, _ := os.ReadFile(filepath.Join(dir, "image-01.png")); string(kept) != "keep" {
		t.Fatal("an existing file was replaced")
	}
	if _, err := os.Stat(filepath.Join(dir, "image-01 (2).png")); err != nil {
		t.Fatal("taken name not numbered")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 3 {
		t.Fatalf("files %v", entries)
	}
	if _, err := writeExportImages(filepath.Join(dir, "missing"), images, watermark.Settings{}); err == nil {
		t.Fatal("wrote into a folder that does not exist")
	}
}

// The board hands the selected pictures to the export, cropped as shown.
func TestBoardExportSelectedImages(t *testing.T) {
	a, tt := newTestApp(t)
	a.newWhiteboard("")
	tt.Frame()
	b := a.doc.board
	if err := b.InsertImage(smallPNG(t, 300, 200), whiteboard.Point{200, 200}); err != nil {
		t.Fatal(err)
	}
	id := b.SelectedIDs()[0]
	if err := b.SetImageCrop(id, whiteboard.ImageCrop{X: 0, Y: 0, Width: 100, Height: 50, NaturalWidth: 300, NaturalHeight: 200}); err != nil {
		t.Fatal(err)
	}
	var got []editor.BoardExportImage
	o := a.boardOptionsWith(nil, a.doc)
	o.Dispatch = nil
	o.ExportImages = func(images []editor.BoardExportImage) { got = images }
	b.RunAction("select-all", o)
	b.ExportSelectedImages(o)
	if len(got) != 1 {
		t.Fatalf("exported %d", len(got))
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(got[0].Data))
	if err != nil || cfg.Width != 100 || cfg.Height != 50 {
		t.Fatalf("exported %dx%d (%v), want the 100x50 crop", cfg.Width, cfg.Height, err)
	}
}

// The settings page turns the mark on and shows a preview of it.
func TestWatermarkSettings(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1240, 1400)
	a.openSettings(tabGeneral)
	settle(tt)
	scrollIntoView(tt, "为导出的图片添加水印", 1240, 1400)
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "为导出的图片添加水印")
	if !ok || sw.Checked {
		t.Fatalf("watermark switch: ok=%v checked=%v", ok, sw.Checked)
	}
	tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
	settle(tt)
	if !a.prefs.Watermark.Enabled || !tt.HasText("水印文字") {
		t.Fatalf("watermark settings did not open: %+v", a.prefs.Watermark)
	}
	a.prefs.Watermark.Text = "FreeFolio"
	settle(tt)
	if a.watermarkPreview.bitmap == nil {
		t.Fatalf("no preview: %q", a.watermarkPreview.err)
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		scrollIntoView(tt, "水印预览", 1240, 1400)
		settle(tt)
		savePNG(t, filepath.Join(dir, "settings-watermark.png"), tt)
	}
}
