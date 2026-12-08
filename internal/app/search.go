package app

import (
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/database"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/formats"
	"github.com/OUBIGFA/FreeFolio/internal/mdz"
	"github.com/OUBIGFA/FreeFolio/internal/pdfdoc"
	"github.com/OUBIGFA/FreeFolio/internal/search"
	"github.com/OUBIGFA/FreeFolio/internal/textfind"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/OUBIGFA/FreeFolio/internal/wiki"
)

// searchState is the command bar's full-text search: the index of every
// space's documents, and the hits last found, which the bar asks for
// every frame.
type searchState struct {
	reveal      place // selected search result awaiting a visible sidebar row
	index       *search.Index
	cacheLoaded bool
	// pending delivers the cache a launch was still reading when its first
	// frame was due (New); refreshSearch takes it rather than read again.
	pending <-chan *search.Index
	// A pointer move or viewport resize does not change searchable text.
	overlay      *search.Index
	liveRevision uint64
	liveDocs     map[*document]liveStamp
	overlayReady bool
	// overlay merges live into overlayBase. It is rebuilt only when either
	// changes, so its identity changes only with searchable content: the
	// views that refresh by it (the note list) stay still when a document is
	// merely opened, closed or retired.
	overlayBase  *search.Index
	live         []search.Live
	overlayBuilt bool
	// liveClean holds the live documents that had no unsaved edits when the
	// overlay was built. Their text is what their files hold, which the disk
	// index may not have read yet (saving does not refresh it), so it stays
	// in the overlay after they close, until the disk index is refreshed.
	liveClean map[place]bool
	// busy is set while a refresh runs, again when another was asked for
	// meanwhile.
	busy, again bool
	// async refreshes on a goroutine, as the running app does; tests
	// refresh at once.
	async bool
	// hits were found for hitsKey.
	hits    []search.Hit
	hitsKey hitsKey
}

// locateResult runs only after a result opened successfully. Ordinary opens
// retain their sidebar position; explicit search navigation reveals its owner.
func (s *searchState) locateResult(a *App, p place) {
	if a.files != nil || a.doc == nil || a.doc.loadErr != nil || a.doc.space.ID != p.space || a.doc.rel != p.rel {
		return
	}
	a.revealSidebar()
	if a.state.ActiveSpace() != a.doc.space {
		return
	}
	a.clearPicks("")
	// An explicit locate may open database record folders too.
	for dir := path.Dir(p.rel); dir != "." && dir != "/"; dir = path.Dir(dir) {
		a.doc.space.SetExpanded(dir, true)
	}
	a.saveState()
	s.reveal = p
	// The note list, where it shows, scrolls to the note too.
	a.navigation.locate(p.rel)
}

type liveStamp struct {
	revision uint64
	location place
}

type hitsKey struct {
	query    string
	revision uint64
}

// extractText is the plain text a document file is searched by: its
// blocks' text, a line each, as the editor's find box sees it, and its
// page icon.
func extractFile(name, fullPath string, _ int64) (search.Extracted, bool, error) {
	if vault.IsPDF(name) {
		doc, err := pdfdoc.Open(fullPath)
		if err != nil {
			return search.Extracted{}, true, nil
		}
		defer doc.Close()
		return search.Extracted{Text: doc.PlainText(pdfTextPages)}, true, nil
	}
	if vault.IsMDZ(name) {
		arc, err := mdz.Open(fullPath)
		if arc == nil {
			_ = err
			return search.Extracted{}, true, nil
		}
		defer arc.Close()
		return search.Extracted{Text: arc.PlainText(2 << 20)}, true, nil
	}
	if vault.IsConverted(name) {
		data, err := os.ReadFile(fullPath)
		if err != nil {
			return search.Extracted{}, true, err
		}
		md, err := formats.Convert(name, data)
		if err != nil {
			return search.Extracted{}, true, nil
		}
		text, _ := editor.ExtractMarkdownText(md)
		return search.Extracted{Text: text}, true, nil
	}
	return search.Extracted{}, false, nil
}

