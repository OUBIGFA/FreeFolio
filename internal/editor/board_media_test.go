package editor

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func boardMediaPNG(t *testing.T) []byte {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 16, 8))); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestBoardImagesFollowViewportAndKeepExportComplete(t *testing.T) {
	b := NewBoard(nil)
	t.Cleanup(b.Close)
	for i := range 3 {
		id := fmt.Sprint(i)
		e := whiteboard.NewElement(whiteboard.KindImage, float64(i*3000), 0, 100, 80)
		e.FileID = id
		b.Scene.Elements = append(b.Scene.Elements, e)
		b.Scene.Files[id] = &whiteboard.FileData{ID: id}
	}
	// Orphan resources are retained in files for compatibility, not decoded.
	b.Scene.Files["unused"] = &whiteboard.FileData{ID: "unused"}
	data := boardMediaPNG(t)
	reads := map[string]int{}
	o := BoardOptions{ResolveFile: func(f *whiteboard.FileData) ([]byte, error) {
		reads[f.ID]++
		return data, nil
	}}
	b.lastRect = ui.Rect{W: 800, H: 600}
	b.prepareImages(o)
	if len(b.images) != 1 || b.images["0"] == nil || reads["unused"] != 0 {
		t.Fatalf("decoded images outside the viewport: reads=%v, retained=%d", reads, len(b.images))
	}
	b.PanX = -3000
	b.prepareImages(o)
	if len(b.images) != 1 || b.images["1"] == nil {
		t.Fatalf("pan did not replace distant images: retained=%d", len(b.images))
	}
	b.Scene.Delete([]string{b.Scene.Elements[1].ID})
	b.prepareImages(o)
	if len(b.images) != 0 {
		t.Fatal("deleted image remains decoded")
	}
	// Export has no interactive viewport and must load every live image.
	export := NewBoard(b.Scene.Clone())
	defer export.Close()
	export.prepareImages(o)
	if len(export.images) != 2 || export.images["0"] == nil || export.images["2"] == nil {
		t.Fatal("export did not load every live image")
	}
	if len(b.Scene.Files) != 4 {
		t.Fatal("viewport loading changed persisted resources")
	}
}

func TestBoardMediaLoadsAreBoundedAndDiscardClosedResults(t *testing.T) {
	b := NewBoard(nil)
	data := boardMediaPNG(t)
	done := make(chan func(), 20)
	o := BoardOptions{Dispatch: func(fn func()) { done <- fn }, ResolveFile: func(*whiteboard.FileData) ([]byte, error) { return data, nil }}
	for i := range 8 {
		id := fmt.Sprint(i)
		e := whiteboard.NewElement(whiteboard.KindImage, 0, 0, 100, 80)
		e.FileID = id
		b.Scene.Elements = append(b.Scene.Elements, e)
		b.Scene.Files[id] = &whiteboard.FileData{ID: id}
	}
	b.prepareImages(o)
	if len(b.imagePending) > 2 {
		t.Errorf("scheduled %d decodes at once", len(b.imagePending))
	}
	count := len(b.imagePending)
	b.Close()
	for range count {
		select {
		case apply := <-done:
			apply()
		case <-time.After(5 * time.Second):
			t.Fatal("image decode did not finish")
		}
	}
	if len(b.images) != 0 {
		t.Fatal("closed board retained decoded images")
	}
}

func TestBoardAIMediaFollowsViewport(t *testing.T) {
	b := NewBoard(nil)
	defer b.Close()
	for i := range 2 {
		e := whiteboard.NewAINode(whiteboard.AIImage, float64(i*3000), 0)
		n := whiteboard.AINodeOf(e)
		n.AddOutputs([]whiteboard.AIOutput{{Kind: "image", Path: fmt.Sprintf("%d.png", i)}})
		if err := whiteboard.SetAINode(e, n); err != nil {
			t.Fatal(err)
		}
		b.Scene.Elements = append(b.Scene.Elements, e)
	}
	data := boardMediaPNG(t)
	o := BoardOptions{AI: &BoardAI{ReadFile: func(string) ([]byte, error) { return data, nil }}}
	b.lastRect = ui.Rect{W: 800, H: 600}
	b.aiPrepareMedia(o)
	if len(b.ai.media) != 1 || b.ai.media["0.png"] == nil {
		t.Fatal("offscreen AI result was decoded")
	}
	b.PanX = -3000
	b.aiPrepareMedia(o)
	if len(b.ai.media) != 1 || b.ai.media["1.png"] == nil {
		t.Fatal("AI result cache did not follow the viewport")
	}
}

