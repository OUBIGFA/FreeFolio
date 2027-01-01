package editor

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// Grid split cuts one picture into rows × columns pictures, as a storyboard
// sheet or a nine-grid of variations comes from a generator, and lays them
// out beside it as one group. The source keeps its pixels, crop and links.

// gridPreset is a split offered in the menu: rows × cols.
type gridPreset struct {
	rows, cols int
	label      string
}

var gridPresets = []gridPreset{
	{2, 2, "2 × 2 四宫格"},
	{3, 3, "3 × 3 九宫格"},
	{4, 4, "4 × 4 十六宫格"},
	{1, 2, "横向 2 等分"},
	{1, 3, "横向 3 等分"},
	{2, 1, "纵向 2 等分"},
	{3, 1, "纵向 3 等分"},
}

// gridGap is the space between tiles, in scene units, so the cut reads as a
// grid and each tile can be picked alone.
const gridGap = 16

type gridTile struct {
	data     []byte
	mime     string
	w, h     int
	row, col int
}

// splitImageGrid cuts the shown part of a picture, its crop and flips
// applied, into rows × cols tiles in reading order. Tile edges are rounded
// to whole pixels so the tiles add up to the source exactly. A JPEG stays
// JPEG; anything else becomes PNG, keeping transparency.
func splitImageGrid(data []byte, crop *whiteboard.ImageCrop, flipX, flipY bool, rows, cols int) ([]gridTile, error) {
	if rows < 1 || cols < 1 || rows*cols > 64 {
		return nil, fmt.Errorf("invalid grid %d×%d", rows, cols)
	}
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	area := img.Bounds()
	if crop != nil && crop.Width > 0 && crop.Height > 0 {
		// The crop is in the picture's natural pixels.
		r := image.Rect(int(math.Round(crop.X)), int(math.Round(crop.Y)), int(math.Round(crop.X+crop.Width)), int(math.Round(crop.Y+crop.Height))).Add(area.Min)
		area = r.Intersect(area)
	}
	if area.Dx() < cols || area.Dy() < rows {
		return nil, errors.New(i18n.T("图片太小，无法按所选宫格切分"))
	}
	src := image.NewNRGBA(image.Rect(0, 0, area.Dx(), area.Dy()))
	draw.Draw(src, src.Bounds(), img, area.Min, draw.Src)
	if flipX || flipY {
		src = flipNRGBA(src, flipX, flipY)
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	edge := func(i, n, size int) int { return int(math.Round(float64(i) * float64(size) / float64(n))) }
	tiles := make([]gridTile, 0, rows*cols)
	for row := range rows {
		for col := range cols {
			r := image.Rect(edge(col, cols, w), edge(row, rows, h), edge(col+1, cols, w), edge(row+1, rows, h))
			tile := src.SubImage(r)
			var buf bytes.Buffer
			mime := "image/png"
			if format == "jpeg" {
				mime = "image/jpeg"
				err = jpeg.Encode(&buf, tile, &jpeg.Options{Quality: 95})
			} else {
				err = png.Encode(&buf, tile)
			}
			if err != nil {
				return nil, err
			}
			tiles = append(tiles, gridTile{data: buf.Bytes(), mime: mime, w: r.Dx(), h: r.Dy(), row: row, col: col})
		}
	}
	return tiles, nil
}

func flipNRGBA(src *image.NRGBA, flipX, flipY bool) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	out := image.NewNRGBA(src.Bounds())
	for y := range h {
		sy := y
		if flipY {
			sy = h - 1 - y
		}
		for x := range w {
			sx := x
			if flipX {
				sx = w - 1 - x
			}
			o, s := out.PixOffset(x, y), src.PixOffset(sx, sy)
			copy(out.Pix[o:o+4], src.Pix[s:s+4])
		}
	}
	return out
}

