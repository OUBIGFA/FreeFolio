package app

// PDF edits use pdfcpu (internal/pdfedit). Extracting, splitting and merging
// create new files. Other edits check the source again before replacing it.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/pdfdoc"
	"github.com/OUBIGFA/FreeFolio/internal/pdfedit"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/egoist/mygo"
)

// The operations of the window, in its order.
const (
	pdfOpRotate   = "rotate"
	pdfOpRemove   = "remove"
	pdfOpExtract  = "extract"
	pdfOpSplit    = "split"
	pdfOpMerge    = "merge"
	pdfOpEncrypt  = "encrypt"
	pdfOpDecrypt  = "decrypt"
	pdfOpAnnotate = "annotate"
)

var pdfOps = []struct{ id, title string }{
	{pdfOpRotate, "旋转"},
	{pdfedit.MovePages, "移动页"},
	{pdfedit.ReversePages, "倒排"},
	{pdfedit.BlankBefore, "前插空白页"},
	{pdfedit.BlankAfter, "后插空白页"},
	{pdfOpRemove, "删除页"},
	{pdfOpExtract, "提取页"},
	{pdfOpSplit, "拆分"},
	{pdfOpMerge, "合并"},
	{pdfOpEncrypt, "加密"},
	{pdfOpDecrypt, "解密"},
}

// pdfPagesHost is what the PDF page tools need from the window.
type pdfPagesHost interface {
	isResidentDocument(d *document) bool
	residentDocument(id, rel string) *document
	windowOf(id, rel string) *docWindow
	notify(format string, args ...any)
	offerUndo(title, name string, undo func())
	openIn(sp *space.Space, rel string)
	openSystemFile(file string) bool
	refreshTree()
	replaceReferences(old, replacement *document)
	window() *mygo.Window
}

type pdfPagesState struct {
	host        pdfPagesHost
	open        bool
	popup       appFloatingState
	doc         *document
	op          string
	pages       string
	degrees     int
	span        string
	destination string
	password    string
	merge       []string // the other PDFs to merge, absolute paths
	busy        bool
	err         string
}

// pdfPagesResult is what an operation did, off the main thread.
type pdfPagesResult struct {
	err error
	// before is the file's content an in-place change replaced, for undo;
	// after its new stamp.
	before []byte
	after  string
	perm   os.FileMode
	mod    time.Time
	// created are the new files, absolute paths.
	created []string
}

func (pp *pdfPagesState) window(d *document) *mygo.Window {
	if w := pp.host.windowOf(d.space.ID, d.rel); w != nil {
		if win, ok := w.win.(*mygo.Window); ok {
			return win
		}
	}
	return pp.host.window()
}

// openPDFPages opens the window for d, a PDF.
func (pp *pdfPagesState) openPDFPages(d *document) {
	if !d.canOrganizePDF() || d.saving || pp.busy {
		return
	}
	*pp = pdfPagesState{host: pp.host, open: true, doc: d, op: pdfOpRotate, degrees: 90, span: "1", destination: "1"}
	if errors.Is(d.pdf.LoadErr, pdfdoc.ErrEncrypted) {
		pp.op = pdfOpDecrypt
	}
}

// pdfStampOf is the stamp readFile gives the PDF at full.
func pdfStampOf(full string) (string, os.FileInfo, error) {
	info, err := os.Stat(full)
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("pdf:%d:%d", info.ModTime().UnixNano(), info.Size()), info, nil
}

var errPDFChanged = errors.New("PDF 已在别处修改，请重新打开后再试")