func TestBoardMediaQueueProgressesAcrossPicturesAndAI(t *testing.T) {
	b := NewBoard(nil)
	defer b.Close()
	data := boardMediaPNG(t)
	done := make(chan func(), 8)
	o := BoardOptions{
		Dispatch:    func(fn func()) { done <- fn },
		ResolveFile: func(*whiteboard.FileData) ([]byte, error) { return data, nil },
		AI:          &BoardAI{ReadFile: func(string) ([]byte, error) { return data, nil }},
	}
	for i := range 3 {
		id := fmt.Sprint(i)
		e := whiteboard.NewElement(whiteboard.KindImage, 0, 0, 100, 80)
		e.FileID = id
		b.Scene.Files[id] = &whiteboard.FileData{ID: id}
		b.Scene.Elements = append(b.Scene.Elements, e)
		node := whiteboard.NewAINode(whiteboard.AIImage, 0, 100)
		n := whiteboard.AINodeOf(node)
		n.AddOutputs([]whiteboard.AIOutput{{Kind: "image", Path: id + ".png"}})
		if err := whiteboard.SetAINode(node, n); err != nil {
			t.Fatal(err)
		}
		b.Scene.Elements = append(b.Scene.Elements, node)
	}
	for range 6 {
		b.prepareImages(o)
		b.aiPrepareMedia(o)
		if pending := len(b.imagePending) + len(b.ai.mediaPending); pending > 2 {
			t.Fatalf("pictures and AI scheduled %d concurrent decodes", pending)
		}
		select {
		case apply := <-done:
			apply()
		case <-time.After(5 * time.Second):
			t.Fatal("queued picture never loaded")
		}
	}
	if len(b.images) != 3 || len(b.ai.media) != 3 {
		t.Fatalf("queue did not drain: pictures=%d AI=%d", len(b.images), len(b.ai.media))
	}
}

func TestBoardMediaDiscardsResultsAfterPan(t *testing.T) {
	b := NewBoard(nil)
	defer b.Close()
	e := whiteboard.NewElement(whiteboard.KindImage, 0, 0, 100, 80)
	e.FileID = "image"
	b.Scene.Elements = append(b.Scene.Elements, e)
	b.Scene.Files[e.FileID] = &whiteboard.FileData{ID: e.FileID}
	b.lastRect = ui.Rect{W: 800, H: 600}
	data := boardMediaPNG(t)
	done := make(chan func(), 1)
	o := BoardOptions{Dispatch: func(fn func()) { done <- fn }, ResolveFile: func(*whiteboard.FileData) ([]byte, error) { return data, nil }}
	b.prepareImages(o)
	b.PanX = -3000
	b.prepareImages(o)
	select {
	case apply := <-done:
		apply()
	case <-time.After(5 * time.Second):
		t.Fatal("image did not load")
	}
	if len(b.images) != 0 || len(b.imagePending) != 0 {
		t.Fatal("distant decode was retained after panning")
	}
	b.PanX = 0
	b.prepareImages(o)
	select {
	case apply := <-done:
		apply()
	case <-time.After(5 * time.Second):
		t.Fatal("returning to the image did not reload it")
	}
	if b.images[e.FileID] == nil {
		t.Fatal("returned image is missing")
	}
}

// Each fixture resource is a full 512 x 512 image. Only the first lies in the
// 800 x 600 viewport; allocation volume is not process working-set memory.
func BenchmarkBoardImageViewport(b *testing.B) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 512, 512))); err != nil {
		b.Fatal(err)
	}
	s := whiteboard.NewScene()
	for i := range 32 {
		id := fmt.Sprint(i)
		e := whiteboard.NewElement(whiteboard.KindImage, float64(i*3000), 0, 512, 512)
		e.FileID = id
		s.Elements = append(s.Elements, e)
		s.Files[id] = &whiteboard.FileData{ID: id}
	}
	o := BoardOptions{ResolveFile: func(*whiteboard.FileData) ([]byte, error) { return data.Bytes(), nil }}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		board := NewBoard(s)
		board.lastRect = ui.Rect{W: 800, H: 600}
		board.prepareImages(o)
		b.ReportMetric(float64(len(board.images)), "images/op")
		board.Close()
	}
}

func boardMediaSizedPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

