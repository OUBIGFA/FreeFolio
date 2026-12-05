package app

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"strconv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

func decodeBoardImageRGBA(raw []byte) (*image.NRGBA, error) {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf(i18n.T("无法解码输入图片：%v"), err)
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Copy(dst, image.Point{}, src, b, draw.Src, nil)
	return dst, nil
}

func encodeBoardPNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func parseAspectRatio(ratio string) (float64, bool) {
	a, b, ok := strings.Cut(strings.TrimSpace(ratio), ":")
	if !ok {
		return 0, false
	}
	w, errW := strconv.ParseFloat(strings.TrimSpace(a), 64)
	h, errH := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if errW != nil || errH != nil || w <= 0 || h <= 0 {
		return 0, false
	}
	return w / h, true
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func clampedBoundsMax(w, h, limit int) (int, int) {
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	if limit > 0 && (w > limit || h > limit) {
		scale := float64(limit) / float64(max(w, h))
		w = max(1, int(math.Round(float64(w)*scale)))
		h = max(1, int(math.Round(float64(h)*scale)))
	}
	return w, h
}

// buildOutpaintCanvasAndMask expands an image outward along the requested
// direction and returns the padded canvas PNG plus an RGBA mask PNG whose
// expanded region has alpha=0 (editable) and preserved original has alpha=255.
func buildOutpaintCanvasAndMask(raw []byte, p whiteboard.AIParams) (canvasPNG, maskPNG []byte, summary string, err error) {
	src, err := decodeBoardImageRGBA(raw)
	if err != nil {
		return nil, nil, "", err
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	pct := p.OutpaintRatio
	if pct <= 0 {
		pct = 25
	}
	pct = max(10, min(100, pct))
	addW := max(16, int(math.Round(float64(sw)*float64(pct)/100.0)))
	addH := max(16, int(math.Round(float64(sh)*float64(pct)/100.0)))

	var left, right, top, bottom int
	dir := p.OutpaintDirection
	if dir == "" {
		dir = "all"
	}
	switch dir {
	case "horizontal":
		left, right = addW, addW
		summary = "left and right sides"
	case "vertical":
		top, bottom = addH, addH
		summary = "top and bottom sides"
	case "left":
		left = addW
		summary = "left side"
	case "right":
		right = addW
		summary = "right side"
	case "up":
		top = addH
		summary = "top side"
	case "down":
		bottom = addH
		summary = "bottom side"
	default:
		left, right, top, bottom = addW/2, addW/2, addH/2, addH/2
		summary = "all four sides"
	}
	canvasPNG, maskPNG, err = renderPaddedCanvasAndMask(src, left, right, top, bottom)
	return canvasPNG, maskPNG, summary, err
}

// buildReframeCanvasAndMask pads src into the exact target aspect ratio for AI
// generative reframing, returning the padded canvas and alpha=0 expansion mask.
func buildReframeCanvasAndMask(raw []byte, aspect string) (canvasPNG, maskPNG []byte, err error) {
	src, err := decodeBoardImageRGBA(raw)
	if err != nil {
		return nil, nil, err
	}
	ratio, ok := parseAspectRatio(aspect)
	if !ok {
		ratio = 16.0 / 9.0
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	cur := float64(sw) / float64(sh)
	var left, right, top, bottom int
	if ratio > cur {
		tw := int(math.Round(float64(sh) * ratio))
		extra := max(0, tw-sw)
		left = extra / 2
		right = extra - left
	} else if ratio < cur {
		th := int(math.Round(float64(sw) / ratio))
		extra := max(0, th-sh)
		top = extra / 2
		bottom = extra - top
	}
	return renderPaddedCanvasAndMask(src, left, right, top, bottom)
}

func renderPaddedCanvasAndMask(src *image.NRGBA, left, right, top, bottom int) ([]byte, []byte, error) {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	tw, th := sw+left+right, sh+top+bottom
	// Keep canvas within 2048px so cloud and local image models accept it cleanly.
	clampedW, clampedH := clampedBoundsMax(tw, th, 2048)
	scale := float64(clampedW) / float64(tw)
	if scale < 1 {
		sw = max(1, int(math.Round(float64(sw)*scale)))
		sh = max(1, int(math.Round(float64(sh)*scale)))
		left = int(math.Round(float64(left) * scale))
		top = int(math.Round(float64(top) * scale))
		tw, th = clampedW, clampedH
		resized := image.NewNRGBA(image.Rect(0, 0, sw, sh))
		draw.CatmullRom.Scale(resized, resized.Bounds(), src, src.Bounds(), draw.Src, nil)
		src = resized
	}

	canvas := image.NewNRGBA(image.Rect(0, 0, tw, th))
	for y := 0; y < th; y++ {
		sy := min(sh-1, max(0, y-top))
		for x := 0; x < tw; x++ {
			sx := min(sw-1, max(0, x-left))
			canvas.SetNRGBA(x, y, src.NRGBAAt(sx, sy))
		}
	}
	mask := image.NewNRGBA(image.Rect(0, 0, tw, th))
	for y := top; y < top+sh && y < th; y++ {
		if y < 0 {
			continue
		}
		for x := left; x < left+sw && x < tw; x++ {
			if x < 0 {
				continue
			}
			mask.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	cPNG, err := encodeBoardPNG(canvas)
	if err != nil {
		return nil, nil, err
	}
	mPNG, err := encodeBoardPNG(mask)
	if err != nil {
		return nil, nil, err
	}
	return cPNG, mPNG, nil
}

// runLocalReframe applies deterministic crop, solid pad, or blurred-background pad.
func runLocalReframe(raw []byte, p whiteboard.AIParams) ([]byte, error) {
	src, err := decodeBoardImageRGBA(raw)
	if err != nil {
		return nil, err
	}
	ratio, ok := parseAspectRatio(p.AspectRatio)
	if !ok {
		ratio = 16.0 / 9.0
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	cur := float64(sw) / float64(sh)
	if p.ReframeMode == "crop" {
		cw, ch := sw, sh
		if ratio > cur {
			ch = max(1, int(math.Round(float64(sw)/ratio)))
		} else {
			cw = max(1, int(math.Round(float64(sh)*ratio)))
		}
		ox, oy := (sw-cw)/2, (sh-ch)/2
		dst := image.NewNRGBA(image.Rect(0, 0, cw, ch))
		draw.Copy(dst, image.Point{}, src, image.Rect(ox, oy, ox+cw, oy+ch), draw.Src, nil)
		return encodeBoardPNG(dst)
	}
	tw, th := sw, sh
	if ratio > cur {
		tw = max(sw, int(math.Round(float64(sh)*ratio)))
	} else {
		th = max(sh, int(math.Round(float64(sw)/ratio)))
	}
	tw, th = clampedBoundsMax(tw, th, 4096)
	dst := image.NewNRGBA(image.Rect(0, 0, tw, th))
	if p.ReframeMode == "blur-pad" {
		smallW, smallH := max(16, tw/12), max(16, th/12)
		small := image.NewNRGBA(image.Rect(0, 0, smallW, smallH))
		draw.BiLinear.Scale(small, small.Bounds(), src, src.Bounds(), draw.Src, nil)
		small = boxBlurNRGBA(small, 3)
		draw.BiLinear.Scale(dst, dst.Bounds(), small, small.Bounds(), draw.Src, nil)
	} else {
		fillNRGBA(dst, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	}
	scale := min(float64(tw)/float64(sw), float64(th)/float64(sh))
	fw := max(1, int(math.Round(float64(sw)*scale)))
	fh := max(1, int(math.Round(float64(sh)*scale)))
	ox, oy := (tw-fw)/2, (th-fh)/2
	draw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+fw, oy+fh), src, src.Bounds(), draw.Over, nil)
	return encodeBoardPNG(dst)
}

func runLocalCrop(raw []byte, p whiteboard.AIParams) ([]byte, error) {
	src, err := decodeBoardImageRGBA(raw)
	if err != nil {
		return nil, err
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	inset := max(0, min(40, p.CropInset))
	ix := int(math.Round(float64(sw) * float64(inset) / 100.0))
	iy := int(math.Round(float64(sh) * float64(inset) / 100.0))
	x0, y0, x1, y1 := ix, iy, max(ix+1, sw-ix), max(iy+1, sh-iy)
	cw, ch := x1-x0, y1-y0
	if ratio, ok := parseAspectRatio(p.AspectRatio); ok {
		cur := float64(cw) / float64(ch)
		tw, th := cw, ch
		if ratio > cur {
			th = max(1, int(math.Round(float64(cw)/ratio)))
		} else {
			tw = max(1, int(math.Round(float64(ch)*ratio)))
		}
		ox, oy := x0+(cw-tw)/2, y0+(ch-th)/2
		switch p.CropAnchor {
		case "top":
			oy = y0
		case "bottom":
			oy = y1 - th
		case "left":
			ox = x0
		case "right":
			ox = x1 - tw
		}
		x0, y0, cw, ch = ox, oy, tw, th
	}
	dst := image.NewNRGBA(image.Rect(0, 0, cw, ch))
	draw.Copy(dst, image.Point{}, src, image.Rect(x0, y0, x0+cw, y0+ch), draw.Src, nil)
	return encodeBoardPNG(dst)
}

func runLocalResize(raw []byte, p whiteboard.AIParams) ([]byte, error) {
	src, err := decodeBoardImageRGBA(raw)
	if err != nil {
		return nil, err
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	spec := strings.TrimSpace(p.Size)
	if spec == "" {
		spec = "1024"
	}
	var tw, th int
	if a, b, ok := strings.Cut(strings.ToLower(spec), "x"); ok {
		tw, _ = strconv.Atoi(strings.TrimSpace(a))
		th, _ = strconv.Atoi(strings.TrimSpace(b))
	} else {
		edge, _ := strconv.Atoi(spec)
		if edge <= 0 {
			edge = 1024
		}
		if sw >= sh {
			tw = edge
			th = max(1, int(math.Round(float64(sh)*float64(edge)/float64(sw))))
		} else {
			th = edge
			tw = max(1, int(math.Round(float64(sw)*float64(edge)/float64(sh))))
		}
	}
	tw, th = clampedBoundsMax(tw, th, 4096)
	mode := p.ResizeMode
	if mode == "" {
		mode = "long-edge"
	}
	if mode == "fit" {
		scale := min(float64(tw)/float64(sw), float64(th)/float64(sh))
		fw := max(1, int(math.Round(float64(sw)*scale)))
		fh := max(1, int(math.Round(float64(sh)*scale)))
		dst := image.NewNRGBA(image.Rect(0, 0, tw, th))
		ox, oy := (tw-fw)/2, (th-fh)/2
		draw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+fw, oy+fh), src, src.Bounds(), draw.Src, nil)
		return encodeBoardPNG(dst)
	}
	if mode == "cover" {
		ratio := float64(tw) / float64(th)
		cur := float64(sw) / float64(sh)
		cw, ch := sw, sh
		if ratio > cur {
			ch = max(1, int(math.Round(float64(sw)/ratio)))
		} else {
			cw = max(1, int(math.Round(float64(sh)*ratio)))
		}
		ox, oy := (sw-cw)/2, (sh-ch)/2
		dst := image.NewNRGBA(image.Rect(0, 0, tw, th))
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, image.Rect(ox, oy, ox+cw, oy+ch), draw.Src, nil)
		return encodeBoardPNG(dst)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, tw, th))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	return encodeBoardPNG(dst)
}

func runLocalAdjust(raw []byte, p whiteboard.AIParams) ([]byte, error) {
	src, err := decodeBoardImageRGBA(raw)
	if err != nil {
		return nil, err
	}
	if p.FilterPreset == "blur" {
		src = boxBlurNRGBA(src, 4)
	}
	b := src.Bounds()
	dst := image.NewNRGBA(b)
	bright := float64(p.Brightness) * 2.55
	contrast := (100.0 + float64(p.Contrast)) / 100.0
	if contrast < 0.1 {
		contrast = 0.1
	}
	sat := (100.0 + float64(p.Saturation)) / 100.0
	if sat < 0 {
		sat = 0
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := src.NRGBAAt(x, y)
			r, g, bl := float64(c.R), float64(c.G), float64(c.B)
			r = (r-128)*contrast + 128 + bright
			g = (g-128)*contrast + 128 + bright
			bl = (bl-128)*contrast + 128 + bright
			lum := 0.299*r + 0.587*g + 0.114*bl
			r = lum + (r-lum)*sat
			g = lum + (g-lum)*sat
			bl = lum + (bl-lum)*sat
			switch p.FilterPreset {
			case "bw":
				l := 0.299*r + 0.587*g + 0.114*bl
				r, g, bl = l, l, l
			case "warm":
				r *= 1.10
				g *= 1.03
				bl *= 0.88
			case "cool":
				r *= 0.90
				g *= 1.00
				bl *= 1.12
			case "film":
				r = r*1.04 + 6
				g = g*0.99 + 4
				bl = bl*0.92 + 12
			case "invert":
				r, g, bl = 255-r, 255-g, 255-bl
			}
			dst.SetNRGBA(x, y, color.NRGBA{R: clampByte(r), G: clampByte(g), B: clampByte(bl), A: c.A})
		}
	}
	return encodeBoardPNG(dst)
}

func runLocalComposite(raws [][]byte, p whiteboard.AIParams) ([]byte, error) {
	if len(raws) < 2 {
		return nil, errors.New(i18n.T("请至少连接两张图片"))
	}
	imgs := make([]*image.NRGBA, 0, len(raws))
	for _, raw := range raws {
		im, err := decodeBoardImageRGBA(raw)
		if err != nil {
			return nil, err
		}
		imgs = append(imgs, im)
	}
	gap := max(0, min(64, p.CompositeGap))
	var bg color.NRGBA
	switch p.CompositeBg {
	case "white":
		bg = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	case "black":
		bg = color.NRGBA{R: 20, G: 20, B: 20, A: 255}
	default:
		bg = color.NRGBA{}
	}
	layout := p.CompositeLayout
	if layout == "" {
		layout = "horizontal"
	}
	switch layout {
	case "overlay":
		base := imgs[0]
		tw, th := base.Bounds().Dx(), base.Bounds().Dy()
		dst := image.NewNRGBA(image.Rect(0, 0, tw, th))
		if bg.A > 0 {
			fillNRGBA(dst, bg)
		}
		draw.Draw(dst, dst.Bounds(), base, image.Point{}, draw.Over)
		for _, layer := range imgs[1:] {
			lw, lh := layer.Bounds().Dx(), layer.Bounds().Dy()
			scale := min(float64(tw)/float64(lw), float64(th)/float64(lh))
			fw := max(1, int(math.Round(float64(lw)*scale)))
			fh := max(1, int(math.Round(float64(lh)*scale)))
			ox, oy := (tw-fw)/2, (th-fh)/2
			draw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+fw, oy+fh), layer, layer.Bounds(), draw.Over, nil)
		}
		return encodeBoardPNG(dst)
	case "vertical":
		targetW := 0
		for _, im := range imgs {
			targetW = max(targetW, im.Bounds().Dx())
		}
		targetW = min(targetW, 2048)
		heights := make([]int, len(imgs))
		totalH := gap * (len(imgs) - 1)
		for i, im := range imgs {
			h := max(1, int(math.Round(float64(im.Bounds().Dy())*float64(targetW)/float64(im.Bounds().Dx()))))
			heights[i] = h
			totalH += h
		}
		dst := image.NewNRGBA(image.Rect(0, 0, targetW, totalH))
		if bg.A > 0 {
			fillNRGBA(dst, bg)
		}
		y := 0
		for i, im := range imgs {
			draw.CatmullRom.Scale(dst, image.Rect(0, y, targetW, y+heights[i]), im, im.Bounds(), draw.Over, nil)
			y += heights[i] + gap
		}
		return encodeBoardPNG(dst)
	case "grid":
		cols := int(math.Ceil(math.Sqrt(float64(len(imgs)))))
		rows := int(math.Ceil(float64(len(imgs)) / float64(cols)))
		cellW, cellH := 0, 0
		for _, im := range imgs {
			cellW = max(cellW, im.Bounds().Dx())
			cellH = max(cellH, im.Bounds().Dy())
		}
		cellW, cellH = clampedBoundsMax(cellW, cellH, 1024)
		tw := cols*cellW + (cols-1)*gap
		th := rows*cellH + (rows-1)*gap
		dst := image.NewNRGBA(image.Rect(0, 0, tw, th))
		if bg.A > 0 {
			fillNRGBA(dst, bg)
		}
		for i, im := range imgs {
			r, col := i/cols, i%cols
			x0, y0 := col*(cellW+gap), r*(cellH+gap)
			scale := min(float64(cellW)/float64(im.Bounds().Dx()), float64(cellH)/float64(im.Bounds().Dy()))
			fw := max(1, int(math.Round(float64(im.Bounds().Dx())*scale)))
			fh := max(1, int(math.Round(float64(im.Bounds().Dy())*scale)))
			ox, oy := x0+(cellW-fw)/2, y0+(cellH-fh)/2
			draw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+fw, oy+fh), im, im.Bounds(), draw.Over, nil)
		}
		return encodeBoardPNG(dst)
	default: // horizontal
		targetH := 0
		for _, im := range imgs {
			targetH = max(targetH, im.Bounds().Dy())
		}
		targetH = min(targetH, 2048)
		widths := make([]int, len(imgs))
		totalW := gap * (len(imgs) - 1)
		for i, im := range imgs {
			w := max(1, int(math.Round(float64(im.Bounds().Dx())*float64(targetH)/float64(im.Bounds().Dy()))))
			widths[i] = w
			totalW += w
		}
		dst := image.NewNRGBA(image.Rect(0, 0, totalW, targetH))
		if bg.A > 0 {
			fillNRGBA(dst, bg)
		}
		x := 0
		for i, im := range imgs {
			draw.CatmullRom.Scale(dst, image.Rect(x, 0, x+widths[i], targetH), im, im.Bounds(), draw.Over, nil)
			x += widths[i] + gap
		}
		return encodeBoardPNG(dst)
	}
}

