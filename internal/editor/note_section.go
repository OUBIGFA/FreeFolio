package editor

import (
	"fmt"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/wiki"
)

const (
	noteSectionHeaderHeight = 36
	noteSectionRevealWidth  = 104
)

type NoteSection struct {
	Document *document.Document
	Revision uint64
	Key      string
	Options  Options
}

// InvalidateSections schedules a layout after a background source read.
func (e *Editor) InvalidateSections() { e.ready = false }

// promoteSection turns only a complete standalone reference into a read-only
// card. It runs after a deliberate completion or Enter, never during IME preedit.
func (e *Editor) promoteSection() bool {
	if e.ReadOnly || e.Composing() {
		return false
	}
	leaf := e.Engine.LeafAt(e.Caret)
	if leaf.Block.Kind != "paragraph" {
		return false
	}
	raw := strings.TrimSpace(leaf.Block.Text())
	refs := wiki.Embeds(raw)
	if len(refs) != 1 || refs[0].Start != 0 || refs[0].End != len(raw) {
		return false
	}
	ref := refs[0]
	e.Engine.Edit(func() {
		leaf.Block.Kind = "image"
		leaf.Block.URL = ref.Target + "#" + ref.Heading
		leaf.Block.Runs = []document.Run{{Text: ref.Label}}
		e.Engine.Insert(document.NewBlock("paragraph", ""))
	})
	e.sync()
	e.ready = false
	e.RequestFocus = true
	return true
}

type noteSectionCache struct {
	ref      string
	layout   string
	revision uint64
	key      string
	err      string
	editor   *Editor
	options  Options
}

func isNoteSectionEmbed(block *document.Block) bool {
	if block == nil || block.Kind != "image" {
		return false
	}
	_, _, ok := wiki.ParseSectionRef(block.URL)
	return ok
}

func (e *Editor) noteSectionsStale() bool {
	if e.loadNoteSection == nil {
		return len(e.noteSections) > 0
	}
	for _, cached := range e.noteSections {
		section, err := e.loadNoteSection(cached.ref)
		message := e.noteSectionState(cached.ref, &section, err)
		if cached.revision != section.Revision || cached.key != section.Key || cached.err != message {
			return true
		}
		if child := cached.editor; child != nil {
			for _, resource := range child.images {
				if resource.Loading {
					child.ready = false
					return true
				}
			}
			if !child.ready || child.noteSectionsStale() {
				return true
			}
		}
	}
	return false
}

func (e *Editor) noteSectionState(ref string, section *NoteSection, err error) string {
	if section.Key == "" {
		section.Key = ref
	}
	if len(e.noteAncestors) >= 8 || e.noteAncestors[section.Key] {
		return i18n.T("章节引用循环或层数过深")
	}
	if err != nil {
		return err.Error()
	}
	if section.Document == nil {
		return i18n.T("无法读取引用章节")
	}
	return ""
}

func (e *Editor) layoutNoteSection(r *row, options Options, gap float32) float32 {
	ref := r.leaf.Block.URL
	if e.noteSections == nil {
		e.noteSections = map[string]*noteSectionCache{}
	}
	var section NoteSection
	var loadErr error
	if e.loadNoteSection != nil {
		section, loadErr = e.loadNoteSection(ref)
	}
	message := e.noteSectionState(ref, &section, loadErr)
	layout := fmt.Sprintf("%.3f/%.3f/%.3f/%.3f/%s", r.rect.W, options.FontSize, options.LineHeight, options.Zoom, options.FontFamily)
	cacheKey := ref + "\x00" + layout
	cached := e.noteSections[cacheKey]
	if cached == nil || cached.revision != section.Revision || cached.key != section.Key || cached.err != message {
		if cached != nil && cached.editor != nil {
			cached.editor.ClearImages()
		}
		cached = &noteSectionCache{ref: ref, layout: layout, revision: section.Revision, key: section.Key, err: message}
		if message == "" {
			cached.editor = FromOwnedDocument(section.Document.Clone())
			cached.editor.SetReadOnly(true)
			cached.editor.printing = true
			cached.editor.hideFrontmatter = true
			cached.editor.noteAncestors = map[string]bool{section.Key: true}
			for key := range e.noteAncestors {
				cached.editor.noteAncestors[key] = true
			}
		}
		e.noteSections[cacheKey] = cached
	}
	r.noteSection = cached
	r.noteSectionKey = cacheKey
	height := float32(88)
	if child := cached.editor; child != nil {
		childOptions := section.Options
		childOptions.Width = r.rect.W
		childOptions.Theme, childOptions.Page = options.Theme, options.Page
		childOptions.FontSize, childOptions.LineHeight, childOptions.FontFamily, childOptions.Zoom = options.FontSize, options.LineHeight, options.FontFamily, options.Zoom
		childOptions.FullWidth, childOptions.HideFrontmatter, childOptions.CompactMargins = true, true, true
		child.loadNoteSection = childOptions.LoadNoteSection
		child.loadDatabase, child.databaseSnapshot = childOptions.LoadDatabase, childOptions.DatabaseSnapshot
		child.boardHostOptions = childOptions.BoardOptions
		child.boardHostOptions.ReadOnly = true
		// The card is laid out and painted here, never by View, which is where
		// an editor takes its page colors: without the host's, list markers,
		// checkboxes and the other page-colored marks drew transparent.
		child.page = e.page
		child.layout(childOptions)
		child.viewport = child.contentEnd
		cached.options = childOptions
		height = noteSectionHeaderHeight + child.contentEnd + 12
	}
	r.rect.H = height + gap
	return r.rect.H
}

