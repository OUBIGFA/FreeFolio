package app

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/pinyin"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// Resting the pointer on a closed folder previews what it holds, as Arc's
// folder preview does (Cra's FolderPreview, MIT, measured on Arc 1.171): a
// dark card right of the sidebar lists every document in it, nested
// folders included, most recently changed first with how long ago, under
// a "搜索…" field that already has the keys; ↑↓ and ↩ pick one, Escape,
// leaving or a click elsewhere closes it. Resting on a document shows the
// same card with a thumbnail of the document, drawn by the editor small.

// Measured on Arc 1.171 (Cra's FolderPreviewMetrics).
const (
	previewW          = 240
	previewMaxH       = 320
	previewCorner     = 12
	previewSearchH    = 48
	previewListInset  = 4
	previewRowPitch   = 44
	previewRowFill    = 40
	previewRowCorner  = 8
	previewSideInset  = 4
	previewIconCenter = 20
	previewTextX      = 36
	previewGap        = 4
	previewWindowGap  = 16
	previewStartScale = 0.85
	// previewThumbW is the width the editor lays a thumbnail out at; the
	// thumbnail is the card's width less its margins.
	previewThumbW = 520
	previewThumbH = 150
)

// The row turns hovered, 0.45 s later the preview fades in over 90 ms,
// growing from 0.85 at the middle of its left edge; it fades out over 80 ms
// once the pointer is elsewhere, crossing to it allowed 60 ms.
const (
	previewOpenDelay  = 450 * time.Millisecond
	previewFadeIn     = 90 * time.Millisecond
	previewFadeOut    = 80 * time.Millisecond
	previewCloseGrace = 60 * time.Millisecond
)

// The kinds of preview.
const (
	previewFolder = iota + 1
	previewDoc
)

// previewTarget is a row the pointer rests on: a folder or a document of a
// space, and where its row was.
type previewTarget struct {
	kind   int
	space  *space.Space
	rel    string
	anchor ui.Rect
}

func (t previewTarget) same(o previewTarget) bool {
	return t.kind == o.kind && t.space == o.space && t.rel == o.rel
}

// previewItem is a document of a folder's preview.
type previewItem struct {
	rel, title string
	changed    time.Time
}

// preview is the preview's state across frames.
type preview struct {
	// hover is the row under the pointer this frame, gathered as the rows
	// are built; resting is the one it has rested on since restingSince.
	hover        *previewTarget
	resting      *previewTarget
	restingSince time.Time
	// shown is the preview open, or fading out until closingAt.
	shown     *previewTarget
	frames    int
	closing   bool
	closingAt time.Time
	leftAt    time.Time
	// The folder's documents, the search and the row picked; extended
	// once typed or arrowed in, when only Escape, a pick or a click
	// elsewhere closes it.
	items         []previewItem
	filteredQuery string
	filtered      []previewItem
	filteredValid bool
	query         string
	selected      int
	reveal        bool
	list          ui.ListState
	listScroll    ui.ScrollState
	extended      bool
	cardHovered   bool
	cardRect      ui.Rect
	// thumbs are the documents the thumbnails draw, by space and path,
	// with the time their file was changed, bounded in LRU order.
	thumbs     map[string]thumb
	thumbOrder []string
	thumbDoc   *document
	thumbMod   time.Time
	// refocus gives the editor the keys back once the search field had
	// them.
	refocus bool
	// col are the card's colors this frame, in the space's look.
	col previewLook
	// path keeps where the document previewed is, which the card asks in
	// every frame for the time the file changed.
	path keptPath
	// pointer is the sidebar row under the pointer this frame, expanded
	// folders included; suppress is a row just clicked, which shows no
	// preview until the pointer leaves it.
	pointer, suppress place
}

type thumb struct {
	doc     *document
	changed time.Time
}

// hoverRow tells the preview the pointer is over a row this frame.
func (a *App) hoverRow(kind int, sp *space.Space, rel string, anchor ui.Rect) {
	a.preview.hover = &previewTarget{kind: kind, space: sp, rel: rel, anchor: anchor}
}