// pdfEditError says what went wrong in the interface's language.
func pdfEditError(err error) string {
	switch {
	case errors.Is(err, pdfedit.ErrNoPages):
		return i18n.T("请填写要处理的页码")
	case errors.Is(err, pdfedit.ErrAllPages):
		return i18n.T("不能删除全部页面")
	case errors.Is(err, pdfedit.ErrTooLarge):
		return i18n.T("PDF 太大，无法编辑")
	case errors.Is(err, pdfedit.ErrDestination):
		return i18n.T("请填写移动后第一页的有效页码")
	case errors.Is(err, pdfedit.ErrReverse):
		return i18n.T("请至少选择两页进行倒排")
	case errors.Is(err, pdfedit.ErrUnchanged):
		return i18n.T("页面顺序相同，请更改目标页码")
	case errors.Is(err, pdfedit.ErrSigned):
		return i18n.T("此 PDF 已签名，请使用未签名的副本")
	case errors.Is(err, pdfedit.ErrGlyph):
		return i18n.T("本机字体缺少批注中的字符，请更换文字")
	case errors.Is(err, errPDFReadOnly):
		return i18n.T("PDF 文件只读，FreeFolio 不会修改它")
	case errors.Is(err, errPDFChanged):
		return i18n.T(errPDFChanged.Error())
	}
	return fmt.Sprintf(i18n.T("处理 PDF 失败；%v"), err)
}

// inPlace reports whether op changes the PDF itself.
func pdfInPlace(op string) bool {
	return op != pdfOpExtract && op != pdfOpSplit && op != pdfOpMerge
}

func pdfSelectsPages(op string) bool {
	switch op {
	case pdfOpRotate, pdfOpRemove, pdfOpExtract, pdfedit.MovePages, pdfedit.ReversePages, pdfedit.BlankBefore, pdfedit.BlankAfter:
		return true
	}
	return false
}

type pdfJob struct {
	full, title, op, sel, pw, stamp string
	deg, span, destination          int
	merge                           []string
	marks                           []pdfedit.Mark
}

// runPDFPages runs the window's operation, off the main thread when there
// is a window.
func (pp *pdfPagesState) runPDFPages() {
	s := pp
	d := s.doc
	if d == nil || s.busy || d.saving {
		return
	}
	if pdfInPlace(s.op) && (d.ed.ReadOnly || d.ed.Locked) {
		s.err = pdfEditError(errPDFReadOnly)
		return
	}
	if d.pdf.HasMarks() {
		s.err = i18n.T("请先保存或撤销批注")
		return
	}
	full, err := resolveFile(d.space, d.rel)
	if err != nil {
		s.err = pdfEditError(err)
		return
	}
	if (s.op == pdfOpEncrypt || s.op == pdfOpDecrypt) && len(s.password) == 0 {
		s.err = i18n.T("请填写密码")
		return
	}
	if s.op == pdfOpMerge && len(s.merge) == 0 {
		s.err = i18n.T("请先选择要合并的 PDF")
		return
	}
	span := 1
	if s.op == pdfOpSplit {
		span, err = strconv.Atoi(strings.TrimSpace(s.span))
		if err != nil || span < 1 {
			s.err = i18n.T("每份页数须为正整数")
			return
		}
	}
	job := pdfJob{full: full, title: d.title(), op: s.op, sel: s.pages, pw: s.password, stamp: d.diskText, deg: s.degrees, span: span, merge: append([]string(nil), s.merge...)}
	if s.op == pdfedit.MovePages {
		job.destination, err = strconv.Atoi(strings.TrimSpace(s.destination))
		if err != nil || job.destination < 1 {
			s.err = pdfEditError(pdfedit.ErrDestination)
			return
		}
	}
	s.busy, s.err = true, ""
	win := pp.window(d)
	if win == nil {
		pp.finishPDFPages(d, full, job.op, job.run())
		return
	}
	go func() {
		res := job.run()
		windowUpdate(win)(func() { pp.finishPDFPages(d, full, job.op, res) })
	}()
}