// gridSource is the picture a grid split cuts for the element id: an image
// (an image input node included) as shown, or an AI node's current image
// result. ok is false for anything else.
func (b *Board) gridSource(id string, o BoardOptions) (e *whiteboard.Element, read func() ([]byte, error), crop *whiteboard.ImageCrop, ok bool) {
	e = b.Scene.ElementByID(id)
	if e == nil || e.IsDeleted {
		return nil, nil, nil, false
	}
	if e.Kind == whiteboard.KindImage && e.FileID != "" {
		file := b.Scene.Files[e.FileID]
		if file == nil {
			return nil, nil, nil, false
		}
		snapshot := *file
		return e, func() ([]byte, error) { return boardFileBytes(&snapshot, o) }, e.Crop, true
	}
	if n := b.aiNode(e); n != nil && n.Role != whiteboard.AIImageInput && o.AI != nil && o.AI.ReadFile != nil {
		if out := n.Output(); out != nil && out.Kind == "image" && out.Path != "" {
			path := out.Path
			return e, func() ([]byte, error) { return o.AI.ReadFile(path) }, nil, true
		}
	}
	return nil, nil, nil, false
}

// gridSplitTarget is the single selected element a grid split applies to.
func (b *Board) gridSplitTarget(o BoardOptions) (string, bool) {
	ids := b.SelectedIDs()
	if b.ReadOnly || len(ids) != 1 {
		return "", false
	}
	_, _, _, ok := b.gridSource(ids[0], o)
	return ids[0], ok
}

// gridMenu offers the presets for the selected picture.
func (b *Board) gridMenu(m *ui.Menu, o BoardOptions) {
	id, ok := b.gridSplitTarget(o)
	if !ok {
		return
	}
	m.Submenu(i18n.T("宫格切分"), func(sub *ui.Menu) {
		for _, p := range gridPresets {
			if sub.Item(i18n.T(p.label)).Chosen() {
				b.GridSplit(id, p.rows, p.cols, o)
			}
		}
	})
}

// GridSplit cuts the picture of element id into rows × cols pictures and
// places them, grouped, to its right in one undo step. Decoding and encoding
// run off the main thread when the host can dispatch back to it.
func (b *Board) GridSplit(id string, rows, cols int, o BoardOptions) {
	src, read, crop, ok := b.gridSource(id, o)
	if !ok || b.ReadOnly {
		return
	}
	b.err = nil
	flipX, flipY := src.Kind == whiteboard.KindImage && src.Scale[0] < 0, src.Kind == whiteboard.KindImage && src.Scale[1] < 0
	box := whiteboard.Box{X: src.X, Y: src.Y, W: src.W, H: src.H}
	isImage := src.Kind == whiteboard.KindImage
	work := func() ([]gridTile, error) {
		data, err := read()
		if err != nil {
			return nil, err
		}
		return splitImageGrid(data, crop, flipX, flipY, rows, cols)
	}
	done := func(tiles []gridTile, err error) {
		if err != nil {
			b.err = err
			return
		}
		b.placeGridTiles(box, isImage, rows, cols, tiles, o)
	}
	if o.Dispatch != nil {
		go func() { tiles, err := work(); o.Dispatch(func() { done(tiles, err) }) }()
		return
	}
	done(work())
}