// previewView settles the preview after the frame's rows reported the
// pointer, and draws it.
func (a *App) previewView(c *ui.Context) {
	p := &a.preview
	now := c.Now()
	hover := p.hover
	p.hover = nil
	pointer := p.pointer
	p.pointer = place{}
	if a.listDragging || a.carrying != nil || a.dragSettle.active || a.listDrop != nil || a.favDrop != nil || a.renaming != "" || a.spaceForm.open || a.sidebarMenuOpen || a.sidebarMenuOpenPrev {
		hover = nil
		if a.sidebarMenuOpen {
			a.dismissPreview()
		}
	}
	if p.suppress != (place{}) {
		if pointer != p.suppress {
			p.suppress = place{}
		} else if hover != nil && hover.space != nil && hover.space.ID == p.suppress.space && hover.rel == p.suppress.rel {
			hover = nil
		}
	}
	// The pointer resting: a new row starts the wait, the same row ends it.
	switch {
	case hover == nil:
		p.resting = nil
	case p.resting == nil || !p.resting.same(*hover):
		p.resting, p.restingSince = hover, now
	default:
		p.resting.anchor = hover.anchor
	}
	open := p.shown != nil && !p.closing
	overPanel := open && (a.overPreview(c) || p.cardHovered)
	switch {
	case open && hover != nil && hover.same(*p.shown):
		p.shown.anchor = hover.anchor
		p.leftAt = time.Time{}
	case open && (overPanel || p.extended):
		p.leftAt = time.Time{}
	case open:
		if p.leftAt.IsZero() {
			p.leftAt = now
		}
		if wait := previewCloseGrace - now.Sub(p.leftAt); wait > 0 {
			c.After(wait)
		} else {
			a.closePreview(now)
		}
	}
	if r := p.resting; r != nil && (p.shown == nil || p.closing || !r.same(*p.shown)) && !overPanel {
		if wait := previewOpenDelay - now.Sub(p.restingSince); wait > 0 {
			c.After(wait)
		} else {
			a.openPreview(*r)
		}
	}
	if p.shown == nil {
		a.dropOpenThumbs("")
		return
	}
	if p.closing && now.Sub(p.closingAt) >= previewFadeOut {
		p.shown, p.closing, p.cardHovered, p.thumbDoc = nil, false, false, nil
		a.dropOpenThumbs("")
		return
	}
	a.previewCard(c)
}