func (e *Editor) paintNoteSection(painter *ui.Painter, bounds ui.Rect, r row, theme *ui.Theme) bool {
	if r.noteSection == nil {
		return false
	}
	box := r.rect
	deltaX, deltaY := e.visualOffset(r)
	box.X += bounds.X + deltaX
	box.Y += bounds.Y + deltaY
	box.H -= 8 * e.zoomFactor()
	painter.Fill(box, theme.Background, 8)
	painter.Clip(box, 8, func() {
		if e.page.CodeFill.A > 0 {
			painter.Fill(ui.Rect{X: box.X, Y: box.Y, W: box.W, H: noteSectionHeaderHeight}, e.page.CodeFill, 0)
		}
		headerBottom := box.Y + noteSectionHeaderHeight
		painter.Line(box.X, headerBottom-0.5, box.X+box.W, headerBottom-0.5, 1, e.page.CodeBorder)
		width := e.noteSectionSourceWidth(box.W)
		label := ui.ShapeSingleLine(noteSectionTitle(r.leaf.Block), ui.Font{Family: chrome.DefaultUIFont(), Size: 12}, max(1, width-24))
		_, lh := label.Size()
		painter.TextLayout(label, box.X+12, box.Y+(noteSectionHeaderHeight-lh)/2, theme.TextMuted)
		if r.noteSection.err != "" {
			errColor := theme.Danger
			if r.noteSection.err == i18n.T("正在读取引用章节") {
				errColor = theme.TextMuted
			}
			message := ui.ShapeText(r.noteSection.err, ui.Font{Family: "system-ui", Size: 13}, max(20, box.W-24))
			painter.TextLayout(message, box.X+12, headerBottom+10, errColor)
		} else if child := r.noteSection.editor; child != nil {
			contentTop := r.rect.Y + deltaY + noteSectionHeaderHeight
			child.Scroll.Y = min(child.contentEnd, max(0, e.Scroll.Y-contentTop))
			child.viewport = max(0, min(child.contentEnd, e.Scroll.Y+e.viewport-contentTop)-child.Scroll.Y)
			child.paint(painter, ui.Rect{X: box.X, Y: headerBottom, W: box.W, H: child.contentEnd}, theme, false)
		}
	})
	painter.Stroke(box, e.page.CodeBorder, 8, 1)
	return true
}

// noteSectionTitle heads a section card: the label written after "|" in
// ![[note#heading|label]], else the reference itself.
func noteSectionTitle(block *document.Block) string {
	if label := strings.TrimSpace(block.Text()); label != "" {
		return label
	}
	return block.URL
}

func (e *Editor) pruneNoteSections() {
	if len(e.noteSections) == 0 {
		return
	}
	used := make(map[string]bool, len(e.noteSectionRows))
	for _, index := range e.noteSectionRows {
		used[e.rows[index].noteSectionKey] = true
	}
	for key, cached := range e.noteSections {
		if !used[key] {
			if cached.editor != nil {
				cached.editor.ClearImages()
			}
			delete(e.noteSections, key)
		}
	}
}

func (e *Editor) noteSectionSourceWidth(width float32) float32 {
	// Leave space for the source name, its ellipsis and both insets.
	source := width - noteSectionRevealWidth - 10
	if e.openNoteSection != nil && e.revealSection != nil && source >= 64 {
		return source
	}
	return width
}

func (e *Editor) noteSectionControls(context *ui.Context) {
	if e.openNoteSection == nil {
		return
	}
	for _, index := range e.noteSectionRows {
		r := e.indexedRow(index)
		ref := r.leaf.Block.URL
		box := r.rect
		box.Y += e.ownerVisualDY(r.leaf.Owner)
		width := e.noteSectionSourceWidth(box.W)
		button := ui.ButtonBase(context.Key("note-source:"+r.leaf.Block.ID)).Absolute().Left(box.X).Top(box.Y).Size(width, noteSectionHeaderHeight).
			Label(i18n.T("打开引用章节") + " " + ref).Tooltip(i18n.T("打开源文档并定位章节")).Cursor(ui.CursorPointer)
		if button.Clicked() {
			e.openNoteSection(ref)
		}
		if width < box.W {
			reveal := ui.ButtonBase(context.Key("note-reveal:"+r.leaf.Block.ID)).Absolute().Left(box.X+box.W-noteSectionRevealWidth-6).Top(box.Y+5).Size(noteSectionRevealWidth, 26).Radius(8).
				AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorPointer).Label(i18n.T("在文件夹中显示"))
			if reveal.Hovered() {
				reveal.Background(e.page.Hover)
			}
			reveal.Children(func() {
				ui.Text(context, i18n.T("在文件夹中显示")).FontSize(12).TextColor(context.Theme().TextMuted).SingleLine()
			})
			if reveal.Clicked() {
				e.revealSection(ref)
			}
		}
	}
}
