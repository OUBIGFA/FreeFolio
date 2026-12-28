package app

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo"
)

// attachmentFeature owns linked files, image downloads and the user's choice of storage.
type attachmentFeature struct{ host attachmentHost }

// Open familiar document and media types via their registered viewer. Unknown
// formats, executables and shortcuts are located in the file manager instead.
func openLinkedFile(file string, reveal func(string)) {
	if reveal != nil {
		reveal(file)
		return
	}
	switch strings.ToLower(filepath.Ext(file)) {
	case ".txt", ".csv", ".tsv", ".rtf", ".docx", ".xlsx", ".pptx", ".odt", ".ods", ".odp", ".epub", ".zip", ".7z", ".rar",
		".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".tif", ".tiff", ".mp3", ".wav", ".aac", ".m4a", ".flac", ".ogg", ".mp4", ".mov", ".mkv", ".webm":
		mygo.Shell.OpenPath(file)
	default:
		mygo.Shell.ShowItemInFolder(file)
	}
}

type attachmentHost interface {
	activeDocument() *document
	residentDocument(id, rel string) *document
	window() *mygo.Window
	filePicker() func(func([]string))
	preferences() *prefs.Prefs
	savePrefs()
	withDocument(*document, func())
	placeImages([]*model.Block, int)
	insertImages([]string, int)
	persistAttachmentLocations(*space.Space) error
	attachmentLocationChanged(*space.Space)
	setAttachmentsFolder(*space.Space, string)
	notify(string, ...any)
	backgroundResult(func() func())
	webPictureBytes(string) ([]byte, string, error)
	markSelfWrite(string)
}

// Relative Markdown URLs travel with a folder. A different Windows drive needs a file URI.
func attachmentReference(doc, file string) string {
	p, err := filepath.Rel(filepath.Dir(doc), file)
	if err != nil {
		p = filepath.ToSlash(file)
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		return (&url.URL{Scheme: "file", Path: p}).String()
	}
	parts := strings.Split(filepath.ToSlash(p), "/")
	for i, s := range parts {
		parts[i] = strings.NewReplacer("(", "%28", ")", "%29").Replace(url.PathEscape(s))
	}
	return strings.Join(parts, "/")
}

func selectedFileURL(sp *space.Space, raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || u.Host != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", os.ErrPermission
	}
	p := u.Path
	if len(p) > 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	p = filepath.FromSlash(p)
	if !filepath.IsAbs(p) || !knownAttachment(sp, p) {
		return "", os.ErrPermission
	}
	return filepath.Clean(p), nil
}

// Selected attachment links follow notes, while ordinary note links retain their own rules.
func collectOriginalLinks(doc *model.Document, sp *space.Space, rel string, urls map[string]string) {
	if len(sp.OriginalFiles) == 0 && sp.SharedAttachments == "" {
		return
	}
	doc.MapFileLinks(func(raw string) string {
		if full, err := resolveSpaceImage(sp, rel, raw); err == nil && knownAttachment(sp, full) {
			urls[raw] = raw
		}
		return raw
	})
}

func knownAttachment(sp *space.Space, p string) bool {
	if sp == nil {
		return false
	}
	for _, file := range sp.OriginalFiles {
		if rel, err := filepath.Rel(file, p); err == nil && rel == "." {
			return canonicalPath(p) == file
		}
	}
	withinSelectedDir := func(dir string) bool {
		if dir == "" {
			return false
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			return false
		}
		_, err = vault.Resolve(dir, filepath.ToSlash(rel))
		return err == nil && checkSharedDirectory(dir) == nil
	}
	if withinSelectedDir(sp.SharedAttachments) {
		return true
	}
	for _, dir := range sp.AttachmentReadRoots {
		if withinSelectedDir(dir) {
			return true
		}
	}
	return false
}

func checkSharedDirectory(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(dir) || !info.IsDir() || canonicalPath(dir) != dir {
		return fmt.Errorf("%w: %s", os.ErrInvalid, dir)
	}
	return nil
}

func (a *attachmentFeature) setSharedAttachmentDirectory(sp *space.Space, dir string) {
	if sp == nil || dir == "" {
		return
	}
	dir = canonicalPath(dir)
	if err := checkSharedDirectory(dir); err != nil {
		a.host.notify("设置附件位置失败，%v", err)
		return
	}
	if !sp.IsExternal() {
		if r, err := filepath.Rel(canonicalPath(sp.Root), dir); err == nil && filepath.IsLocal(r) {
			a.host.setAttachmentsFolder(sp, dir)
			return
		}
	}
	a.setAttachmentLocation(sp, dir, false)
}

func (a *attachmentFeature) setAttachmentLocation(sp *space.Space, shared string, beside bool) {
	oldPerDoc := sp.PerDocAssets
	sp.PerDocAssets = false
	old, oldShared, oldBeside := sp.AttachmentsDir, sp.SharedAttachments, sp.BesideNote
	oldRoots := sp.AttachmentReadRoots
	if shared != "" && !slices.Contains(oldRoots, shared) {
		sp.AttachmentReadRoots = append(slices.Clone(oldRoots), shared)
	}
	sp.AttachmentsDir, sp.SharedAttachments, sp.BesideNote = "", shared, beside
	if err := a.host.persistAttachmentLocations(sp); err != nil {
		sp.PerDocAssets = oldPerDoc
		sp.AttachmentsDir, sp.SharedAttachments, sp.BesideNote = old, oldShared, oldBeside
		sp.AttachmentReadRoots = oldRoots
		a.host.notify("设置附件位置失败，%v", err)
		return
	}
	a.host.attachmentLocationChanged(sp)
}