// overPreview reports whether the pointer is over the preview's card.
func (a *App) overPreview(c *ui.Context) bool {
	x, y, in := c.Root().PointerPosition()
	r := a.previewRect(c)
	return in && x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// openPreview opens the preview of the row rested on.
func (a *App) openPreview(t previewTarget) {
	p := &a.preview
	var thumbDoc *document
	var thumbMod time.Time
	if t.kind == previewFolder {
		items := a.folderItems(t.space, t.rel)
		if len(items) == 0 {
			return
		}
		p.items = items
	} else {
		thumbDoc = a.thumbOf(t.space, t.rel)
		if thumbDoc == nil {
			return
		}
		if full, err := p.path.resolve(t.space, t.rel); err == nil {
			if info, err := os.Stat(full); err == nil {
				thumbMod = info.ModTime()
			}
		}
		thumbDoc.ed.Scroll.Y = 0
	}
	if p.shown == nil || p.closing {
		p.frames = 0
		p.refocus = a.doc != nil && a.doc.ed.Focused()
	}
	tt := t
	p.shown, p.closing, p.leftAt = &tt, false, time.Time{}
	p.query, p.selected, p.reveal, p.extended = "", 0, false, false
	p.filteredQuery, p.filtered, p.filteredValid = "", nil, false
	p.list = ui.ListState{}
	p.listScroll = ui.ScrollState{}
	p.cardHovered = false
	p.thumbDoc, p.thumbMod = thumbDoc, thumbMod
}

// closePreview fades the preview out.
func (a *App) closePreview(now time.Time) {
	p := &a.preview
	if p.shown == nil || p.closing {
		return
	}
	p.closing, p.closingAt, p.extended, p.cardHovered = true, now, false, false
	if p.refocus && a.doc != nil {
		a.doc.ed.RequestFocus = true
	}
	p.refocus = false
}

// folderItems are the documents under the folder rel of the space, at any
// depth, most recently changed first (Arc sorts by last visit).
func (a *App) folderItems(sp *space.Space, rel string) []previewItem {
	nodes, _ := a.treeOf(sp)
	n := vault.Find(nodes, rel)
	if n == nil {
		return nil
	}
	var folders map[string]string
	var out []previewItem
	var walk func([]*vault.Node)
	walk = func(nodes []*vault.Node) {
		for _, k := range nodes {
			if k.Dir {
				walk(k.Children)
				continue
			}
			at := k.Modified
			if at.IsZero() {
				if folders == nil && !sp.IsExternal() {
					folders = map[string]string{}
				}
				if info, ok := statSpaceFile(sp, k.Path, folders); ok {
					at = info.ModTime()
				}
			}
			out = append(out, previewItem{rel: k.Path, title: k.Title(), changed: at})
		}
	}
	walk(n.Children)
	slices.SortStableFunc(out, func(x, y previewItem) int { return y.changed.Compare(x.changed) })
	return out
}

// statSpaceFile stats rel inside sp while caching resolved parent directories
// to avoid repeating EvalSymlinks per file across large folders.
func statSpaceFile(sp *space.Space, rel string, dirs map[string]string) (os.FileInfo, bool) {
	if sp.IsExternal() {
		if full, err := resolveFile(sp, rel); err == nil {
			if info, err := os.Stat(full); err == nil {
				return info, true
			}
		}
		return nil, false
	}
	dir := path.Dir(rel)
	full, ok := dirs[dir]
	if !ok {
		if dir == "." {
			full = sp.Root
		} else if p, err := vault.Resolve(sp.Root, dir); err == nil {
			full = p
		}
		if dirs != nil {
			dirs[dir] = full
		}
	}
	if full == "" {
		return nil, false
	}
	file := filepath.Join(full, path.Base(rel))
	info, err := os.Lstat(file)
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		if _, err = vault.Resolve(sp.Root, rel); err == nil {
			info, err = os.Stat(file)
		}
	}
	if err != nil {
		return nil, false
	}
	return info, true
}

// thumbOf is the document a thumbnail of rel draws, read again when its
// file changed.
const (
	previewMaxBlocks = 25
	maxPreviewThumbs = 8
)

func (a *App) touchThumb(key string) {
	p := &a.preview
	if idx := slices.Index(p.thumbOrder, key); idx >= 0 {
		p.thumbOrder = slices.Delete(p.thumbOrder, idx, idx+1)
	}
	p.thumbOrder = append(p.thumbOrder, key)
}

func (a *App) dropOpenThumbs(keepKey string) {
	p := &a.preview
	if len(p.thumbs) == 0 {
		return
	}
	removed := false
	for k, th := range p.thumbs {
		if strings.HasPrefix(k, "open/") && k != keepKey {
			if th.doc != nil {
				th.doc.close()
			}
			delete(p.thumbs, k)
			if idx := slices.Index(p.thumbOrder, k); idx >= 0 {
				p.thumbOrder = slices.Delete(p.thumbOrder, idx, idx+1)
			}
			removed = true
		}
	}
	if removed && len(p.thumbs) == 0 {
		p.thumbs = nil
		p.thumbOrder = nil
	}
}