// placeGridTiles lays the tiles out to the right of the source box in their
// grid, the whole as wide as an image source is shown (an AI node's result
// is laid out at most 600 on its longer side), groups and selects them.
func (b *Board) placeGridTiles(src whiteboard.Box, isImage bool, rows, cols int, tiles []gridTile, o BoardOptions) {
	if b.ReadOnly || len(tiles) != rows*cols {
		return
	}
	var pw, ph float64
	for _, t := range tiles {
		if t.row == 0 {
			pw += float64(t.w)
		}
		if t.col == 0 {
			ph += float64(t.h)
		}
	}
	scale := 600 / math.Max(pw, ph)
	if isImage && pw > 0 {
		scale = src.W / pw
	}
	x0, y0 := src.X+src.W+100, src.Y
	b.edit(o, func() {
		ids := make([]string, 0, len(tiles))
		y := y0
		x := x0
		for i, t := range tiles {
			if t.col == 0 && i > 0 {
				y += float64(tiles[i-1].h)*scale + gridGap
				x = x0
			}
			w, h := float64(t.w)*scale, float64(t.h)*scale
			fileID := digest(t.data)
			e := whiteboard.NewElement(whiteboard.KindImage, x, y, w, h)
			e.FileID, e.Status = fileID, "saved"
			b.Scene.Files[fileID] = &whiteboard.FileData{ID: fileID, MIMEType: t.mime, DataURL: "data:" + t.mime + ";base64," + base64.StdEncoding.EncodeToString(t.data)}
			b.Scene.Elements = append(b.Scene.Elements, e)
			ids = append(ids, e.ID)
			x += w + gridGap
		}
		if g := b.Scene.Group(ids); g != "" {
			b.Scene.RenameGroup(g, fmt.Sprintf(i18n.T("宫格 %d×%d"), rows, cols))
		}
		b.selectIDs(ids)
	})
}

// BoardExportImage is a picture the board hands the host to save: Name is
// a suggested file name, Data the encoded picture as shown.
type BoardExportImage struct {
	Name string
	Data []byte
}

// exportableImages are the selected elements a picture export takes:
// images and AI nodes showing an image result.
func (b *Board) exportableImages(o BoardOptions) []string {
	var ids []string
	for _, id := range b.SelectedIDs() {
		if _, _, _, ok := b.gridSource(id, o); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// imageReader captures the current output, crop and flips before leaving
// the UI thread. Both image export and OneBot use the same pixels.
func (b *Board) imageReader(id string, index int, o BoardOptions) func() (BoardExportImage, error) {
	e, read, crop, ok := b.gridSource(id, o)
	if !ok {
		return nil
	}
	if crop != nil {
		snapshot := *crop
		crop = &snapshot
	}
	name := fmt.Sprintf("image-%02d", index)
	if n := b.aiNode(e); n != nil && strings.TrimSpace(n.Title) != "" {
		name = fmt.Sprintf("%s-%02d", strings.TrimSpace(n.Title), index)
	}
	flipX := e.Kind == whiteboard.KindImage && e.Scale[0] < 0
	flipY := e.Kind == whiteboard.KindImage && e.Scale[1] < 0
	return func() (BoardExportImage, error) {
		data, err := read()
		if err != nil {
			return BoardExportImage{}, err
		}
		if crop != nil || flipX || flipY {
			tiles, err := splitImageGrid(data, crop, flipX, flipY, 1, 1)
			if err != nil {
				return BoardExportImage{}, err
			}
			data = tiles[0].data
		}
		_, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return BoardExportImage{}, err
		}
		if format == "jpeg" {
			format = "jpg"
		}
		return BoardExportImage{Name: name + "." + format, Data: data}, nil
	}
}

// ExportSelectedImages hands the selected pictures to the host as shown: an
// image's crop and flips are applied, through a 1×1 grid split, while an
// untouched image or an AI result keeps its original file. Reading runs
// off the main thread when the host can dispatch back.
func (b *Board) ExportSelectedImages(o BoardOptions) {
	ids := b.exportableImages(o)
	if len(ids) == 0 || o.ExportImages == nil {
		return
	}
	jobs := make([]func() (BoardExportImage, error), 0, len(ids))
	for i, id := range ids {
		jobs = append(jobs, b.imageReader(id, i+1, o))
	}
	work := func() ([]BoardExportImage, error) {
		out := make([]BoardExportImage, 0, len(jobs))
		for _, read := range jobs {
			picture, err := read()
			if err != nil {
				return nil, err
			}
			out = append(out, picture)
		}
		return out, nil
	}
	done := func(images []BoardExportImage, err error) {
		if err != nil {
			b.err = err
			return
		}
		o.ExportImages(images)
	}
	if o.Dispatch != nil {
		go func() { images, err := work(); o.Dispatch(func() { done(images, err) }) }()
		return
	}
	done(work())
}