// run works only with the captured file and options, off the UI thread.
func (job pdfJob) run() (res pdfPagesResult) {
	full, title, op, pw, stamp := job.full, job.title, job.op, job.pw, job.stamp
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	now, info, err := pdfStampOf(full)
	if err == nil && now != stamp {
		err = errPDFChanged
	}
	if err != nil {
		return pdfPagesResult{err: err}
	}
	if info.Size() > pdfedit.MaxSize {
		return pdfPagesResult{err: pdfedit.ErrTooLarge}
	}
	perm := info.Mode().Perm()
	if pdfInPlace(op) && perm&0222 == 0 {
		return pdfPagesResult{err: errPDFReadOnly}
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return pdfPagesResult{err: err}
	}
	var pages []int
	if pdfSelectsPages(op) {
		count, err := pdfedit.PageCount(ctx, data, pw)
		if err == nil {
			pages, err = pdfedit.ParsePages(job.sel, count)
		}
		if err != nil {
			return pdfPagesResult{err: err}
		}
	}
	dir := filepath.Dir(full)
	var out []byte
	switch op {
	case pdfOpAnnotate:
		out, err = pdfedit.Annotate(ctx, data, job.marks)
	case pdfedit.MovePages, pdfedit.ReversePages, pdfedit.BlankBefore, pdfedit.BlankAfter:
		out, err = pdfedit.Arrange(ctx, data, pages, op, job.destination, pw)
	case pdfOpRotate:
		out, err = pdfedit.Rotate(ctx, data, pages, job.deg, pw)
	case pdfOpRemove:
		out, err = pdfedit.Remove(ctx, data, pages, pw)
	case pdfOpEncrypt:
		out, err = pdfedit.Encrypt(ctx, data, pw)
	case pdfOpDecrypt:
		out, err = pdfedit.Decrypt(ctx, data, pw)
	case pdfOpExtract:
		out, err = pdfedit.Extract(ctx, data, pages, pw)
		if err == nil {
			name := fmt.Sprintf(i18n.T("%s 节选"), title)
			var p string
			if p, err = createUniqueFile(dir, name, ".pdf", out); err == nil {
				res.created = append(res.created, p)
			}
		}
		res.err = err
		return res
	case pdfOpSplit:
		parts, err := pdfedit.Split(ctx, data, job.span, pw)
		for _, part := range parts {
			if err != nil {
				break
			}
			name := fmt.Sprintf(i18n.T("%s 第 %d-%d 页"), title, part.From, part.Thru)
			if part.From == part.Thru {
				name = fmt.Sprintf(i18n.T("%s 第 %d 页"), title, part.From)
			}
			var p string
			if p, err = createUniqueFile(dir, name, ".pdf", part.Data); err == nil {
				res.created = append(res.created, p)
			}
		}
		res.err = err
		return res
	case pdfOpMerge:
		docs := [][]byte{data}
		for _, m := range job.merge {
			b, err := os.ReadFile(m)
			if err != nil {
				return pdfPagesResult{err: err}
			}
			docs = append(docs, b)
		}
		out, err = pdfedit.Merge(ctx, docs)
		if err == nil {
			var p string
			if p, err = createUniqueFile(dir, fmt.Sprintf(i18n.T("%s 合并"), title), ".pdf", out); err == nil {
				res.created = append(res.created, p)
			}
		}
		res.err = err
		return res
	default:
		return pdfPagesResult{err: fmt.Errorf("unknown PDF operation %q", op)}
	}
	if err != nil {
		return pdfPagesResult{err: err}
	}
	// Check again right before writing: reading and pdfcpu took a while.
	if again, _, err := pdfStampOf(full); err != nil || again != stamp {
		return pdfPagesResult{err: errPDFChanged}
	}
	if err := fsutil.WriteFileAtomic(full, out, perm); err != nil {
		return pdfPagesResult{err: err}
	}
	// The replacement has committed even if the file disappears before stat.
	res.before, res.perm = data, perm
	res.after, info, res.err = pdfStampOf(full)
	if res.err == nil {
		res.mod = info.ModTime()
	}
	return res
}

// createUniqueFile writes data to a new file named base in dir, adding
// " 2", " 3"… when the name is taken; it never overwrites a file.
func createUniqueFile(dir, base, ext string, data []byte) (string, error) {
	base = strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(base)
	for i := 1; i < 1000; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s %d", base, i)
		}
		p := filepath.Join(dir, name+ext)
		err := fsutil.CreateFileAtomic(p, data, 0o644)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", fs.ErrExist
}