func (a *App) putThumb(key string, th thumb) {
	p := &a.preview
	if p.thumbs == nil {
		p.thumbs = make(map[string]thumb, maxPreviewThumbs)
	}
	if prev, ok := p.thumbs[key]; ok && prev.doc != nil && prev.doc != th.doc {
		prev.doc.close()
	}
	p.thumbs[key] = th
	a.touchThumb(key)
	keepOpen := ""
	if a.doc != nil && a.doc.space != nil {
		keepOpen = "open/" + a.doc.space.ID + "/" + a.doc.rel
	}
	a.dropOpenThumbs(keepOpen)
	evicted := false
	for len(p.thumbs) > maxPreviewThumbs && len(p.thumbOrder) > 0 {
		oldest := p.thumbOrder[0]
		p.thumbOrder = p.thumbOrder[1:]
		if old, ok := p.thumbs[oldest]; ok {
			if old.doc != nil {
				old.doc.close()
			}
			delete(p.thumbs, oldest)
			evicted = true
		}
	}
	if evicted {
		compact := make(map[string]thumb, len(p.thumbs))
		for k, v := range p.thumbs {
			compact[k] = v
		}
		p.thumbs = compact
	}
}

func clonePreviewPrefix(src *model.Document) *model.Document {
	if src == nil {
		return model.New()
	}
	limit := min(len(src.Blocks), previewMaxBlocks)
	out := *src
	out.Blocks = make([]*model.Block, limit)
	for i := 0; i < limit; i++ {
		out.Blocks[i] = src.Blocks[i].Clone()
	}
	return &out
}

func truncateMarkdownForPreview(text string) string {
	const maxLines = 220
	if len(text) <= 8192 {
		return text
	}
	inFence := false
	lines := 0
	for i := 0; i < len(text); {
		nl := strings.IndexByte(text[i:], '\n')
		end := len(text)
		if nl >= 0 {
			end = i + nl + 1
		}
		line := strings.TrimSpace(text[i:end])
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			inFence = !inFence
		}
		lines++
		i = end
		if lines >= maxLines && !inFence {
			return text[:i]
		}
	}
	return text
}

func (a *App) thumbOf(sp *space.Space, rel string) *document {
	p := &a.preview
	if a.doc != nil && a.doc.space == sp && a.doc.rel == rel {
		// The open one, as edited, in an editor of its own: one editor
		// takes one place in a frame. Only the top blocks can fit in the
		// 150 DIP thumbnail card, so long documents skip cloning the rest.
		key := "open/" + sp.ID + "/" + rel
		rev := time.Unix(0, int64(a.doc.ed.Revision()))
		if th, ok := p.thumbs[key]; ok && th.changed.Equal(rev) {
			a.touchThumb(key)
			return th.doc
		}
		cloned := clonePreviewPrefix(a.doc.ed.Committed())
		d := &document{space: sp, rel: rel, ed: editor.FromOwnedDocument(cloned)}
		d.ed.ReadOnly = true
		a.putThumb(key, thumb{d, rev})
		return d
	}
	if vault.IsConverted(rel) {
		// Converting a whole file on hover would stall the window.
		return nil
	}
	full, err := p.path.resolve(sp, rel)
	if err != nil {
		return nil
	}
	info, err := os.Stat(full)
	if err != nil {
		return nil
	}
	key := sp.ID + "/" + rel
	if th, ok := p.thumbs[key]; ok && th.changed.Equal(info.ModTime()) {
		a.touchThumb(key)
		return th.doc
	}
	text, err := readFile(sp, rel)
	if err != nil {
		return nil
	}
	if p.thumbs == nil {
		p.thumbs = map[string]thumb{}
	}
	var doc *model.Document
	var loadErr error
	if strings.EqualFold(path.Ext(rel), ".arcmd") {
		doc, loadErr = model.Decode(text)
		if loadErr != nil {
			doc = model.New()
		}
	} else if vault.IsSource(rel) {
		body, _ := splitSource(sourceHead(text, 4096))
		doc = sourceModel(rel, body)
	} else {
		doc = editor.ImportMarkdown(truncateMarkdownForPreview(text))
	}
	if len(doc.Blocks) > previewMaxBlocks {
		doc.Blocks = doc.Blocks[:previewMaxBlocks]
	}
	d := &document{space: sp, rel: rel, ed: editor.FromOwnedDocument(doc), loadErr: loadErr}
	d.ed.ReadOnly = true
	a.putThumb(key, thumb{d, info.ModTime()})
	return d
}