func extractText(name, content string) (search.Extracted, error) {
	if vault.IsPDF(name) {
		// A PDF is searched by the text of its first pages (ArcMD 14e92c1);
		// one that cannot be parsed is still found by its title.
		doc, err := pdfdoc.OpenBytes([]byte(content))
		if err != nil {
			return search.Extracted{}, nil
		}
		defer doc.Close()
		return search.Extracted{Text: doc.PlainText(pdfTextPages)}, nil
	}
	if vault.IsWhiteboard(name) {
		s, err := whiteboard.Decode(content)
		if err != nil {
			return search.Extracted{}, err
		}
		return search.Extracted{Text: s.PlainText()}, nil
	}
	if vault.IsMDZ(name) {
		arc, err := mdz.OpenBytes([]byte(content))
		if arc == nil {
			_ = err
			return search.Extracted{}, nil
		}
		defer arc.Close()
		return search.Extracted{Text: arc.PlainText(2 << 20)}, nil
	}
	if vault.IsConverted(name) {
		// One that cannot be converted is still found by its title.
		md, err := formats.Convert(name, []byte(content))
		if err != nil {
			return search.Extracted{}, nil
		}
		text, _ := editor.ExtractMarkdownText(md)
		return search.Extracted{Text: text}, nil
	}
	if vault.IsSource(name) {
		body, _ := splitSource(content)
		return search.Extracted{Text: body}, nil
	}
	if vault.IsDatabase(name) {
		return extractDatabaseSearchText(name, content), nil
	}
	if strings.EqualFold(path.Ext(name), ".arcmd") {
		doc, err := model.Decode(content)
		if err != nil {
			return search.Extracted{}, err
		}
		return search.Extracted{Text: withPropertySearchText(doc.PlainText(), doc.Frontmatter), Icon: doc.Icon, PropertyTags: rawPropertyTags(doc.Frontmatter)}, nil
	}
	text, icon := editor.ExtractMarkdownText(content)
	var tags []string
	if fm, _, hasFM, _ := database.SplitFrontmatter(content); hasFM && fm != nil && !fm.IsEmpty() {
		tags = frontmatterTags(fm)
		if fmText := extractFrontmatterSearchText(fm); fmText != "" {
			if text != "" {
				text += "\n" + fmText
			} else {
				text = fmText
			}
		}
	}
	return search.Extracted{Text: text, Icon: icon, PropertyTags: tags}, nil
}

// frontmatterTags keeps the origin of assigned tags for property completion.
func frontmatterTags(fm *database.FrontmatterDoc) []string {
	var out []string
	for _, key := range []string{"tags", "tag"} {
		if value, ok := fm.Get(key); ok {
			values := value.List
			if value.Kind != database.FMList {
				values = []string{value.Scalar}
			}
			for _, tag := range values {
				tag = strings.TrimPrefix(strings.TrimSpace(tag), "#")
				if wiki.ValidTag(tag) {
					out = append(out, tag)
				}
			}
		}
	}
	return out
}

func rawPropertyTags(raw string) []string {
	if raw == "" {
		return nil
	}
	fm, _, _, _ := database.SplitFrontmatter("---\n" + raw + "\n---\n")
	return frontmatterTags(fm)
}

func extractFrontmatterSearchText(fm *database.FrontmatterDoc) string {
	if fm == nil || fm.IsEmpty() {
		return ""
	}
	var out []string
	// Assigned tags remain searchable alongside inline tags, while completion
	// reads their separately retained provenance.
	for _, tag := range frontmatterTags(fm) {
		out = append(out, "#"+tag)
	}
	skipKey := false
	for _, rawLine := range strings.Split(fm.Format(), "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if len(rawLine) > 0 && rawLine[0] != ' ' && rawLine[0] != '\t' {
			if k, v, ok := strings.Cut(trimmed, ":"); ok {
				key := strings.TrimSpace(k)
				switch key {
				case "icon", "cover", "coverY", "goal", "tags", "tag":
					skipKey = true
					continue
				default:
					skipKey = false
				}
				val := strings.Trim(strings.TrimSpace(v), `"'`)
				if val != "" && val != "[]" && val != "null" && val != "~" {
					out = append(out, val)
				}
				continue
			}
		}
		if skipKey {
			continue
		}
		item := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
		item = strings.Trim(item, `"'`)
		if strings.HasPrefix(item, "[[") && strings.HasSuffix(item, "]]") && len(item) > 4 {
			item = item[2 : len(item)-2]
		}
		if item != "" {
			out = append(out, item)
		}
	}
	return strings.Join(out, "\n")
}