// A board zoomed out to see its whole decodes its pictures as small as they
// show, keeps crops in the picture's own pixels, and decodes them sharper as
// it zooms in, showing the smaller one until then; exports keep full pixels.
func TestBoardImagesDecodeAtShownSize(t *testing.T) {
	b := NewBoard(nil)
	defer b.Close()
	e := whiteboard.NewElement(whiteboard.KindImage, 0, 0, 1000, 500)
	e.FileID = "image"
	e.Crop = &whiteboard.ImageCrop{X: 1024, Y: 0, Width: 1024, Height: 1024, NaturalWidth: 2048, NaturalHeight: 1024}
	b.Scene.Elements = append(b.Scene.Elements, e)
	b.Scene.Files[e.FileID] = &whiteboard.FileData{ID: e.FileID}
	data := boardMediaSizedPNG(t, 2048, 1024)
	done := make(chan func(), 1)
	o := BoardOptions{Dispatch: func(fn func()) { done <- fn }, ResolveFile: func(*whiteboard.FileData) ([]byte, error) { return data, nil }}
	finish := func() {
		t.Helper()
		select {
		case apply := <-done:
			apply()
		case <-time.After(5 * time.Second):
			t.Fatal("image did not load")
		}
	}
	b.lastRect = ui.Rect{W: 800, H: 600}
	b.pixelScale = 1
	b.Zoom = 0.1
	b.prepareImages(o)
	finish()
	small := b.images[e.FileID]
	if small == nil {
		t.Fatal("image did not load")
	}
	if w, h := small.bm.Size(); w != 256 || h != 128 {
		t.Fatalf("zoomed-out image decoded at %dx%d, want 256x128", w, h)
	}
	if w, h := small.natural(); w != 2048 || h != 1024 {
		t.Fatalf("natural size %vx%v, want 2048x1024", w, h)
	}
	if got := small.region(e.Crop); got != (ui.Rect{X: 128, Y: 0, W: 128, H: 128}) {
		t.Fatalf("crop region %+v in decoded pixels", got)
	}
	b.Zoom = 1
	b.prepareImages(o)
	if b.images[e.FileID] != small || !b.imagePending[e.FileID] {
		t.Fatal("zooming in did not keep the smaller picture while decoding a sharper one")
	}
	finish()
	if w, _ := b.images[e.FileID].bm.Size(); w != 1024 {
		t.Fatalf("zoomed-in image decoded %d wide, want 1024", w)
	}
	b.Zoom = 0.1
	b.prepareImages(o)
	finish()
	if w, _ := b.images[e.FileID].bm.Size(); w != 256 {
		t.Fatalf("zooming back out kept a %d wide picture", w)
	}
	export := NewBoard(b.Scene.Clone())
	defer export.Close()
	export.prepareImages(BoardOptions{ResolveFile: o.ResolveFile})
	if w, h := export.images[e.FileID].bm.Size(); w != 2048 || h != 1024 {
		t.Fatalf("export decoded %dx%d, want the full picture", w, h)
	}
}

func injectPNGTextChunkAfterIHDR(base []byte, keyword, text string) []byte {
	payload := append([]byte(keyword+"\x00"), []byte(text)...)
	var chunk bytes.Buffer
	_ = binary.Write(&chunk, binary.BigEndian, uint32(len(payload)))
	chunk.WriteString("tEXt")
	chunk.Write(payload)
	crc := crc32.ChecksumIEEE(append([]byte("tEXt"), payload...))
	_ = binary.Write(&chunk, binary.BigEndian, crc)
	// 8-byte PNG signature + 25-byte IHDR chunk = offset 33.
	var out bytes.Buffer
	out.Write(base[:33])
	out.Write(chunk.Bytes())
	out.Write(base[33:])
	return out.Bytes()
}