// previewHeight is the card's height: the search field, a hairline and a
// row of 45 for each document, six and more stopping at 320 and
// scrolling; a thumbnail's card holds it and a line under it.
func (a *App) previewHeight() float32 {
	p := &a.preview
	if p.shown != nil && p.shown.kind == previewDoc {
		return 12 + previewThumbH + previewRowPitch + 4
	}
	return min(previewSearchH+1+previewListInset+float32(max(len(p.items), 1))*previewRowPitch, previewMaxH)
}

// previewRect is where the card goes: right of the sidebar, centered on the
// row, kept 18 DIPs inside the window.
func (a *App) previewRect(c *ui.Context) ui.Rect {
	p := &a.preview
	ww, wh := c.Size()
	h := a.previewHeight()
	r := p.shown.anchor
	x := r.X + r.W + rowInset + previewGap
	if !a.prefs.SidebarLeft {
		x = r.X - rowInset - previewGap - previewW
	}
	x = max(previewWindowGap, min(x, ww-previewWindowGap-previewW))
	y := r.Y + r.H/2 - h/2
	y = max(min(y, wh-previewWindowGap-h), previewWindowGap)
	return ui.Rect{X: x, Y: y, W: previewW, H: h}
}

// previewCard draws the card, fading and growing in, fading out.
func (a *App) previewCard(c *ui.Context) {
	p := &a.preview
	r := a.previewRect(c)
	p.cardRect = r
	p.col = previewColors(c.Theme(), a.look)
	col := p.col
	ui.Overlay(c, func() {
		card := ui.Column(c.Key("preview")).Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).Radius(previewCorner).
			Background(col.fill).Clip().TransformOrigin(0, 0.5)
		p.cardHovered = !p.closing && card.Hovered()
		pose := ui.Pose{}
		switch {
		case p.closing:
			pose.Fade = 1
		case p.frames == 0:
			pose = ui.Pose{Scale: previewStartScale, Fade: 1}
		}
		d := previewFadeIn
		if p.closing {
			d = previewFadeOut
		}
		card.AnimatePose(pose, ui.Animation{Duration: d, Ease: ui.EaseOut})
		p.frames++
		if p.frames == 1 || p.closing {
			c.AnimationFrame()
		}
		card.Draw(func(pt *ui.Painter, b ui.Rect) {
			// Two half-DIP rims: an outline, a faint light line inside.
			pt.Stroke(b, col.outline, previewCorner, 0.5)
			pt.Stroke(ui.Rect{X: b.X + 0.5, Y: b.Y + 0.5, W: b.W - 1, H: b.H - 1}, col.rim, max(0, previewCorner-0.5), 0.5)
		})
		card.Children(func() {
			if p.shown.kind == previewFolder {
				a.folderPreview(c)
			} else {
				a.docPreview(c)
			}
		})
	})
}