// finishPDFPages shows what the operation did, on the main thread.
func (pp *pdfPagesState) finishPDFPages(d *document, full, op string, res pdfPagesResult) {
	s := pp
	if s.doc == d {
		s.busy = false
	}
	if res.err != nil {
		if s.doc == d && s.open && res.before == nil {
			s.err = pdfEditError(res.err)
		} else {
			pp.host.notify("%s", pdfEditError(res.err))
		}
		if len(res.created) == 0 && res.before == nil {
			return
		}
	}
	if s.doc == d {
		s.open = false
		s.doc = nil
		s.password = ""
	}
	if pdfInPlace(op) {
		cur := pp.reopenPDF(d)
		if res.after != "" {
			pp.offerPDFUndo(cur, full, res)
		}
		return
	}
	pp.host.refreshTree()
	if len(res.created) == 1 && op != pdfOpSplit {
		if d.space.IsExternal() {
			pp.host.openSystemFile(res.created[0])
		} else {
			pp.host.openIn(d.space, path.Join(path.Dir(d.rel), filepath.Base(res.created[0])))
		}
	}
	pp.host.notify("已生成 %d 个 PDF 文件", len(res.created))
}

// reopenPDF reads d's file again into a new document in its place and
// returns it, or d when it is no longer open.
func (pp *pdfPagesState) reopenPDF(d *document) *document {
	if d == nil || !pp.host.isResidentDocument(d) {
		return d
	}
	text, err := readFile(d.space, d.rel)
	if err != nil {
		pp.host.notify("重新载入 %s 失败；%v", d.title(), err)
		return d
	}
	fresh := openPDFDocument(d.space, d.rel, text)
	fresh.pdf.RestoreReadingState(d.pdf, false)
	fresh.ed.Locked = d.ed.Locked
	fresh.ed.SetReadOnly(d.ed.ReadOnly)
	pp.host.replaceReferences(d, fresh)
	return fresh
}

// chooseMergePDFs asks for the PDFs to merge after the open one.
func (pp *pdfPagesState) chooseMergePDFs() {
	win, d := pp.window(pp.doc), pp.doc
	if win == nil {
		return
	}
	go func() {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: i18n.T("选择要合并的 PDF"), Multiple: true,
			Filters: []mygo.FileFilter{{Name: "PDF", Extensions: []string{"pdf"}}}})
		if err != nil || len(files) == 0 {
			return
		}
		windowUpdate(win)(func() {
			if pp.doc == d {
				pp.merge = append(pp.merge, files...)
			}
		})
	}()
}