func TestDecodeBoardBitmapC2PAPNGNotMisclassifiedAsSVG(t *testing.T) {
	c2pa := injectPNGTextChunkAfterIHDR(boardMediaPNG(t), "c2pa.icon", `<svg xmlns="http://www.w3.org/2000/svg" width="716" height="716"><path d="M0 0h10v10z"/></svg>`)
	bb, err := decodeBoardBitmap(c2pa, 256)
	if err != nil {
		t.Fatalf("C2PA PNG with embedded <svg> failed to decode: %v", err)
	}
	if bb.w != 16 || bb.h != 8 {
		t.Fatalf("decoded size %dx%d, want 16x8", bb.w, bb.h)
	}
	// A PNG/JPEG whose compressed payload or metadata contains "\nv " and "\nf "
	// must decode as a bitmap rather than failing as an invalid Wavefront OBJ.
	objLikePNG := injectPNGTextChunkAfterIHDR(boardMediaPNG(t), "Comment", "meta\nv 1 2 3\nf 1 2 3\n")
	bb2, err := decodeBoardBitmap(objLikePNG, 256)
	if err != nil || bb2.w != 16 || bb2.h != 8 {
		t.Fatalf("PNG containing \\nv and \\nf sequences failed to decode: %+v %v", bb2, err)
	}
	svg, err := decodeBoardBitmap([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"><rect width="40" height="20" fill="#123456"/></svg>`), 256)
	if err != nil || svg.w != 40 || svg.h != 20 {
		t.Fatalf("valid SVG failed to decode: %+v %v", svg, err)
	}
}

func TestBoardPathScaleAndCacheCleanup(t *testing.T) {
	if got := boardPathScale(1); got != 1 {
		t.Fatalf("boardPathScale(1) = %v, want 1", got)
	}
	if got := boardPathScale(4); got != 4 {
		t.Fatalf("boardPathScale(4) = %v, want 4", got)
	}
	if got := boardPathScale(1.2); got != 2 {
		t.Fatalf("boardPathScale(1.2) = %v, want 2", got)
	}
	if got := boardPathScale(1.9); got != 2 {
		t.Fatalf("boardPathScale(1.9) = %v, want 2", got)
	}

	b := NewBoard(nil)
	e := whiteboard.NewElement(whiteboard.KindRectangle, 0, 0, 120, 80)
	b.Scene.Elements = append(b.Scene.Elements, e)
	_ = b.elementBounds(e)
	_ = b.elementPaths(e, 1)
	preview := NewBoard(nil)
	b.libraryPreviews = map[string]*Board{"item": preview}
	b.edit(BoardOptions{}, func() {
		b.Scene.Delete([]string{e.ID})
	})
	if _, ok := b.paths[e.ID]; ok {
		t.Fatal("deleted element remained in b.paths")
	}
	if _, ok := b.bounds[e.ID]; ok {
		t.Fatal("deleted element remained in b.bounds")
	}
	b.Close()
	if b.libraryPreviews != nil {
		t.Fatal("Close did not clear libraryPreviews")
	}
}

func TestBoardSVGDecodesAboveNominalSizeAndCaps(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"><rect width="40" height="20" fill="#123456"/></svg>`)
	cases := []struct {
		side         int
		wantW, wantH int
	}{
		{256, 256, 128},
		{1024, 1024, 512},
		{8192, 4096, 2048},
		{0, 2048, 1024},
	}
	for _, tc := range cases {
		bb, err := decodeBoardBitmap(svg, tc.side)
		if err != nil {
			t.Fatalf("side=%d decode failed: %v", tc.side, err)
		}
		if gw, gh := bb.bm.Size(); gw != tc.wantW || gh != tc.wantH {
			t.Fatalf("side=%d decoded %dx%d, want %dx%d", tc.side, gw, gh, tc.wantW, tc.wantH)
		}
		if nw, nh := bb.natural(); nw != 40 || nh != 20 {
			t.Fatalf("side=%d natural size %vx%v, want 40x20", tc.side, nw, nh)
		}
	}
	maxBB, err := decodeBoardBitmap(svg, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if !maxBB.fits(8192) || !maxBB.fits(16384) {
		t.Fatalf("max SVG bitmap (side=%d) unnecessarily requested re-decode at higher zoom", maxBB.side)
	}
	if maxBB.fits(1024) {
		t.Fatal("4096 SVG bitmap claimed to fit 1024 without downscale")
	}
}

func TestBoard3DBitmapCapsAndFits(t *testing.T) {
	view := model3d.ThumbnailView(board3DMaxSide)
	if view.Shading != model3d.Material || view.Edges || view.Wireframe {
		t.Fatalf("board thumbnail should show materials without edges: %+v", view)
	}
	obj := []byte("v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n")
	bb, err := decodeBoardBitmap(obj, 4096)
	if err != nil {
		t.Fatalf("3D decode failed: %v", err)
	}
	if gw, gh := bb.bm.Size(); gw != board3DMaxSide || gh != board3DMaxSide {
		t.Fatalf("3D decoded %dx%d, want %dx%d", gw, gh, board3DMaxSide, board3DMaxSide)
	}
	if !bb.fits(4096) || !bb.fits(0) {
		t.Fatalf("3D bitmap at max cap %d should fit 4096 and export", bb.side)
	}
}
