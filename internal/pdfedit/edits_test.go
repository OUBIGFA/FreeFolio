package pdfedit

import (
	"bytes"
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/pdf"
	"github.com/OUBIGFA/FreeFolio/internal/pdfdoc"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

func reviewPDF(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := pdf.NewWriter(&buf, "Review")
	for _, name := range []string{"Alpha", "Bravo", "Charlie", "Delta"} {
		p := w.NewVectorPage(240, 340)
		p.DrawText(name, 30, 54, 0, 20, pdf.TextStyle{}, [4]uint8{0, 0, 0, 255})
		p.AddLinkURI(20, 30, 90, 25, "https://example.org/")
		if err := w.FinishVectorPage(p); err != nil {
			t.Fatal(err)
		}
	}
	w.SetOutlines([]pdf.OutlineItem{{Title: "Bravo", Page: 1, Level: 1}})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestArrangeKeepsPageContentsAndDestinations(t *testing.T) {
	data := reviewPDF(t)
	for _, tc := range []struct {
		op          string
		pages       []int
		destination int
		order       string
	}{
		{MovePages, []int{4, 2, 2}, 1, "BDAC"},
		{MovePages, []int{1, 3}, 3, "BDAC"},
		{ReversePages, []int{1, 3}, 0, "CBAD"},
		{BlankBefore, []int{2, 4}, 0, "A BC D"},
		{BlankAfter, []int{1, 2}, 0, "A B CD"},
	} {
		t.Run(tc.op, func(t *testing.T) {
			out, err := Arrange(t.Context(), data, tc.pages, tc.op, tc.destination, "")
			if err != nil {
				t.Fatal(err)
			}
			doc, err := pdfdoc.OpenBytes(out)
			if err != nil {
				t.Fatal(err)
			}
			defer doc.Close()
			if doc.PageCount() != len(tc.order) {
				t.Fatalf("page count %d, want %d", doc.PageCount(), len(tc.order))
			}
			for i, ch := range tc.order {
				got := strings.TrimSpace(doc.PageText(i))
				if ch == ' ' && got != "" || ch != ' ' && !strings.HasPrefix(got, string(ch)) {
					t.Errorf("page %d: got %q, want %c", i+1, got, ch)
				}
			}
			if outline := doc.Outlines(); len(outline) != 1 || outline[0].Page != strings.IndexByte(tc.order, 'B') {
				t.Fatalf("bookmark %v for %q", outline, tc.order)
			}
		})
	}
}

func readAnnotations(t *testing.T, data []byte, page int) (*model.Context, []types.Dict) {
	t.Helper()
	doc, err := api.ReadAndValidate(t.Context(), bytes.NewReader(data), config(""))
	if err != nil {
		t.Fatal(err)
	}
	p, _, _, err := doc.PageDict(t.Context(), page, false)
	if err != nil {
		t.Fatal(err)
	}
	annots, err := doc.DereferenceArray(p["Annots"])
	if err != nil {
		t.Fatal(err)
	}
	var result []types.Dict
	for _, ref := range annots {
		dict, err := doc.DereferenceDict(ref)
		if err != nil {
			t.Fatal(err)
		}
		result = append(result, dict)
	}
	return doc, result
}

func TestAnnotatePreservesLinksAndPreviousBatch(t *testing.T) {
	data := reviewPDF(t)
	var marks []Mark
	for _, kind := range []string{Highlight, Underline, StrikeOut, Square, Ink, FreeText} {
		m := Mark{Page: 2, Kind: kind, Color: [3]uint8{235, 105, 42}, Points: []Point{{.7, .6}, {.1, .2}}}
		if kind == Ink {
			m.Points = append(m.Points, Point{.4, .5})
		}
		if kind == FreeText {
			m.Text = "Check (A)"
		}
		marks = append(marks, m)
	}
	for _, batch := range [][]Mark{marks[:3], marks[3:]} {
		var err error
		data, err = Annotate(t.Context(), data, batch)
		if err != nil {
			t.Fatal(err)
		}
	}
	out, err := Arrange(t.Context(), data, []int{1, 2}, ReversePages, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	doc, annots := readAnnotations(t, out, 1)
	if len(annots) != 7 || annots[0]["Subtype"] != types.Name("Link") {
		t.Fatalf("expected original link plus six annotations, got %v", annots)
	}
	for i, a := range annots[1:] {
		kind := marks[i].Kind
		if a["Subtype"] != types.Name(kind) || a["F"] != types.Integer(4) || a["NM"] == nil {
			t.Fatalf("%s: %v", kind, a)
		}
		ap, err := doc.DereferenceDict(a["AP"])
		if err != nil {
			t.Fatal(err)
		}
		form, _, err := doc.DereferenceStreamDict(ap["N"])
		if err != nil || form == nil || form.Dict["Subtype"] != types.Name("Form") || form.Decode() != nil || len(form.Content) == 0 {
			t.Fatalf("%s appearance: %v", kind, err)
		}
		switch kind {
		case Highlight, Underline, StrikeOut:
			if q, err := doc.DereferenceArray(a["QuadPoints"]); err != nil || len(q) != 8 {
				t.Errorf("%s: %v", kind, q)
			}
		case Ink:
			if paths, err := doc.DereferenceArray(a["InkList"]); err != nil || len(paths) != 1 || len(paths[0].(types.Array)) != 6 {
				t.Errorf("stroke %v", paths)
			}
		case FreeText:
			if got, err := doc.DereferenceText(a["Contents"]); err != nil || got != marks[i].Text {
				t.Errorf("contents %q: %v", got, err)
			}
		}
	}
}

func TestAnnotateInheritedCropAndRotation(t *testing.T) {
	ctx := t.Context()
	data, err := rewrite(ctx, samplePDF(t, 1), "", model.ROTATE, func(doc *model.Context) error {
		root, err := doc.Pages()
		if err != nil {
			return err
		}
		tree, err := doc.DereferenceDict(*root)
		if err != nil {
			return err
		}
		node := types.Dict{"Type": types.Name("Pages"), "Parent": *root, "Kids": tree["Kids"], "Count": types.Integer(1),
			"Rotate": types.Integer(90), "CropBox": types.NewIntegerArray(10, 20, 90, 120)}
		branch, err := doc.IndRefForNewObject(node)
		if err != nil {
			return err
		}
		page, _, _, err := doc.PageDict(ctx, 1, false)
		if err != nil {
			return err
		}
		page["Parent"] = *branch
		tree["Kids"] = types.Array{*branch}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err = Arrange(ctx, data, []int{1}, BlankAfter, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var marks []Mark
	for _, turn := range []int{0, 90, 180, 270} {
		marks = append(marks, Mark{Kind: Highlight, Turn: turn, Page: 2, Points: []Point{{.25, .2}, {.75, .8}}})
	}
	out, err := Annotate(ctx, data, marks)
	if err != nil {
		t.Fatal(err)
	}
	doc, annots := readAnnotations(t, out, 2)
	if len(annots) != 4 {
		t.Fatalf("got %d annotations", len(annots))
	}
	for i, want := range []Point{{26, 45}, {70, 40}, {74, 95}, {30, 100}} {
		q := annots[i]["QuadPoints"].(types.Array)
		x, _ := doc.DereferenceNumber(q[0])
		y, _ := doc.DereferenceNumber(q[1])
		if math.Abs(x-want.X) > .001 || math.Abs(y-want.Y) > .001 {
			t.Errorf("rotation %d: got %v,%v, want %v", marks[i].Turn, x, y, want)
		}
	}
}

func TestArrangeEncryptedPages(t *testing.T) {
	ctx := t.Context()
	data, err := Encrypt(ctx, samplePDF(t, 2), "sample")
	if err != nil {
		t.Fatal(err)
	}
	if out, err := Arrange(ctx, data, []int{2}, BlankBefore, 0, "incorrect"); err == nil || len(out) != 0 {
		t.Fatal("incorrect password accepted")
	}
	out, err := Arrange(ctx, data, []int{2}, BlankBefore, 0, "sample")
	if err != nil || !Encrypted(ctx, out) || count(t, out, "sample") != 3 {
		t.Fatalf("encrypted page insert: %v", err)
	}
}

func TestInvalidEditsReturnNoPDF(t *testing.T) {
	data := samplePDF(t, 3)
	for _, tc := range []struct {
		op    string
		pages []int
		dest  int
		want  error
	}{
		{MovePages, []int{1, 3}, 3, ErrDestination},
		{MovePages, []int{2}, 2, ErrUnchanged},
		{ReversePages, []int{1, 1}, 0, ErrReverse},
		{BlankBefore, []int{4}, 0, ErrNoPages},
	} {
		if out, err := Arrange(t.Context(), data, tc.pages, tc.op, tc.dest, ""); !errors.Is(err, tc.want) || len(out) != 0 {
			t.Errorf("%s returned %d bytes, %v", tc.op, len(out), err)
		}
	}
	good := Mark{Page: 1, Kind: Square, Points: []Point{{0, 0}, {1, 1}}}
	for _, bad := range []Mark{
		{Page: 0, Kind: Ink, Points: good.Points},
		{Page: 4, Kind: Square, Points: good.Points},
		{Page: 1, Kind: Highlight, Points: []Point{{0, 0}, {.5, math.NaN()}}},
		{Page: 1, Kind: FreeText, Points: good.Points, Text: " "},
		{Page: 1, Kind: Square, Turn: 45, Points: good.Points},
	} {
		if out, err := Annotate(t.Context(), data, []Mark{good, bad}); err == nil || len(out) != 0 {
			t.Fatalf("saved invalid annotation %v", bad)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, err := Annotate(ctx, data, []Mark{good}); !errors.Is(err, context.Canceled) || len(out) != 0 {
		t.Fatalf("canceled batch: %v", err)
	}
}