// folderPreview is the folder's card: the search field, a hairline, and
// the documents.
func (a *App) folderPreview(c *ui.Context) {
	p := &a.preview
	t := p.shown
	if !p.filteredValid || p.filteredQuery != p.query {
		words := strings.Fields(strings.ToLower(p.query))
		if len(words) == 0 {
			p.filtered = p.items
		} else {
			var shown []previewItem
			for _, it := range p.items {
				hay := strings.ToLower(it.title + " " + it.rel)
				ok := true
				for _, w := range words {
					if !pinyin.ContainsToken(hay, w) {
						ok = false
						break
					}
				}
				if ok {
					shown = append(shown, it)
				}
			}
			p.filtered = shown
		}
		p.filteredQuery, p.filteredValid = p.query, true
	}
	shown := p.filtered
	p.selected = min(max(p.selected, 0), max(len(shown)-1, 0))
	ui.Row(c.Key("search")).Height(previewSearchH).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.col.outline).Children(func() {
		ui.Box(c).Width(previewIconCenter - 7)
		ui.Icon(c, iconSearch).FontSize(13).TextColor(p.col.muted)
		ui.Box(c).Width(previewTextX - previewIconCenter - 7)
		in := chrome.TextInput(c.Key("preview-query"), &p.query).Grow(1).MinWidth(0).Height(24).Padding(0).
			Placeholder(i18n.T("搜索 ")+path.Base(t.rel)).Label(i18n.T("搜索文件夹")).TextColor(p.col.title).
			Background(ui.Transparent).Border(0, ui.Transparent).FontSize(13)
		// A hover preview must leave keyboard focus on the file tree.
		if in.Changed() {
			p.extended, p.selected, p.reveal = true, 0, true
		}
		switch {
		case c.Shortcut(0, ui.KeyDown):
			p.extended, p.selected, p.reveal = true, min(p.selected+1, len(shown)-1), true
		case c.Shortcut(0, ui.KeyUp):
			p.extended, p.selected, p.reveal = true, max(p.selected-1, 0), true
		case c.Shortcut(0, ui.KeyEscape):
			a.closePreview(c.Now())
		case in.Submitted() && len(shown) > 0:
			a.pickPreview(c, shown[p.selected].rel)
		}
		ui.Box(c).Width(12)
	})
	if len(shown) == 0 {
		ui.Text(c, i18n.T("没有符合搜索的文档")).FontSize(13).TextColor(p.col.muted).MaxWidth(192).
			TextAlign(ui.Center).AlignSelf(ui.Center).Margin(36, 0, 0, 0)
		return
	}
	if p.reveal {
		p.list.ScrollIntoView(p.selected)
		p.reveal = false
	}
	list := ui.List(c.Key("preview-rows"), &p.list, len(shown)).Grow(1).MinHeight(0).Padding(previewListInset, scrollbarGutter, previewListInset, previewSideInset).
		TrackScroll(&p.listScroll).ItemKey(func(i int) any { return shown[i].rel })
	now := time.Now()
	list.Rows(func(item ui.ListRow) {
		i, it, rc := item.Index, shown[item.Index], item.Context
		row := ui.Row(rc.Key("item:" + it.rel)).Height(previewRowPitch).Shrink(0).
			Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(it.title)
		on := i == p.selected || row.Hovered()
		row.Children(func() {
			fill := ui.Row(rc).Grow(1).Height(previewRowFill).Radius(previewRowCorner).AlignItems(ui.Center).
				AlignSelf(ui.Start)
			if on {
				fill.Background(p.col.row)
			}
			fill.Children(func() {
				ui.Box(rc).Width(previewIconCenter - previewSideInset - 8)
				docIcon(rc, it.title, 16)
				ui.Box(rc).Width(previewTextX - previewIconCenter - 8)
				ui.Column(rc).Grow(1).MinWidth(0).PaddingEnd(16).Children(func() {
					ui.Text(rc, docName(it.title)).FontSize(13).TextColor(p.col.title).SingleLine()
					date := ui.Text(rc, i18n.T("修改于")+ago(it.changed, now)).FontSize(11).TextColor(p.col.muted).NoWrap()
					if !it.changed.IsZero() {
						date.Tooltip(it.changed.Format(time.DateTime))
					}
				})
			})
		})
		row.ContextMenu(func(m *ui.Menu) {
			p.extended = true
			if m.Item(i18n.T("打开")).Chosen() {
				a.pickPreview(c, it.rel)
			}
			if m.Item(i18n.T("在文件管理器中显示")).Chosen() {
				a.revealIn(t.space, it.rel)
			}
		})
		if row.Clicked() {
			a.pickPreview(c, it.rel)
		}
	})
}

