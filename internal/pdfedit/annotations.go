package pdfedit

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/pdf"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

const (
	Highlight = "Highlight"
	Underline = "Underline"
	StrikeOut = "StrikeOut"
	Square    = "Square"
	Ink       = "Ink"
	FreeText  = "FreeText"
)

// Point is a fraction of the displayed page measured from its top left.
type Point struct{ X, Y float64 }

// Mark stores a rectangular drag or an ink stroke. Turn is the reader's
// temporary clockwise rotation when the user drew it, in addition to /Rotate.
type Mark struct {
	Page   int // 1-based
	Turn   int
	Kind   string
	Points []Point
	Color  [3]uint8
	Text   string
}

var ErrMark = errors.New("pdfedit: invalid annotation")
var ErrGlyph = errors.New("pdfedit: cannot draw the annotation text")

// Annotate writes one batch, retaining other annotations and page contents.
func Annotate(ctx context.Context, data []byte, marks []Mark) ([]byte, error) {
	if len(marks) == 0 {
		return nil, ErrMark
	}
	return rewrite(ctx, data, "", model.ADDANNOTATIONS, func(doc *model.Context) error {
		byPage := map[int][]Mark{}
		for _, m := range marks {
			byPage[m.Page] = append(byPage[m.Page], m)
		}
		for page, items := range byPage {
			d, ref, attrs, err := doc.PageDict(ctx, page, false)
			if err != nil {
				return err
			}
			box := attrs.CropBox
			if box == nil {
				box = attrs.MediaBox
			}
			if box == nil || !box.Visible() {
				return ErrMark
			}
			existing, err := doc.DereferenceArray(d["Annots"])
			if err != nil {
				return err
			}
			annots := slices.Clone(existing)
			for _, mark := range items {
				if err := ctx.Err(); err != nil {
					return err
				}
				annot, err := mark.render(doc, *ref, box, attrs.Rotate)
				if err != nil {
					return err
				}
				annots = append(annots, annot)
			}
			d["Annots"] = annots
		}
		return nil
	})
}

// Convert normalized screen coordinates to PDF user space. The crop origin
// need not be (0,0) and a rotated page may have exchanged width and height.
func (p Point) userSpace(box *types.Rectangle, turn int) Point {
	x, y := p.X, p.Y
	switch turn {
	case 90:
		x, y = y, 1-x
	case 180:
		x, y = 1-x, 1-y
	case 270:
		x, y = 1-y, x
	}
	return Point{box.LL.X + x*box.Width(), box.UR.Y - y*box.Height()}
}