func withPropertySearchText(text, raw string) string {
	if raw == "" {
		return text
	}
	fm, _, _, _ := database.SplitFrontmatter("---\n" + raw + "\n---\n")
	if extra := extractFrontmatterSearchText(fm); extra != "" {
		return text + "\n" + extra
	}
	return text
}

// startupSearchWait is how long a launch's first frame waits for the
// search cache, which normally arrives in a few milliseconds.
const startupSearchWait = 150 * time.Millisecond

// loadSearchCache reads the search cache at launch; tests slow it down.
var loadSearchCache = search.LoadCache

func (a *App) searchCachePath() string {
	if a.cfg.ConfigDir == "" {
		return ""
	}
	return filepath.Join(a.cfg.ConfigDir, "search-cache.bin")
}

// refreshSearch reads the spaces' documents into the index again, only
// the files changed since. The bar shows title matches meanwhile, and the
// text hits when it is done.
func (a *App) refreshSearch() {
	s := &a.search
	if s.busy {
		s.again = true
		return
	}
	roots := make([]search.Root, 0, len(a.state.Spaces))
	for _, sp := range a.state.Spaces {
		r := search.Root{Space: sp.ID, Path: sp.Root}
		if sp.IsExternal() {
			r.Files = vault.Files(maps.Clone(sp.ExternalFiles))
			if r.Files == nil {
				r.Files = vault.Files{}
			}
		}
		roots = append(roots, r)
	}
	prev := s.index
	cachePath := a.searchCachePath()
	pending := s.pending
	s.pending = nil
	loadCache := prev == nil && !s.cacheLoaded && cachePath != "" && pending == nil
	s.busy = true
	done := func(ix *search.Index, changed bool) {
		unchanged := !changed && ix == prev && s.index == prev && prev != nil
		s.index, s.cacheLoaded, s.busy = ix, true, false
		if !unchanged {
			s.overlayReady = false
			s.overlay, s.overlayBase, s.live, s.overlayBuilt, s.liveClean = nil, nil, nil, false, nil
		}
		if s.again {
			s.again = false
			a.refreshSearch()
		}
	}
	post := a.runAsync
	if post == nil && a.win != nil {
		post = a.win.Update
	}
	// adopt shows the late startup cache at once, before the refresh that
	// checks it against the files, which can take a while.
	adopt := func(cached *search.Index) {
		if cached != nil && s.index == nil {
			s.index, s.cacheLoaded = cached, true
			s.overlayReady = false
			s.overlay, s.overlayBase, s.live, s.overlayBuilt, s.liveClean = nil, nil, nil, false, nil
		}
	}
	if !s.async || post == nil {
		if pending != nil {
			prev = <-pending
			adopt(prev)
		} else if loadCache {
			if cached, err := search.LoadCache(cachePath); err == nil {
				prev = cached
			}
		}
		ix, changed := search.RefreshToCache(prev, roots, cachePath, extractText, extractFile)
		done(ix, changed)
		return
	}
	go func() {
		if pending != nil {
			prev = <-pending
			cached := prev
			post(func() { adopt(cached) })
		} else if loadCache {
			if cached, err := search.LoadCache(cachePath); err == nil {
				prev = cached
			}
		}
		ix, changed := search.RefreshToCache(prev, roots, cachePath, extractText, extractFile)
		post(func() { done(ix, changed) })
	}()
}

// textHits are the documents holding the query, the open one searched as
// it is now, edits included.
func (a *App) textHits(query string) []search.Hit {
	s := &a.search
	ix := a.liveIndex()
	k := hitsKey{query: query, revision: s.liveRevision}
	if k != s.hitsKey {
		// The palette scrolls through every matching document, including live
		// documents already merged into this index.
		s.hits, s.hitsKey = ix.SearchMulti(query, nil, ix.Len()), k
	}
	return s.hits
}