// pdfPagesView is the window.
func (pp *pdfPagesState) pdfPagesView(c *ui.Context) {
	s := pp
	if !s.open {
		return
	}
	t := c.Theme()
	width, height := c.Size()
	styledFloatingModal(c, "pdf-pages", &s.open, &s.popup, func(drag func(string, func()), pin func(string)) {
		ui.Column(c.Key("pdf-pages-body")).Width(min(476, width-64)).MaxHeight(height - 64).Gap(16).Children(func() {
			modalHeader(c, "pdf-pages-head", nil, i18n.T("编辑 PDF 页面"), drag, pin, nil, func() { s.open = false })
			ui.Scroll(c.Key("pdf-pages-options")).MaxHeight(max(112, height-168)).MinHeight(0).Shrink(1).Children(func() {
				ui.Column(c.Key("fields")).Gap(12).PaddingEnd(scrollbarGutter).Children(func() {
					if s.doc != nil {
						ui.Text(c, s.doc.title()).FontSize(12).TextColor(t.TextMuted).SingleLine().MinWidth(0)
					}
					ui.Row(c.Key("pdf-ops")).Gap(4).Wrap().Children(func() {
						for _, op := range pdfOps {
							b := pdfChoice(c, "pdf-op-"+op.id, i18n.T(op.title), s.op == op.id).Disabled(s.busy)
							if b.Clicked() && !s.busy {
								s.op, s.err = op.id, ""
								if s.pages == "" && (s.op == pdfedit.BlankBefore || s.op == pdfedit.BlankAfter || s.op == pdfedit.MovePages) {
									s.pages = strconv.Itoa(s.doc.pdf.CurrentPage + 1)
								}
							}
						}
					})
					note := i18n.T("另存为新文件，原文件保持不变")
					if pdfInPlace(s.op) {
						note = i18n.T("直接修改原文件，完成后可撤销")
					}
					ui.Text(c, note).FontSize(12).TextColor(t.TextMuted)
					if pdfSelectsPages(s.op) {
						s.pdfSelection(c)
					}
					switch s.op {
					case pdfedit.MovePages:
						ui.Row(c.Key("pdf-destination")).Gap(8).AlignItems(ui.Center).Children(func() {
							label := i18n.T("移动后从第几页开始")
							ui.Text(c, label).FontSize(13)
							chrome.TextInput(c.Key("pdf-move-to"), &s.destination).Label(label).Width(80)
						})
					case pdfedit.ReversePages:
						ui.Text(c, i18n.T("仅在所选页的位置上倒排")).FontSize(12).TextColor(t.TextMuted)
					case pdfOpSplit:
						chrome.TextInput(c.Key("pdf-pages-span"), &s.span).Placeholder(i18n.T("每份页数")).Label(i18n.T("每份页数"))
					case pdfOpMerge:
						label := i18n.T("选择要合并的 PDF")
						if n := len(s.merge); n > 0 {
							label = fmt.Sprintf(i18n.T("已选 %d 个 PDF，继续添加"), n)
						}
						if chrome.Button(c.Key("pdf-merge-pick"), label).Clicked() {
							pp.chooseMergePDFs()
						}
						for i, m := range s.merge {
							ui.Text(c.Key(fmt.Sprintf("pdf-merge-%d", i)), filepath.Base(m)).FontSize(12).TextColor(t.TextMuted).SingleLine().MinWidth(0)
						}
					}
					if s.op == pdfOpRotate {
						ui.Row(c.Key("pdf-degrees")).Gap(4).Wrap().Children(func() {
							for _, deg := range []int{90, 180, 270} {
								label := fmt.Sprintf(i18n.T("顺时针 %d°"), deg)
								b := pdfChoice(c, fmt.Sprintf("pdf-deg-%d", deg), label, s.degrees == deg).Disabled(s.busy)
								if b.Clicked() {
									s.degrees = deg
								}
							}
						})
					}
					if s.op != pdfOpMerge {
						label := i18n.T("密码（文件已加密时填写）")
						switch s.op {
						case pdfOpEncrypt:
							label = i18n.T("新密码")
						case pdfOpDecrypt:
							label = i18n.T("当前密码")
						}
						chrome.TextInput(c.Key("pdf-pages-password"), &s.password).Password().Placeholder(label).Label(label)
					}
				})
			})
			if s.err != "" {
				modalBanner(c, "pdf-pages-error", s.err, "danger", nil)
			}
			ui.Row(c).Gap(12).Justify(ui.End).Children(func() {
				if chrome.Button(c.Key("pdf-pages-cancel"), i18n.T("取消")).Disabled(s.busy).Clicked() {
					s.open = false
				}
				go_ := i18n.T("执行")
				if s.busy {
					go_ = i18n.T("正在处理")
				}
				if chrome.PrimaryButton(c.Key("pdf-pages-go"), go_).Disabled(s.busy).Clicked() {
					pp.runPDFPages()
				}
			})
		})
	})
	if !s.open && !s.busy {
		s.doc = nil
		s.password = ""
	}
}

func pdfChoice(c *ui.Context, key, label string, selected bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(28).PaddingX(12).Radius(6).Center().Cursor(ui.CursorPointer).Label(label)
	fg := t.Text
	if selected {
		b.Background(t.Accent.Alpha(.14))
		fg = t.Accent
	} else if b.Hovered() {
		b.Background(glass(t))
	}
	b.Children(func() {
		text := ui.Text(c, label).FontSize(13).TextColor(fg).NoWrap()
		if selected {
			text.FontWeight(600)
		}
	})
	return b
}

func (s *pdfPagesState) pdfSelection(c *ui.Context) {
	ui.Row(c.Key("pdf-selection")).AlignItems(ui.Center).Gap(8).Children(func() {
		chrome.TextInput(c.Key("pdf-pages-sel"), &s.pages).Placeholder(i18n.T("页码，如 1-3, 5；留空为全部")).Label(i18n.T("页码")).Grow(1).MinWidth(0)
		if s.doc.pdf.PageCount() > 0 && chrome.Button(c.Key("pdf-current"), i18n.T("当前页")).Clicked() {
			s.pages = strconv.Itoa(s.doc.pdf.CurrentPage + 1)
			s.err = ""
		}
	})
}
