package app

import (
	"errors"

	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/pdfdoc"
)

func (d *document) canMarkPDF() bool {
	return d.isPDF() && d.pdf.PageCount() > 0 && !d.ed.ReadOnly && !d.ed.Locked && d.loadErr == nil
}

type pdfMarkResult struct {
	pdfPagesResult
	full  string
	doc   *pdfdoc.Document
	tools *pdfPagesState
}

func (pp *pdfPagesState) saveMarks(d *document) {
	if pp.busy || d.saving || !d.pdf.HasMarks() {
		return
	}
	var post func(func())
	if win := pp.window(d); win != nil {
		post = windowUpdate(win)
	}
	if err := d.savePDFMarks(post, pp); err != nil {
		pp.host.notify("%s", pdfEditError(err))
	}
}

// Use the regular save channel so navigation, file watching and shutdown can
// wait for an explicit save without submitting the same batch again.
func (d *document) savePDFMarks(post func(func()), pp *pdfPagesState) error {
	if !d.canMarkPDF() {
		return errPDFReadOnly
	}
	full, err := resolveFile(d.space, d.rel)
	if err != nil {
		d.saveErr = err
		return err
	}
	job := pdfJob{full: full, op: pdfOpAnnotate, stamp: d.diskText, marks: d.pdf.PendingMarks()}
	d.saveErr = nil
	save := func() *pdfMarkResult {
		result := &pdfMarkResult{pdfPagesResult: job.run(), full: full, tools: pp}
		if result.err == nil {
			result.doc, result.err = pdfdoc.Open(full)
		}
		return result
	}
	if post == nil {
		result := save()
		d.finishPDFMarks(result)
		return result.err
	}
	ch := make(chan asyncSaveResult, 1)
	d.saving, d.saveDone = true, ch
	go func() {
		ch <- asyncSaveResult{pdf: save()}
		post(d.pollAsyncSave)
	}()
	return nil
}

func (d *document) finishPDFMarks(result *pdfMarkResult) {
	if result.err != nil && result.before == nil {
		d.saveErr = result.err
		if errors.Is(result.err, errPDFChanged) {
			d.conflict = true
			d.diskNow, _ = readFile(d.space, d.rel)
		}
		if result.tools != nil && !d.pdf.Annotating() {
			result.tools.host.notify("%s", pdfEditError(result.err))
		}
		return
	}
	// A readback failure after atomic replacement must not resubmit the batch.
	if d.closed.Load() {
		result.doc.Close()
		return
	}
	old := d.pdf
	d.pdf = editor.NewPDFViewer(result.doc, result.err)
	d.pdf.RestoreReadingState(old, false)
	old.Close()
	d.diskText, d.saveErr = result.after, nil
	d.conflict, d.missing, d.diskNow = false, false, ""
	d.savedWrites++
	d.savedMod = result.mod
	d.justSaved = true
	if result.tools != nil && result.after != "" {
		result.tools.offerPDFUndo(d, result.full, result.pdfPagesResult)
	}
}

func (pp *pdfPagesState) offerPDFUndo(d *document, full string, res pdfPagesResult) {
	title := i18n.T("已修改 PDF")
	sp, rel := d.space, d.rel
	undo := func() {
		cur := pp.host.residentDocument(sp.ID, rel)
		if cur != nil && (cur.ed.ReadOnly || cur.ed.Locked) {
			pp.host.notify("%s", pdfEditError(errPDFReadOnly))
			return
		}
		path, err := resolveFile(sp, rel)
		if err != nil || path != full || pp.busy || cur != nil && (cur.saving || cur.dirty()) {
			pp.host.notify("PDF 在修改后又有变化，没有撤销")
			return
		}
		if now, _, err := pdfStampOf(full); err != nil || now != res.after {
			pp.host.notify("PDF 在修改后又有变化，没有撤销")
			return
		}
		if err := fsutil.WriteFileAtomic(full, res.before, res.perm); err != nil {
			pp.host.notify("撤销失败；%v", err)
			return
		}
		pp.reopenPDF(cur)
	}
	if w := pp.host.windowOf(sp.ID, rel); w != nil {
		w.undos = append(w.undos, fileUndoToast(title, rel, undo))
		return
	}
	pp.host.offerUndo(title, rel, undo)
}