// plainText is the document's text as search sees it, kept for the
// revision.
func (d *document) plainText() string {
	if d.isMDZ() {
		if !d.plainKnown {
			if d.mdz != nil && d.mdz.archive != nil {
				d.plain = d.mdz.archive.PlainText(2 << 20)
			}
			d.plainKnown = true
		}
		return d.plain
	}
	if d.board != nil {
		return d.board.Scene.PlainText()
	}
	if d.isDatabase() {
		if rev := d.dbView.Store.Revision(); !d.plainKnown || rev != d.plainRev {
			d.plain = databasePlainText(d.dbView.Store)
			d.plainRev, d.plainKnown = rev, true
		}
		return d.plain
	}
	if d.sourceHasPendingEdits() {
		if !d.sourcePlainKnown || d.sourcePlainVer != d.sourceVersion {
			text, _ := editor.ExtractMarkdownText(d.preview)
			if fm, _, hasFM, _ := database.SplitFrontmatter(d.preview); hasFM {
				text = withPropertySearchText(text, fm.Format())
			}
			d.sourcePlain, d.sourcePlainVer, d.sourcePlainKnown = text, d.sourceVersion, true
		}
		return d.sourcePlain
	}
	if rev := d.ed.Revision(); !d.plainKnown || rev != d.plainRev {
		d.plain, d.plainRev, d.plainKnown = d.ed.Text(), rev, true
		if editor.HasInlineWhiteboards(d.ed.Committed()) || editor.HasSectionEmbeds(d.ed.Committed()) {
			d.plain = editor.SemanticDocumentText(d.ed.Committed())
		}
		d.plain = withPropertySearchText(d.plain, d.ed.Committed().Frontmatter)
	}
	return d.plain
}

// openAnywhere opens the document at rel of the space with the ID,
// entering that space unless the document is a favorite, which opens
// where the window is. It reports whether the document is now open.
func (a *App) openAnywhere(id, rel string) bool {
	sp := a.state.Get(id)
	if sp == nil {
		return false
	}
	if a.paneNavigation && a.split != nil {
		a.openIn(sp, rel)
		return a.doc != nil && a.doc.space == sp && a.doc.rel == rel
	}
	if sp != a.state.ActiveSpace() && !a.state.IsFavorite(id, rel) {
		a.switchSpaceOnly(id)
		if sp != a.state.ActiveSpace() {
			return false
		}
	} else if sp != a.state.ActiveSpace() && !a.canEnter(sp.Root) {
		return false
	}
	a.openIn(sp, rel)
	return a.doc != nil && a.doc.space == sp && a.doc.rel == rel
}

// openAtText opens a document the bar found text in, with the find box on
// that text.
func (a *App) openAtText(id, rel, query string) {
	a.openAtTextTerm(id, rel, query, "")
}

// openAtTextWith opens the document at what query matches with o, its find
// box showing the matches with those options.
func (a *App) openAtTextWith(id, rel, query string, o textfind.Options) {
	if o == (textfind.Options{}) {
		a.openAtText(id, rel, query)
		return
	}
	if !a.openAnywhere(id, rel) || a.doc.loadErr != nil {
		return
	}
	if a.doc.isDatabase() {
		needle := strings.TrimSpace(query)
		if needle == "" {
			needle = strings.TrimSpace(query)
		}
		if needle != "" {
			a.doc.dbView.SearchQuery = needle
			a.doc.dbView.SearchOpen = true
		}
		return
	}
	if a.doc.board != nil {
		m := textfind.New(query, o)
		for _, e := range a.doc.board.Scene.Elements {
			if m.Count(e.OriginalText+"\n"+e.Text+"\n"+e.Name+"\n"+e.Link) > 0 {
				a.doc.board.RevealElement(e.ID)
				break
			}
		}
		return
	}
	if a.doc.source {
		a.doc.toggleMode()
	}
	a.doc.ed.FindTextWith(query, o)
}

func (a *App) openAtTextTerm(id, rel, query, term string) {
	if !a.openAnywhere(id, rel) || a.doc.loadErr != nil {
		return
	}
	if a.doc.isMDZ() {
		needle := strings.TrimSpace(query)
		if needle == "" {
			needle = strings.TrimSpace(query)
		}
		if needle != "" && a.doc.mdz.archive != nil {
			low := strings.ToLower(needle)
			for _, p := range a.doc.mdz.pages {
				if md, err := a.doc.mdz.archive.ReadMarkdown(p); err == nil && strings.Contains(strings.ToLower(md), low) {
					a.doc.mdz.openPage(p, true, "")
					break
				}
			}
			if ed := a.doc.mdz.activeEditor(); ed != nil {
				ed.FindText(needle)
			}
		}
		return
	}
	if a.doc.board != nil {
		for _, e := range a.doc.board.Scene.Elements {
			if strings.Contains(strings.ToLower(e.OriginalText+e.Text+e.Name+e.Link), strings.ToLower(strings.TrimSpace(query))) {
				a.doc.board.RevealElement(e.ID)
				break
			}
		}
		return
	}
	if a.doc.source {
		a.doc.toggleMode()
	}
	a.doc.ed.FindTextWithFallback(strings.TrimSpace(query), term)
}