func fillNRGBA(img *image.NRGBA, c color.NRGBA) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
}

func boxBlurNRGBA(src *image.NRGBA, radius int) *image.NRGBA {
	if radius <= 0 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	tmp := image.NewNRGBA(image.Rect(0, 0, w, h))
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sr, sg, sb, sa, count int
			for dx := -radius; dx <= radius; dx++ {
				nx := min(w-1, max(0, x+dx))
				c := src.NRGBAAt(nx, y)
				sr += int(c.R)
				sg += int(c.G)
				sb += int(c.B)
				sa += int(c.A)
				count++
			}
			tmp.SetNRGBA(x, y, color.NRGBA{R: uint8(sr / count), G: uint8(sg / count), B: uint8(sb / count), A: uint8(sa / count)})
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sr, sg, sb, sa, count int
			for dy := -radius; dy <= radius; dy++ {
				ny := min(h-1, max(0, y+dy))
				c := tmp.NRGBAAt(x, ny)
				sr += int(c.R)
				sg += int(c.G)
				sb += int(c.B)
				sa += int(c.A)
				count++
			}
			dst.SetNRGBA(x, y, color.NRGBA{R: uint8(sr / count), G: uint8(sg / count), B: uint8(sb / count), A: uint8(sa / count)})
		}
	}
	return dst
}