func (a *attachmentFeature) chooseSharedDirectory(sp *space.Space) {
	win := a.host.window()
	if win == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: i18n.T("选择共享附件目录"), Directory: true, CreateDirectories: true})
		if err == nil && len(paths) > 0 {
			windowUpdate(win)(func() { a.setSharedAttachmentDirectory(sp, paths[0]) })
		}
	}()
}

func acceptsAttachments(d *document) bool {
	return d != nil && d.ed != nil && d.loadErr == nil && !d.ed.ReadOnly && !d.source && (vault.IsMarkdown(d.rel) || d.isArcmd()) && !d.isDatabase() && !d.isWhiteboard()
}

func (a *attachmentFeature) pickFiles(d *document, copyFiles bool) {
	title := i18n.T("引用原位置的文件")
	if copyFiles {
		title = i18n.T("插入附件")
	}
	if !acceptsAttachments(d) {
		return
	}
	done := func(paths []string) {
		if a.host.activeDocument() == d || a.host.residentDocument(d.space.ID, d.rel) == d {
			a.host.withDocument(d, func() {
				if copyFiles {
					a.host.insertImages(paths, -1)
				} else {
					a.insertOriginalFiles(d, paths, -1)
				}
			})
		}
	}
	if a.host.filePicker() != nil {
		a.host.filePicker()(done)
		return
	}
	win := a.host.window()
	if win == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: title, Multiple: true})
		if err == nil && len(paths) > 0 {
			windowUpdate(win)(func() { done(paths) })
		}
	}()
}

func (a *attachmentFeature) insertOriginalFiles(d *document, paths []string, at int) {
	if !acceptsAttachments(d) {
		return
	}
	docFile, err := resolveFile(d.space, d.rel)
	if err != nil {
		a.host.notify("引用文件失败，%v", err)
		return
	}
	files := slices.Clone(d.space.OriginalFiles)
	var blocks []*model.Block
	for _, file := range paths {
		info, err := os.Stat(file)
		if err != nil || !info.Mode().IsRegular() {
			a.host.notify("无法引用此文件：%s", file)
			continue
		}
		file = canonicalPath(file)
		ref := attachmentReference(docFile, file)
		name := filepath.Base(file)
		if isImage(file) || strings.EqualFold(filepath.Ext(file), ".svg") {
			blocks = append(blocks, imageBlock(name, ref))
		} else {
			b := model.NewBlock("paragraph", name)
			b.Runs[0].Style.Link = ref
			blocks = append(blocks, b)
		}
		if !slices.Contains(files, file) {
			files = append(files, file)
		}
	}
	if len(blocks) == 0 {
		return
	}
	if len(files) != len(d.space.OriginalFiles) {
		old := d.space.OriginalFiles
		d.space.OriginalFiles = files
		if err := a.host.persistAttachmentLocations(d.space); err != nil {
			d.space.OriginalFiles = old
			a.host.notify("引用文件失败，%v", err)
			return
		}
	}
	a.host.placeImages(blocks, at)
}

func (a *attachmentFeature) attachmentCommands(m *ui.Menu, d *document) {
	if !acceptsAttachments(d) {
		return
	}
	if m.Item(i18n.T("插入附件")).Chosen() {
		a.pickFiles(d, true)
	}
	if m.Item(i18n.T("引用原位置的文件")).Chosen() {
		a.pickFiles(d, false)
	}
	if m.Item(i18n.T("拖入时引用原文件")).Checked(a.host.preferences().Files.LinkOnDrop).Chosen() {
		a.host.preferences().Files.LinkOnDrop = !a.host.preferences().Files.LinkOnDrop
		a.host.savePrefs()
	}
	if m.Item(i18n.T("保存网络图片到本地")).Disabled(d.localizingImages).Chosen() {
		a.localizeRemotePictures(d)
	}
}

func (a *attachmentFeature) attachmentLocationsMenu(sub *ui.Menu, sp *space.Space) {
	if sub.Item(i18n.T("使用笔记同名附件目录")).Radio(sp.PerDocAssets).Chosen() {
		old := *sp
		sp.PerDocAssets = true
		sp.BesideNote = false
		sp.SharedAttachments = ""
		sp.AttachmentsDir = ""
		if err := a.host.persistAttachmentLocations(sp); err != nil {
			*sp = old
			a.host.notify("设置附件位置失败，%v", err)
		} else {
			a.host.attachmentLocationChanged(sp)
		}
	}
	if sub.Item(i18n.T("与笔记放在同一目录")).Radio(sp.BesideNote).Chosen() {
		a.setAttachmentLocation(sp, "", true)
	}
	if sub.Item(i18n.T("选择共享附件目录")).Radio(sp.SharedAttachments != "").Subtitle(sp.SharedAttachments).Chosen() {
		a.chooseSharedDirectory(sp)
	}
}