// docHint is where a document is, for the bar: its folder, and its space
// when that is not the active one.
func (a *App) docHint(id, rel string) string {
	if sp := a.state.Get(id); sp.IsExternal() {
		return shortPath(filepath.Dir(sp.ExternalFiles[rel]))
	}
	var parts []string
	if active := a.state.ActiveSpace(); active == nil || active.ID != id {
		if sp := a.state.Get(id); sp != nil {
			parts = append(parts, sp.Name)
		}
	}
	if dir := path.Dir(rel); dir != "." {
		parts = append(parts, dir)
	}
	return strings.Join(parts, " / ")
}

// recentPlaces are the documents last shown, newest first, without the
// open one, at most n.
func (a *App) recentPlaces(n int, spaceID string) []place {
	var out []place
	seen := map[place]bool{}
	if a.doc != nil {
		seen[place{a.doc.space.ID, a.doc.rel}] = true
	}
	for i := len(a.state.Recent) - 1; i >= 0 && len(out) < n; i-- {
		entry := a.state.Recent[i]
		p := place{entry.Space, entry.Path}
		if seen[p] {
			continue
		}
		if spaceID != "" {
			if p.space != spaceID || !a.docPaths[p.rel] {
				continue
			}
		} else if a.state.Get(p.space) == nil {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func (a *App) liveIndex() *search.Index {
	s := &a.search
	visible := map[*document]bool{}
	for _, d := range a.visibleDocuments() {
		visible[d] = true
	}
	var docs []*document
	unchanged := s.overlayReady
	for _, d := range a.residentDocuments() {
		if d.loadErr != nil {
			continue
		}
		indexed := s.index.Has(d.space.ID, d.rel)
		// Saving does not refresh the background disk index. Keep a resident
		// document's live text once indexed, so autosave cannot restore stale
		// tags, backlinks or search results while that document stays open.
		_, live := s.liveDocs[d]
		if !live && !d.dirty() && (indexed || !visible[d]) {
			continue
		}
		docs = append(docs, d)
		stamp := liveStamp{docSearchRevision(d), place{d.space.ID, d.rel}}
		if previous, ok := s.liveDocs[d]; !ok || previous != stamp {
			unchanged = false
		}
	}
	if unchanged && len(docs) == len(s.liveDocs) {
		return s.overlay
	}
	s.liveDocs = make(map[*document]liveStamp, len(docs))
	live := make([]search.Live, 0, len(docs))
	clean := make(map[place]bool, len(docs))
	for _, d := range docs {
		s.liveDocs[d] = liveStamp{docSearchRevision(d), place{d.space.ID, d.rel}}
		if a.files != nil && d.space == a.files.locations {
			continue
		}
		clean[place{d.space.ID, d.rel}] = !d.dirty()
		var tags []string
		if d.sourceHasPendingEdits() {
			fm, _, _, _ := database.SplitFrontmatter(d.preview)
			tags = frontmatterTags(fm)
		} else if d.ed != nil {
			tags = rawPropertyTags(d.ed.Committed().Frontmatter)
		}
		live = append(live, search.Live{Space: d.space.ID, Path: d.rel, Text: d.plainText(), PropertyTags: tags})
	}
	// A closed document's saved text stays until the disk index reads it.
	for _, l := range s.live {
		p := place{l.Space, l.Path}
		if _, open := clean[p]; !open && s.liveClean[p] && s.index.Has(l.Space, l.Path) {
			live = append(live, l)
			clean[p] = true
		}
	}
	if s.overlayBuilt && s.overlayBase == s.index && sameLive(s.live, live) {
		s.liveClean = clean
		s.overlayReady = true
		return s.overlay
	}
	s.overlay, s.overlayBase, s.live, s.overlayReady, s.overlayBuilt = s.index.WithLive(live), s.index, live, true, true
	s.liveClean = clean
	s.liveRevision++
	return s.overlay
}

// sameLive reports whether two sets of live documents hold the same text and
// tags for the same documents, in any order.
func sameLive(a, b []search.Live) bool {
	if len(a) != len(b) {
		return false
	}
	type at struct{ space, path string }
	byPlace := make(map[at]search.Live, len(a))
	for _, l := range a {
		byPlace[at{l.Space, l.Path}] = l
	}
	for _, l := range b {
		o, ok := byPlace[at{l.Space, l.Path}]
		if !ok || o.Text != l.Text || !slices.Equal(o.PropertyTags, l.PropertyTags) {
			return false
		}
	}
	return true
}

func docSearchRevision(d *document) uint64 {
	if d == nil {
		return 0
	}
	if d.isDatabase() {
		return d.dbView.Store.Revision()
	}
	if d.isWhiteboard() {
		return d.board.Revision()
	}
	return d.ed.Revision() + d.sourceVersion
}

func extractDatabaseSearchText(name, content string) search.Extracted {
	db, err := database.DecodeDatabaseMarkdown(content)
	if err != nil {
		return search.Extracted{Text: vault.Title(name)}
	}
	var lines []string
	if strings.TrimSpace(db.Title) != "" {
		lines = append(lines, db.Title)
	} else {
		lines = append(lines, vault.Title(name))
	}
	if desc := strings.TrimSpace(db.Description); desc != "" {
		lines = append(lines, desc)
	}
	for _, p := range db.Properties {
		if strings.TrimSpace(p.Name) != "" {
			lines = append(lines, p.Name)
		}
		for _, opt := range p.Options {
			if strings.TrimSpace(opt.Name) != "" {
				lines = append(lines, opt.Name)
			}
		}
	}
	for _, v := range db.Views {
		if strings.TrimSpace(v.Name) != "" {
			lines = append(lines, v.Name)
		}
	}
	for _, r := range db.InlineRows {
		if r == nil {
			continue
		}
		if r.Title != "" {
			lines = append(lines, r.Title)
		}
		for _, p := range db.Properties {
			if p.Type == database.PropTitle {
				continue
			}
			if s := database.FormatValue(p, r.ValueFor(p)); s != "" {
				lines = append(lines, s)
			}
		}
		if r.Body != "" {
			lines = append(lines, r.Body)
		}
	}
	const snapStart = "<!-- arcmd-db:snapshot:start -->"
	const snapEnd = "<!-- arcmd-db:snapshot:end -->"
	if sIdx := strings.Index(content, snapStart); sIdx >= 0 {
		rest := content[sIdx+len(snapStart):]
		if eIdx := strings.Index(rest, snapEnd); eIdx >= 0 {
			rest = rest[:eIdx]
		}
		if txt := strings.TrimSpace(rest); txt != "" {
			lines = append(lines, txt)
		}
	}
	return search.Extracted{Text: strings.Join(lines, "\n"), Icon: db.Icon}
}

func databasePlainText(store *database.Store) string {
	if store == nil {
		return ""
	}
	db := store.Database()
	if db == nil {
		return ""
	}
	var lines []string
	if strings.TrimSpace(db.Title) != "" {
		lines = append(lines, db.Title)
	}
	if desc := strings.TrimSpace(db.Description); desc != "" {
		lines = append(lines, desc)
	}
	for _, p := range db.Properties {
		if p.Name != "" {
			lines = append(lines, p.Name)
		}
	}
	for _, v := range db.Views {
		if v.Name != "" {
			lines = append(lines, v.Name)
		}
	}
	for _, rec := range store.Records() {
		if rec == nil {
			continue
		}
		var parts []string
		if rec.Title != "" {
			parts = append(parts, rec.Title)
		}
		for _, p := range db.Properties {
			if p.Type == database.PropTitle {
				continue
			}
			if s := database.FormatValue(p, rec.ValueFor(p)); s != "" {
				parts = append(parts, s)
			}
		}
		if len(parts) > 0 {
			lines = append(lines, strings.Join(parts, " "))
		}
	}
	return strings.Join(lines, "\n")
}
