package app

import (
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fuzzy"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// bookmarksHost is what bookmarks need from the window.
type bookmarksHost interface {
	activeDocument() *document
	docHint(id, rel string) string
	fileMarks() *space.State
	keyLabel(id string) string
	notify(format string, args ...any)
	offerUndo(title, name string, undo func())
	openAnywhere(id, rel string) bool
	openPalette()
	palettePanel() *palette
	reservedCombos() []editor.Combo
	residentDocuments() []*document
	saveState()
	showFileTab(rel string) bool
	spaces() *space.State
}

// bookmarkFeature keeps the bookmarks of every space and the file browser.
type bookmarkFeature struct {
	host bookmarksHost
	// gen counts changes to the bookmarks, which documents resolve again.
	gen uint64
}

// Bookmarks mark places in documents: top-level blocks, kept in
// spaces.json rather than in the document, so marking a place neither
// edits the document nor converts a Markdown file. A bookmark finds its
// block by ID; a document read afresh from Markdown has new IDs, so the
// first time a document instance is seen a bookmark whose ID is gone finds
// the block by its excerpt and keeps the new ID. Later, a missing block is
// only missing — deleted, or merged away — and its bookmark waits, listed
// as lost, for an undo to bring the block back.

// docMarks is what a document's bookmarks resolve to, for a revision of
// the document and of the bookmarks.
type docMarks struct {
	rev, gen uint64
	known    bool
	// bound is set once the bookmarks were matched by excerpt, which only
	// the first resolution of a document does.
	bound bool
	m     map[string]string
	// excerptRev is the revision whose excerpts were written back.
	excerptRev uint64
	excerptGen uint64
}

// bookmarkKeys are the commands of bookmarks, which the page leaves to the
// window.
var bookmarkKeys = []string{"bookmark", "bookmarks", "prev-bookmark", "next-bookmark"}

// topBlock is the top-level block of the document with the ID, or nil.
func topBlock(d *document, id string) *model.Block {
	for _, b := range d.ed.Doc.Blocks {
		if b.ID == id {
			return b
		}
	}
	return nil
}

// marksOf are the blocks of the document with a bookmark, by ID, with
// their labels.
func (bk *bookmarkFeature) bookmarkState(spaceID string) *space.State {
	if marks := bk.host.fileMarks(); marks != nil && spaceID == space.ExternalID {
		return marks
	}
	return bk.host.spaces()
}

func (bk *bookmarkFeature) marksOf(d *document) map[string]string {
	if d == nil || d.loadErr != nil {
		return nil
	}
	st := bk.bookmarkState(d.space.ID)
	mk := &d.marks
	rev := d.ed.Revision()
	if mk.known && mk.rev == rev && mk.gen == bk.gen {
		return mk.m
	}
	if len(st.Bookmarks) == 0 {
		mk.rev, mk.gen, mk.known, mk.bound, mk.m = rev, bk.gen, true, true, nil
		return nil
	}
	m := map[string]string{}
	rebound := false
	for i := range st.Bookmarks {
		b := &st.Bookmarks[i]
		if b.Space != d.space.ID || b.Path != d.rel {
			continue
		}
		blk := topBlock(d, b.Block)
		if blk == nil && !mk.bound && b.Excerpt != "" {
			for _, x := range d.ed.Doc.Blocks {
				if _, taken := m[x.ID]; !taken && st.BookmarkIndex(b.Space, b.Path, x.ID) < 0 && editor.MatchesBlockExcerpt(x, b.Excerpt) {
					blk, b.Block, rebound = x, x.ID, true
					break
				}
			}
		}
		if blk != nil {
			m[blk.ID] = b.Label
		}
	}
	mk.rev, mk.gen, mk.known, mk.bound, mk.m = rev, bk.gen, true, true, m
	if rebound {
		bk.host.saveState()
	}
	return m
}

// syncExcerpts writes the current text of a document's bookmarked blocks
// to their bookmarks once the document is saved, so lists show what the
// block says now.
func (bk *bookmarkFeature) syncExcerpts(d *document) {
	if d == nil || d.loadErr != nil {
		return
	}
	st := bk.bookmarkState(d.space.ID)
	if len(st.Bookmarks) == 0 {
		return
	}
	mk := &d.marks
	rev := d.ed.Revision()
	if mk.excerptRev == rev && mk.excerptGen == bk.gen || d.dirty() {
		return
	}
	mk.excerptRev, mk.excerptGen = rev, bk.gen
	changed := false
	for i := range st.Bookmarks {
		b := &st.Bookmarks[i]
		if b.Space != d.space.ID || b.Path != d.rel {
			continue
		}
		if blk := topBlock(d, b.Block); blk != nil {
			if ex := editor.BlockExcerpt(blk); ex != b.Excerpt {
				b.Excerpt, changed = ex, true
			}
		}
	}
	if changed {
		bk.host.saveState()
	}
}

// bookmarksChanged takes a change to the bookmarks: every document
// resolves its own again, and spaces.json keeps it.
func (bk *bookmarkFeature) bookmarksChanged() {
	bk.gen++
	bk.host.saveState()
}

// toggleBookmark marks the top-level block of the document, or takes its
// bookmark away.
func (bk *bookmarkFeature) toggleBookmark(d *document, id string) {
	if d == nil || d.loadErr != nil {
		return
	}
	st := bk.bookmarkState(d.space.ID)
	idx := st.BookmarkIndex(d.space.ID, d.rel, id)
	if idx < 0 {
		blk := topBlock(d, id)
		if blk == nil {
			return
		}
		st.AddBookmark(space.Bookmark{Space: d.space.ID, Path: d.rel, Block: id, Excerpt: editor.BlockExcerpt(blk), Created: time.Now()})
		bk.bookmarksChanged()
		return
	}
	removed := st.Bookmarks[idx]
	st.RemoveBookmark(d.space.ID, d.rel, id)
	bk.bookmarksChanged()
	bk.offerBookmarkUndo(st, removed, idx)
}

func (bk *bookmarkFeature) offerBookmarkUndo(st *space.State, removed space.Bookmark, idx int) {
	bk.host.offerUndo(i18n.T("已移除书签"), removed.Title(), func() {
		if st.BookmarkIndex(removed.Space, removed.Path, removed.Block) >= 0 {
			return
		}
		at := min(idx, len(st.Bookmarks))
		st.Bookmarks = slices.Insert(st.Bookmarks, at, removed)
		bk.bookmarksChanged()
	})
}

// labelBookmark names the bookmark on the block of the document; an empty
// label shows the excerpt again.
func (bk *bookmarkFeature) labelBookmark(spaceID, rel, id, label string) {
	st := bk.bookmarkState(spaceID)
	if i := st.BookmarkIndex(spaceID, rel, id); i >= 0 && st.Bookmarks[i].Label != label {
		st.Bookmarks[i].Label = label
		bk.bookmarksChanged()
	}
}

// bookmarkable is the open document when bookmarks work in it: loaded and
// shown as rich text.
func (bk *bookmarkFeature) bookmarkable() *document {
	if d := bk.host.activeDocument(); d != nil && d.loadErr == nil && !d.source && !d.isPDF() && !d.isMDZ() && !d.isDatabase() && !d.isWhiteboard() {
		return d
	}
	return nil
}

// toggleBookmarkAtCaret marks the block holding the caret, or unmarks it.
func (bk *bookmarkFeature) toggleBookmarkAtCaret() {
	d := bk.bookmarkable()
	if d == nil {
		return
	}
	if blk := d.ed.BookmarkTarget(); blk != nil {
		bk.toggleBookmark(d, blk.ID)
	}
}

// caretMarked reports whether the block holding the caret has a bookmark.
func (bk *bookmarkFeature) caretMarked(d *document) bool {
	blk := d.ed.BookmarkTarget()
	if blk == nil {
		return false
	}
	_, ok := bk.marksOf(d)[blk.ID]
	return ok
}

// stepBookmark goes to the next bookmark of the open document after the
// caret's block (dir 1) or before it (-1), round from the end to the
// start.
func (bk *bookmarkFeature) stepBookmark(dir int) {
	d := bk.bookmarkable()
	if d == nil {
		return
	}
	marks := bk.marksOf(d)
	blocks := d.ed.Doc.Blocks
	if len(marks) == 0 || len(blocks) == 0 {
		bk.host.notify("这篇文档还没有书签；按 %s 标记当前段落", bk.firstKey("bookmark"))
		return
	}
	at := d.ed.CaretBlock()
	for step := 1; step <= len(blocks); step++ {
		i := ((at+dir*step)%len(blocks) + len(blocks)) % len(blocks)
		if _, ok := marks[blocks[i].ID]; ok {
			d.ed.RevealBlock(blocks[i].ID)
			return
		}
	}
}

// firstKey is the first key of the command, or its name in the command
// bar when it has none.
func (bk *bookmarkFeature) firstKey(id string) string {
	if k := bk.host.keyLabel(id); k != "" {
		return strings.Split(k, " / ")[0]
	}
	return i18n.T("命令栏「添加书签」")
}

// reservedKeys are the keys of the bookmark commands, which the page must
// not take for itself.
func (bk *bookmarkFeature) reservedKeys() []editor.Combo {
	return bk.host.reservedCombos()
}

// sameBookmark reports whether two bookmarks are the same one, though its
// block may have been bound to a new ID since.
func sameBookmark(x, y space.Bookmark) bool {
	return x.Space == y.Space && x.Path == y.Path && x.Created.Equal(y.Created)
}

// liveBookmark is the bookmark as the state has it now.
func (bk *bookmarkFeature) liveBookmark(b space.Bookmark) (*space.Bookmark, bool) {
	st := bk.bookmarkState(b.Space)
	for i := range st.Bookmarks {
		if sameBookmark(st.Bookmarks[i], b) {
			return &st.Bookmarks[i], true
		}
	}
	return nil, false
}

// openBookmark opens the bookmark's document and goes to its block; a
// bookmark whose block is gone opens the document at the top.
func (bk *bookmarkFeature) openBookmark(b space.Bookmark) {
	if d := bk.host.activeDocument(); d == nil || d.space.ID != b.Space || d.rel != b.Path {
		if b.Space == space.ExternalID && bk.host.fileMarks() != nil {
			if !bk.host.showFileTab(b.Path) {
				return
			}
		} else if !bk.host.openAnywhere(b.Space, b.Path) {
			return
		}
	}
	d := bk.host.activeDocument()
	if d.loadErr != nil {
		return
	}
	if d.source {
		d.toggleMode()
	}
	marks := bk.marksOf(d)
	live, ok := bk.liveBookmark(b)
	if !ok {
		return
	}
	if _, found := marks[live.Block]; found {
		d.ed.RevealBlock(live.Block)
		return
	}
	bk.host.notify("书签「%s」的位置已失效：那段内容已被删除或合并", live.Title())
}

// removeBookmark takes the bookmark away, wherever its document is.
func (bk *bookmarkFeature) removeBookmark(b space.Bookmark) {
	st := bk.bookmarkState(b.Space)
	if live, ok := bk.liveBookmark(b); ok {
		idx := st.BookmarkIndex(live.Space, live.Path, live.Block)
		removed := *live
		if st.RemoveBookmark(live.Space, live.Path, live.Block) {
			bk.bookmarksChanged()
			bk.offerBookmarkUndo(st, removed, idx)
		}
	}
}

// openBookmarks shows the bookmarks in the command bar.
func (bk *bookmarkFeature) openBookmarks() {
	bk.host.openPalette()
	bk.host.palettePanel().bookmarks = true
}

// residentDoc is the document at the place if it is in memory.
func (bk *bookmarkFeature) residentDoc(spaceID, rel string) *document {
	for _, d := range bk.host.residentDocuments() {
		if d.space.ID == spaceID && d.rel == rel {
			return d
		}
	}
	return nil
}

func (bk *bookmarkFeature) listedBookmarks() *space.State {
	if st := bk.host.fileMarks(); st != nil {
		return st
	}
	return bk.host.spaces()
}

// bookmarkResults are the command bar's bookmarks: the open document's in
// the order of the page, then its lost ones, then every other document's,
// newest first; the query filters them by title and document.
func (bk *bookmarkFeature) bookmarkResults(q string) []action {
	q = strings.TrimSpace(q)
	st := bk.listedBookmarks()
	var out []action
	add := func(b space.Bookmark, kind, hint string, lost bool) {
		title := b.Title()
		if q != "" {
			if _, ok := fuzzy.Score(q, title+" "+vault.Title(b.Path)); !ok {
				return
			}
		}
		if lost {
			hint = strings.TrimPrefix(hint+i18n.T(" · 位置已失效"), " · ")
		}
		bm := b
		out = append(out, action{kind: kind, title: title, hint: hint, bookmark: &bm, faded: lost,
			run: func() { bk.openBookmark(bm) }})
	}
	var rest []space.Bookmark
	if d := bk.bookmarkable(); d != nil {
		marks := bk.marksOf(d)
		mine := st.BookmarksIn(d.space.ID, d.rel)
		for _, blk := range d.ed.Doc.Blocks {
			if _, ok := marks[blk.ID]; !ok {
				continue
			}
			for _, b := range mine {
				if b.Block == blk.ID {
					add(b, i18n.T("本文档"), "", false)
				}
			}
		}
		for _, b := range mine {
			if _, ok := marks[b.Block]; !ok {
				add(b, i18n.T("本文档"), "", true)
			}
		}
	}
	for _, b := range st.Bookmarks {
		if d := bk.bookmarkable(); d != nil && b.Space == d.space.ID && b.Path == d.rel {
			continue
		}
		rest = append(rest, b)
	}
	slices.SortStableFunc(rest, func(x, y space.Bookmark) int { return y.Created.Compare(x.Created) })
	for _, b := range rest {
		hint := vault.Title(b.Path)
		if where := bk.host.docHint(b.Space, b.Path); where != "" {
			hint = where + " / " + hint
		}
		lost := false
		if d := bk.residentDoc(b.Space, b.Path); d != nil && d.loadErr == nil {
			_, found := bk.marksOf(d)[b.Block]
			lost = !found
		}
		add(b, i18n.T("书签"), hint, lost)
	}
	return out
}

// bookmarkRow draws a bookmark's row in the command bar: its title, or the
// field naming it while it is being renamed, and its menu.
func (bk *bookmarkFeature) bookmarkRow(c *ui.Context, row ui.Element, act action) bool {
	p := bk.host.palettePanel()
	b := *act.bookmark
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(i18n.T("重命名")).Chosen() {
			p.renaming, p.renameOn, p.newLabel, p.renameFocused = b, true, b.Label, false
		}
		if m.Item(i18n.T("移除书签")).Chosen() {
			bk.removeBookmark(b)
		}
	})
	if !p.renameOn || !sameBookmark(p.renaming, b) {
		return false
	}
	row.Children(func() {
		ui.Text(c, act.kind).FontSize(11).TextColor(c.Theme().TextMuted).Width(64).NoWrap()
		input := chrome.TextInput(c.Key("bookmark-label"), &p.newLabel).Placeholder(b.Excerpt).Label(i18n.T("书签名称")).Grow(1).Padding(8, 12)
		// The field asks for the focus until it has it; only then does
		// leaving it keep the name.
		if !p.renameFocused {
			input.Focus()
		}
		left := p.renameFocused && !input.Focused()
		if input.Focused() {
			p.renameFocused = true
		}
		if input.Submitted() || left {
			if live, ok := bk.liveBookmark(b); ok {
				bk.labelBookmark(live.Space, live.Path, live.Block, strings.TrimSpace(p.newLabel))
			}
			p.renameOn = false
		}
	})
	return true
}

// shortKey is the first key of the command, "" when it has none.
func (bk *bookmarkFeature) shortKey(id string) string {
	return strings.Split(bk.host.keyLabel(id), " / ")[0]
}