// pickPreview opens a document of the folder's preview, closing it.
func (a *App) pickPreview(c *ui.Context, rel string) {
	sp := a.preview.shown.space
	a.preview.refocus = false
	a.closePreview(c.Now())
	if sp == a.state.ActiveSpace() {
		a.open(rel)
	} else {
		a.openIn(sp, rel)
	}
	if a.doc != nil {
		a.doc.ed.RequestFocus = true
	}
}

// docPreview is a document's card: its thumbnail on the paper, its name
// and when it changed.
func (a *App) docPreview(c *ui.Context) {
	p := &a.preview
	t := p.shown
	d := p.thumbDoc
	if d == nil {
		d = a.thumbOf(t.space, t.rel)
	}
	if d == nil {
		return
	}
	if a.doc != nil && a.doc.space == t.space && a.doc.rel == t.rel {
		d = a.thumbOf(t.space, t.rel)
		p.thumbDoc = d
	}
	const thumbW = previewW - 24
	scale := float32(thumbW) / previewThumbW
	dt := documentTheme(a.paperDark)
	paper := ui.Box(c.Key("paper")).Size(thumbW, previewThumbH).Margin(12, 12, 0, 12).Radius(8).Background(dt.Background).Clip()
	if dt.Dark {
		// Dark paper on a dark card needs an edge to read as a page.
		paper.Border(1, dt.Border)
	}
	paper.Children(func() {
		page := ui.Themed(c.Key("thumb:"+t.space.ID+"/"+t.rel), dt).Absolute().Left(0).Top(0).
			Size(previewThumbW, previewThumbH/scale).TransformOrigin(0, 0).Scale(scale, scale)
		page.Children(func() {
			editor.View(c.Key("thumb-editor"), d.ed, editor.Options{
				Width:              previewThumbW,
				Theme:              dt,
				Page:               pageStyle(a.paperDark),
				LoadImage:          a.previewImageFor(d),
				DisableFind:        true,
				HideReadOnlyNotice: true,
				Preview:            true,
				ScrollbarScale:     scale,
			})
		})
	})
	title := vault.Title(t.rel)
	ui.Row(c.Key("thumb-meta")).Height(previewRowPitch).PaddingX(previewSideInset).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Width(previewIconCenter - previewSideInset - 8)
		docIcon(c, title, 16)
		ui.Box(c).Width(previewTextX - previewIconCenter - 8)
		ui.Column(c).Grow(1).MinWidth(0).PaddingEnd(16).Children(func() {
			ui.Text(c, docName(title)).FontSize(13).TextColor(p.col.title).SingleLine()
			where := t.space.Name
			if dir := parentDir(t.rel); dir != "" {
				where += " / " + dir
			}
			if !p.thumbMod.IsZero() {
				where += i18n.T(" · 修改于") + ago(p.thumbMod, time.Now())
			}
			meta := ui.Text(c, where).FontSize(11).TextColor(p.col.muted).SingleLine()
			if !p.thumbMod.IsZero() {
				meta.Tooltip(p.thumbMod.Format(time.DateTime))
			}
		})
	})
}

// ago is how long ago t was, as Arc words it: "刚刚", "3 小时前".
func ago(t, now time.Time) string {
	if t.IsZero() {
		return i18n.T("未知时间")
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return i18n.T("刚刚")
	case d < time.Hour:
		return fmt.Sprintf(i18n.T(" %d 分钟前"), int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf(i18n.T(" %d 小时前"), int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf(i18n.T(" %d 天前"), int(d.Hours()/24))
	case d < 30*24*time.Hour:
		return fmt.Sprintf(i18n.T(" %d 周前"), int(d.Hours()/24/7))
	case d < 365*24*time.Hour:
		return fmt.Sprintf(i18n.T(" %d 个月前"), int(d.Hours()/24/30))
	}
	return fmt.Sprintf(i18n.T(" %d 年前"), int(d.Hours()/24/365))
}
