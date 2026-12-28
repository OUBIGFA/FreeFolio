package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/pdf"
	"github.com/OUBIGFA/FreeFolio/internal/pdfedit"
)

func markupFixture(t *testing.T, external bool) (*App, *ui.Tester, string, []byte) {
	t.Helper()
	var buf bytes.Buffer
	w := pdf.NewWriter(&buf, "Review")
	for _, title := range []string{"Project overview", "Milestones", "References"} {
		p := w.NewVectorPage(480, 640)
		p.DrawText(title, 42, 64, 0, 24, pdf.TextStyle{Bold: true}, [4]uint8{20, 25, 40, 255})
		p.DrawText("Update the schedule before sharing the draft", 42, 103, 0, 13, pdf.TextStyle{}, [4]uint8{44, 55, 72, 255})
		if err := w.FinishVectorPage(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestApp(t)
	full := filepath.Join(root(a), "Review.pdf")
	if external {
		full = externalFile(t, "Review.pdf", buf.String())
		if !a.openSystemFile(full) {
			t.Fatal("open external PDF")
		}
	} else {
		if err := os.WriteFile(full, buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		a.open("Review.pdf")
	}
	tt.Frame()
	tt.Frame()
	return a, tt, full, buf.Bytes()
}

func pdfClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(i18n.T(label)); err != nil {
		t.Fatalf("click %s: %v, labels %v", label, err, tt.Texts())
	}
	tt.Frame()
	tt.Frame()
}

func dragPDF(t *testing.T, tt *ui.Tester, x, y, w, h float32) {
	t.Helper()
	r, ok := tt.Find(i18n.T("PDF 阅读器"))
	if !ok {
		t.Fatal("missing viewport")
	}
	x += r.X
	y += r.Y
	tt.Press(x, y)
	tt.Move(x+w/2, y+h/2)
	tt.Move(x+w, y+h)
	tt.Release(x+w, y+h)
	tt.Frame()
}

func TestPDFMarkupFromReader(t *testing.T) {
	for _, external := range []bool{false, true} {
		a, tt, full, original := markupFixture(t, external)
		pdfClick(t, tt, "批注 PDF")
		dragPDF(t, tt, 240, 125, 175, 26)
		if !a.doc.dirty() {
			t.Fatalf("no pending highlight (external=%t, annotating=%t)", external, a.doc.pdf.Annotating())
		}
		pdfClick(t, tt, "画笔")
		dragPDF(t, tt, 250, 190, 127, 31)
		if n := len(a.doc.pdf.PendingMarks()); n != 2 {
			t.Fatalf("got %d marks", n)
		}
		pdfClick(t, tt, "撤销批注")
		if len(a.doc.pdf.PendingMarks()) != 1 {
			t.Fatal("undo")
		}
		pdfClick(t, tt, "重做批注")
		marks := a.doc.pdf.PendingMarks()
		if len(marks) != 2 || marks[0].Kind != pdfedit.Highlight || marks[1].Kind != pdfedit.Ink {
			t.Fatalf("redo %v", marks)
		}
		if got, _ := os.ReadFile(full); !bytes.Equal(got, original) {
			t.Fatal("preview changed file")
		}
		pdfClick(t, tt, "保存批注")
		if a.doc.dirty() || a.doc.saveErr != nil || a.doc.pdf.PageCount() != 3 {
			t.Fatalf("save/reopen %v", a.doc.saveErr)
		}
		saved, _ := os.ReadFile(full)
		if bytes.Equal(saved, original) {
			t.Fatal("annotations not saved")
		}
		pdfClick(t, tt, "编辑 PDF 页面")
		pdfClick(t, tt, "后插空白页")
		pdfClick(t, tt, "执行")
		if a.doc.pdf.PageCount() != 4 {
			t.Fatalf("insert: %q", a.pdfPages.err)
		}
		tt.Advance(300 * time.Millisecond)
		pdfClick(t, tt, "撤销")
		if got, _ := os.ReadFile(full); !bytes.Equal(got, saved) {
			t.Fatal("undo did not restore annotated file")
		}
	}
}

func TestPDFMarkupConflictAndCanceledStroke(t *testing.T) {
	a, tt, full, original := markupFixture(t, false)
	pdfClick(t, tt, "批注 PDF")
	tt.Press(230, 250)
	tt.Move(325, 360)
	tt.CancelPress()
	tt.Frame()
	if a.doc.dirty() {
		t.Fatal("canceled stroke committed")
	}
	dragPDF(t, tt, 140, 164, 160, 35)
	a.pdfPages.openPDFPages(a.doc)
	a.pdfPages.runPDFPages()
	if a.pdfPages.err == "" || !a.doc.dirty() {
		t.Fatal("page edit dropped pending markup")
	}
	a.pdfPages.open = false
	changed := append(original, '\n')
	if err := fsutil.WriteFileAtomic(full, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.doc.save(); !errors.Is(err, errPDFChanged) || !a.doc.dirty() {
		t.Fatalf("external edit %v", err)
	}
	if got, _ := os.ReadFile(full); !bytes.Equal(got, changed) {
		t.Fatal("conflict overwrote the external change")
	}
	tt.Frame()
	pdfClick(t, tt, "放弃批注并重新载入")
	if a.doc.dirty() || a.doc.conflict || a.doc.saveErr != nil {
		t.Fatal("could not reload the new version")
	}
}

func TestPDFMarkupSeparateWindow(t *testing.T) {
	a, _, full, original := markupFixture(t, false)
	w := &fakeWindow{}
	a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
		w.view, w.close = view, close
		return w
	}
	a.openInWindow(a.doc.space, a.doc.rel)
	tt := ui.NewTester(w.view, 900, 700)
	tt.Frame()
	tt.Frame()
	pdfClick(t, tt, "批注 PDF")
	d := a.windows[0].doc
	d.pdf.TwoPage = true
	tt.Frame()
	tt.Frame()
	dragPDF(t, tt, 540, 110, 150, 26)
	if marks := d.pdf.PendingMarks(); len(marks) != 1 || marks[0].Page != 2 {
		t.Fatalf("right page %v", marks)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if d.dirty() {
		t.Fatal("undo shortcut")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	tt.Frame()
	if !d.dirty() {
		t.Fatal("redo shortcut")
	}
	tt.Key(ui.Cmd, ui.KeyS)
	tt.Advance(300 * time.Millisecond)
	if saved, err := os.ReadFile(full); err != nil || bytes.Equal(saved, original) || d.dirty() || !d.pdf.TwoPage {
		t.Fatalf("save shortcut: %v, %v", d.saveErr, err)
	}
	pdfClick(t, tt, "撤销")
	if got, _ := os.ReadFile(full); !bytes.Equal(got, original) {
		t.Fatal("window undo")
	}
	pdfClick(t, tt, "编辑 PDF 页面")
	pdfClick(t, tt, "倒排")
	pdfClick(t, tt, "执行")
	if a.pdfPages.open || !strings.Contains(a.windows[0].doc.pdf.Doc.PageText(0), "References") {
		t.Fatalf("reorder in own window: %s", a.pdfPages.err)
	}
}

func TestPDFMarkupReadOnlyAndAsyncSave(t *testing.T) {
	a, tt, full, original := markupFixture(t, false)
	d := a.doc
	d.ed.SetReadOnly(true)
	tt.Frame()
	if d.canMarkPDF() {
		t.Fatal("read-only tools enabled")
	}
	a.pdfPages.openPDFPages(d)
	a.pdfPages.op = pdfedit.ReversePages
	a.pdfPages.runPDFPages()
	if got, _ := os.ReadFile(full); !bytes.Equal(got, original) || a.pdfPages.err == "" {
		t.Fatal("read-only page edit")
	}
	a.pdfPages.open = false
	d.ed.SetReadOnly(false)
	tt.Frame()
	pdfClick(t, tt, "批注 PDF")
	d.pdf.SetZoom(1.25)
	d.pdf.GoToPage(1, true)
	tt.Frame()
	tt.Frame()
	dragPDF(t, tt, 230, 140, 160, 36)
	if marks := d.pdf.PendingMarks(); len(marks) != 1 || marks[0].Page != 2 {
		t.Fatalf("zoom and scroll %v", marks)
	}
	posted := make(chan func(), 1)
	if err := d.savePDFMarks(func(fn func()) { posted <- fn }, &a.pdfPages); err != nil {
		t.Fatal(err)
	}
	a.pdfPages.saveMarks(d)
	if err := d.save(); err != nil {
		t.Fatal(err)
	}
	(<-posted)()
	if d.savedWrites != 1 || d.dirty() || d.saving || d.pdf.CurrentPage != 1 || d.pdf.Zoom != 1.25 {
		t.Fatalf("save count %d, page %d, zoom %f", d.savedWrites, d.pdf.CurrentPage, d.pdf.Zoom)
	}
}

func TestPDFMarkupEncryptedReader(t *testing.T) {
	a, tt, full, _ := markupFixture(t, false)
	a.pdfPages.openPDFPages(a.doc)
	a.pdfPages.op, a.pdfPages.password = pdfOpEncrypt, "test"
	a.pdfPages.runPDFPages()
	if a.doc.canMarkPDF() || !a.doc.canOrganizePDF() || a.pdfPages.err != "" {
		t.Fatalf("encrypted reader: %s, %v", a.pdfPages.err, a.doc.pdf.LoadErr)
	}
	tt.Frame()
	pdfClick(t, tt, "编辑 PDF 页面")
	if a.pdfPages.op != pdfOpDecrypt {
		t.Fatal("expected decrypt")
	}
	a.pdfPages.password = "test"
	pdfClick(t, tt, "执行")
	if !a.doc.canMarkPDF() || a.doc.pdf.PageCount() != 3 {
		t.Fatalf("decrypt: %s", a.pdfPages.err)
	}
	if data, err := os.ReadFile(full); err != nil || pdfedit.Encrypted(t.Context(), data) {
		t.Fatalf("still encrypted: %v", err)
	}
}

func TestPDFMarkupSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect PDF tools")
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	for _, opt := range []struct {
		name, language string
		dark           bool
		width, height  int
	}{{"light", "zh-Hans", false, 1200, 760}, {"dark", "zh-Hans", true, 860, 580}, {"narrow", "en", false, 640, 420}} {
		t.Run(opt.name, func(t *testing.T) {
			a, tt, _, _ := markupFixture(t, false)
			a.prefs.Language = opt.language
			a.applyLanguage()
			tt.SetDark(opt.dark)
			tt.SetSize(opt.width, opt.height)
			tt.Frame()
			tt.Frame()
			pdfClick(t, tt, "批注 PDF")
			dragPDF(t, tt, 96, 100, 170, 26)
			pdfClick(t, tt, "添加文字")
			tt.Type("请确认日期")
			tt.Frame()
			dragPDF(t, tt, 112, 150, 155, 28)
			savePNG(t, filepath.Join(dir, "markup-"+opt.name+".png"), tt)
			pdfClick(t, tt, "保存批注")
			savePNG(t, filepath.Join(dir, "saved-"+opt.name+".png"), tt)
			pdfClick(t, tt, "编辑 PDF 页面")
			pdfClick(t, tt, "移动页")
			savePNG(t, filepath.Join(dir, "pages-"+opt.name+".png"), tt)
			pdfClick(t, tt, "执行")
			savePNG(t, filepath.Join(dir, "error-"+opt.name+".png"), tt)
		})
	}
}