func (m Mark) render(doc *model.Context, page types.IndirectRef, box *types.Rectangle, rotation int) (types.IndirectRef, error) {
	var zero types.IndirectRef
	turn := ((rotation+m.Turn)%360 + 360) % 360
	if turn%90 != 0 || len(m.Points) < 2 || (m.Kind != Ink && len(m.Points) != 2) {
		return zero, ErrMark
	}
	lo, hi := Point{1, 1}, Point{}
	for _, p := range m.Points {
		if !(p.X >= 0 && p.X <= 1 && p.Y >= 0 && p.Y <= 1) {
			return zero, ErrMark
		}
		lo.X, lo.Y = min(lo.X, p.X), min(lo.Y, p.Y)
		hi.X, hi.Y = max(hi.X, p.X), max(hi.Y, p.Y)
	}
	tl, tr := lo.userSpace(box, turn), (Point{hi.X, lo.Y}).userSpace(box, turn)
	bl, br := (Point{lo.X, hi.Y}).userSpace(box, turn), hi.userSpace(box, turn)
	rect := types.NewRectangle(min(tl.X, br.X), min(tl.Y, br.Y), max(tl.X, br.X), max(tl.Y, br.Y))
	if m.Kind == Ink {
		rect = types.NewRectangle(rect.LL.X-1, rect.LL.Y-1, rect.UR.X+1, rect.UR.Y+1)
	}
	if !rect.Visible() {
		return zero, ErrMark
	}
	r, g, b := float64(m.Color[0])/255, float64(m.Color[1])/255, float64(m.Color[2])/255
	annot := types.Dict{"Type": types.Name("Annot"), "Subtype": types.Name(m.Kind), "P": page, "F": types.Integer(4),
		"Rect": rect.Array(), "C": types.NewNumberArray(r, g, b), "NM": types.StringLiteral("FreeFolio-" + rand.Text()), "M": types.StringLiteral(types.DateString(time.Now()))}
	resources := types.NewDict()
	var ap bytes.Buffer
	fmt.Fprintf(&ap, "q %.4f %.4f %.4f rg %.4f %.4f %.4f RG 1 J 1 j\n", r, g, b, r, g, b)
	// A form with a page-space BBox keeps points and appearance in the same
	// coordinate system, including quads with a vertical baseline.
	switch m.Kind {
	case Highlight, Underline, StrikeOut:
		annot["QuadPoints"] = types.NewNumberArray(tl.X, tl.Y, tr.X, tr.Y, bl.X, bl.Y, br.X, br.Y)
		if m.Kind == Highlight {
			annot["CA"] = types.Float(0.42)
			resources["ExtGState"] = types.Dict{"GS": types.Dict{"BM": types.Name("Multiply"), "ca": types.Float(0.42)}}
			fmt.Fprintf(&ap, "/GS gs %.4f %.4f %.4f %.4f re f\n", rect.LL.X, rect.LL.Y, rect.Width(), rect.Height())
		} else {
			f := 0.90
			if m.Kind == StrikeOut {
				f = 0.5
			}
			fmt.Fprintf(&ap, "1.5 w %.4f %.4f m %.4f %.4f l S\n", tl.X+f*(bl.X-tl.X), tl.Y+f*(bl.Y-tl.Y), tr.X+f*(br.X-tr.X), tr.Y+f*(br.Y-tr.Y))
		}
	case Square:
		w := min(2, rect.Width()/2, rect.Height()/2)
		annot["BS"] = types.Dict{"W": types.Float(w), "S": types.Name("S")}
		fmt.Fprintf(&ap, "%.4f w %.4f %.4f %.4f %.4f re S\n", w, rect.LL.X+w/2, rect.LL.Y+w/2, rect.Width()-w, rect.Height()-w)
	case Ink:
		var path types.Array
		ap.WriteString("2 w\n")
		op := "m"
		for _, p := range m.Points {
			u := p.userSpace(box, turn)
			path = append(path, types.Float(u.X), types.Float(u.Y))
			fmt.Fprintf(&ap, "%.4f %.4f %s\n", u.X, u.Y, op)
			op = "l"
		}
		ap.WriteString("S\n")
		annot["InkList"] = types.Array{path}
		annot["BS"] = types.Dict{"W": types.Integer(2), "S": types.Name("S")}
	case FreeText:
		if strings.TrimSpace(m.Text) == "" || strings.ContainsAny(m.Text, "\r\n") {
			return zero, ErrMark
		}
		contents, err := types.EscapedUTF16String(m.Text)
		if err != nil {
			return zero, err
		}
		width, height := math.Hypot(br.X-bl.X, br.Y-bl.Y), math.Hypot(tl.X-bl.X, tl.Y-bl.Y)
		text, err := pdf.TextAppearance(m.Text, width, height)
		if err != nil {
			return zero, fmt.Errorf("%w: %w", ErrGlyph, err)
		}
		annot["Contents"] = types.StringLiteral(*contents)
		annot["DA"] = types.StringLiteral(fmt.Sprintf("/Helv %.2f Tf %.4f %.4f %.4f rg", height/1.25, r, g, b))
		annot["Border"] = types.NewIntegerArray(0, 0, 0)
		delete(annot, "C")
		fmt.Fprintf(&ap, "%.0f %.0f %.0f %.0f %.4f %.4f cm\n", (br.X-bl.X)/width, (br.Y-bl.Y)/width, (tl.X-bl.X)/height, (tl.Y-bl.Y)/height, bl.X, bl.Y)
		ap.Write(text)
	default:
		return zero, ErrMark
	}
	ap.WriteString("Q\n")
	form, err := doc.NewStreamDictForBuf(ap.Bytes())
	if err != nil {
		return zero, err
	}
	form.Dict["Type"], form.Dict["Subtype"] = types.Name("XObject"), types.Name("Form")
	form.Dict["BBox"], form.Dict["Resources"] = rect.Array(), resources
	if err := form.Encode(); err != nil {
		return zero, err
	}
	normal, err := doc.IndRefForNewObject(*form)
	if err != nil {
		return zero, err
	}
	annot["AP"] = types.Dict{"N": *normal}
	ref, err := doc.IndRefForNewObject(annot)
	if err != nil {
		return zero, err
	}
	return *ref, nil
}
