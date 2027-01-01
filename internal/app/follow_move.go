package app

import (
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/comments"
	"github.com/OUBIGFA/FreeFolio/internal/database"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/editor/dbview"
	"github.com/OUBIGFA/FreeFolio/internal/history"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/wiki"
)

// Resolve against the old tree before picking the shortest unambiguous new
// reference. A moved source may also need to rebase a link to a stationary page.
func (lk *linkFeature) followMove(sp *space.Space, from, to string) {
	if from == to || sp.IsExternal() {
		return
	}
	moves := vault.MovesIn(sp.Root, to, from).Back()
	m := database.Moved{Moves: moves, Titles: map[string]string{}}
	if vault.IsDatabase(from) {
		m.Titles[vault.Title(from)] = to
	}
	for _, p := range moves {
		if err := history.Move(sp.Root, p.From, p.To); err != nil {
			lk.host.notify("更新 %s 的双链失败；%v", p.From, err)
		}
		// followOpen handles the primary move, including its comments.
		if p.From != from {
			if err := comments.MoveDir(sp.Root, p.From, sp.Root, p.To); err != nil {
				lk.host.notify("移动批注失败，%v", err)
			}
		}
	}
	lk.followReferences(sp, sp, m)
}
func (h *appRelationHost) FollowRows(dbRel string, refs map[string]string) {
	if len(refs) == 0 {
		return
	}
	h.app.links.followReferences(h.sp, h.sp, database.Moved{Records: map[string]map[string]string{dbRel: refs, vault.Title(dbRel): refs, strings.TrimSuffix(dbRel, vault.ExtDatabase): refs}})
}
func (lk *linkFeature) followReferences(sp, dst *space.Space, m database.Moved) {
	before, after := wiki.Catalog{}, wiki.Catalog{}
	var pages []wiki.Page
	moved := func(p wiki.Page) wiki.Page {
		if p.Space == sp.ID {
			if dest, ok := m.Moves.Path(p.Path); ok {
				p.Space, p.Path, p.Title = dst.ID, dest, vault.Title(dest)
			}
		}
		return p
	}
	seen := map[place]bool{}
	back := m.Moves.Back()
	add := func(p wiki.Page) {
		if p.Space == dst.ID {
			if old, ok := back.Path(p.Path); ok {
				p.Space, p.Path, p.Title = sp.ID, old, vault.Title(old)
			}
		}
		k := place{p.Space, p.Path}
		if seen[k] {
			return
		}
		seen[k] = true
		before.Add(p)
		after.Add(moved(p))
		pages = append(pages, p)
	}
	for _, mv := range m.Moves {
		if vault.IsDocument(mv.From) {
			add(wiki.Page{Space: sp.ID, Path: mv.From, Title: vault.Title(mv.From)})
		}
	}
	lk.eachDoc(func(s *space.Space, n *vault.Node) bool {
		add(wiki.Page{Space: s.ID, Path: n.Path, Title: n.Title()})
		return true
	})
	for _, d := range lk.host.residentDocuments() {
		if d.space != nil {
			add(wiki.Page{Space: d.space.ID, Path: d.rel, Title: vault.Title(d.rel)})
		}
	}
	var databases []relationSource
	if sp == dst {
		databases = lk.relationSources(sp, pages, &m)
	}
	changed := 0
	var skipped []string
	for _, src := range pages {
		next := moved(src)
		s := lk.host.spaces().Get(next.Space)
		if s == nil || s.IsExternal() || vault.IsMDZ(next.Path) || vault.IsPDF(next.Path) {
			continue
		}
		db := vault.IsDatabase(next.Path)
		if db && (s != sp || sp != dst) || !db && !vault.IsText(next.Path) {
			continue
		}
		d := lk.host.residentDocument(src.Space, src.Path)
		if d == nil {
			d = lk.host.residentDocument(s.ID, next.Path)
		}
		resident := d != nil
		var keys map[string]map[string]string
		if !db && s == sp && vault.IsMarkdown(src.Path) {
			keys = relationKeys(databases, src.Path)
		}
		if !db && len(m.Moves) == 0 && len(keys) == 0 {
			continue
		}
		if !resident {
			text, err := readFile(s, next.Path)
			if err != nil {
				continue
			}
			if db {
				// Resolve the schema at its old path, then read the records at
				// their new location only if this schema actually changed.
				schema, err := database.DecodeDatabaseMarkdown(text)
				if err != nil || !schema.Follow(src.Path, m) {
					continue
				}
				store := database.NewStore(s.Root, next.Path, schema)
				store.MarkSourceText(text)
				if _, err = store.Refresh(nil); err != nil {
					lk.host.notify("更新 %s 的双链失败；%v", next.Path, err)
					continue
				}
				d = &document{space: s, rel: next.Path, diskText: text, dbView: dbview.NewState(store), dbDirtySnapshot: true}
			} else {
				if !strings.Contains(text, "[[") && !strings.Contains(text, "arcmd-db:view") &&
					!strings.Contains(text, "](") && !strings.Contains(text, "]:") &&
					!strings.Contains(text, "\"link\"") && !strings.Contains(text, "\"url\"") && len(keys) == 0 {
					continue
				}
				d = openDocument(s, next.Path, text, false)
			}
		}
		if savedDocumentLock(lk.host.preferences(), src.Space, src.Path) || savedDocumentLock(lk.host.preferences(), next.Space, next.Path) || d.ed != nil && d.ed.Locked {
			skipped = append(skipped, next.Path)
			continue
		}
		if d.sourceComposing || d.boardLoading || d.loadErr != nil || d.saveErr != nil || d.conflict || d.missing || d.ed != nil && (d.ed.Composing() || d.ed.ReadOnly && !db && !d.isWhiteboard()) {
			continue
		}
		if db {
			if !d.isDatabase() {
				continue
			}
			if resident && !d.dbView.Store.Follow(s.Root, m) {
				continue
			}
			d.dbDirtySnapshot = true
		} else {
			rename := func(text string) string {
				links := wiki.Links(text)
				for i := len(links) - 1; i >= 0; i-- {
					l := links[i]
					dest, ok := before.Resolve(src.Space, src.Path, l.Target)
					if !ok {
						continue
					}
					updated := moved(dest)
					if len(m.Moves) == 0 {
						continue
					}
					if got, ok := after.Resolve(next.Space, next.Path, l.Target); ok && got == updated {
						continue
					}
					ref := updated.Title
					if got, ok := after.Resolve(next.Space, next.Path, ref); !ok || got != updated || strings.Contains(l.Target, "/") {
						ref = updated.Reference(after.Candidates(updated.Title), next.Space, next.Path)
					}
					if !wiki.Holds(ref) {
						continue
					}
					inner := text[l.Start+2 : l.End-2]
					cut := strings.IndexAny(inner, "#|")
					if cut < 0 {
						cut = len(inner)
					}
					text = text[:l.Start+2] + ref + text[l.Start+2+cut:]
				}
				return text
			}
			if d.source {
				d.syncSourceToModel()
			}
			if d.isWhiteboard() {
				if !lk.host.mapDocumentText(d, rename) {
					continue
				}
			} else {
				engine := d.ed.Engine
				version := engine.Version()
				err := engine.TryEdit(func() error {
					engine.Doc.MapProse(rename)
					followFileLinks(engine.Doc, src, next, before, m, sp.ID, rename, keys)
					engine.SetSelection(engine.Anchor, engine.Caret)
					return nil
				})
				if err != nil {
					lk.host.notify("更新 %s 的双链失败；%v", next.Path, err)
					continue
				}
				if version == engine.Version() {
					continue
				}
				d.refreshSourceFromModel()
			}
		}
		if err := history.Record(s.Root, next.Path, d.diskText, time.Now().Add(-time.Second), true); err != nil {
			lk.host.notify("更新 %s 的双链失败；%v", next.Path, err)
			continue
		}
		if !resident {
			// The kept version above is the restore point for this automatic
			// rewrite. Do not hide it behind a second post-rewrite snapshot.
			d.historyOff = true
			if err := d.save(); err != nil {
				lk.host.notify("更新 %s 的双链失败；%v", next.Path, err)
				continue
			}
		}
		changed++
	}
	if changed > 0 {
		if len(m.Moves) > 0 {
			lk.host.notify("已更新 %d 篇文档中指向「%s」的链接", changed, vault.Title(m.Moves[0].To))
		}
		lk.host.refreshSearch()
	}
	if len(skipped) > 0 {
		lk.host.notify("已跳过锁定的笔记，%s", strings.Join(skipped, "、"))
	}
}

// Resolve file URLs against the old source folder. Preserve fragments and
// never turn a cross-space file link into a path outside the space.
func followFileLinks(doc *model.Document, src, next wiki.Page, before wiki.Catalog, m database.Moved, spaceID string, rename func(string) string, keys map[string]map[string]string) {
	fileURL := func(raw string) string {
		if src.Space != spaceID || next.Space != spaceID || len(m.Moves) == 0 || raw == "" || strings.HasPrefix(raw, "/") {
			return raw
		}
		name, suffix := raw, ""
		if i := strings.IndexAny(raw, "?#"); i >= 0 {
			name, suffix = raw[:i], raw[i:]
		}
		if name == "" || strings.Contains(name, ":") {
			return raw
		}
		local, err := url.PathUnescape(name)
		if err != nil || strings.HasPrefix(local, "/") {
			return raw
		}
		rel := path.Join(path.Dir(src.Path), local)
		target, changed := m.Moves.Path(rel)
		if !changed && path.Dir(src.Path) == path.Dir(next.Path) {
			return raw
		}
		if !changed {
			p, ok := before.Resolve(src.Space, src.Path, "/"+rel)
			if !ok || p.Path != rel {
				return raw
			}
		}
		old, ok := slashRel(path.Dir(src.Path), rel)
		if !ok {
			return raw
		}
		now, ok := slashRel(path.Dir(next.Path), target)
		if !ok || old == now {
			return raw
		}
		return escapeImagePath(now) + suffix
	}
	doc.MapLinks(fileURL)
	// Image attachments in a moved source have already been relocated.
	if src == next {
		doc.MapImages(func(raw string) string {
			if _, _, section := wiki.ParseSectionRef(raw); section {
				return raw
			}
			return fileURL(raw)
		})
	}
	for _, l := range doc.Leaves() {
		b := l.Block
		if b.Kind == "image" {
			if _, _, ok := wiki.ParseSectionRef(b.URL); ok {
				if refs := wiki.Embeds(rename("![[" + b.URL + "]]")); len(refs) == 1 {
					b.URL = refs[0].Target + "#" + refs[0].Heading
				}
			}
		}
		for i, r := range b.Runs {
			if r.IsImage() {
				b.Runs[i].Image.URL = fileURL(r.Image.URL)
			}
		}
		if b.Kind != "raw" || src.Space != spaceID || next.Space != spaceID {
			continue
		}
		spec, snap, ok := editor.ParseDatabaseEmbed(b.Text())
		if !ok {
			continue
		}
		target := m.Target(spec.Target)
		if p, ok := before.Resolve(src.Space, src.Path, spec.Target); ok && vault.IsDatabase(p.Path) {
			to, moved := m.Moves.Path(p.Path)
			if moved || path.Dir(src.Path) != path.Dir(next.Path) {
				if rel, ok := slashRel(path.Dir(next.Path), to); ok {
					target = rel
				}
			}
		}
		if spec.Target != target {
			spec.Target = target
			b.Runs = []model.Run{{Text: editor.FormatDatabaseEmbed(spec, snap)}}
		}
	}
	if doc.Frontmatter != "" && src.Space == spaceID && next.Space == spaceID {
		fm := "---\n" + doc.Frontmatter + "\n---\n"
		out := database.FollowLinks(fm, m, keys)
		if out != fm {
			doc.Frontmatter = strings.TrimSuffix(strings.TrimPrefix(out, "---\n"), "\n---\n")
		}
	}
}

// Build relation maps from schemas, without rescanning the record folders.
func (lk *linkFeature) relationSources(sp *space.Space, pages []wiki.Page, m *database.Moved) []relationSource {
	stores := map[string]*database.Store{}
	var files []string
	for _, p := range pages {
		if p.Space != sp.ID {
			continue
		}
		rel, _ := m.Moves.Path(p.Path)
		if !vault.IsDatabase(rel) {
			if vault.IsMarkdown(rel) {
				files = append(files, rel)
			}
			continue
		}
		if d := lk.host.residentDocument(sp.ID, p.Path); d != nil && d.isDatabase() {
			stores[p.Path] = database.NewStore(sp.Root, p.Path, d.dbView.Store.SchemaSnapshot())
		} else if text, err := readFile(sp, rel); err == nil {
			if db, err := database.DecodeDatabaseMarkdown(text); err == nil {
				stores[p.Path] = database.NewStore(sp.Root, p.Path, db)
			}
		}
	}
	if m.Records == nil {
		m.Records = map[string]map[string]string{}
	}
	for rel, store := range stores {
		if refs := store.Retitled(m.Moves, files); len(refs) > 0 {
			m.Records[rel] = refs
			m.Records[strings.TrimSuffix(rel, vault.ExtDatabase)] = refs
			m.Records[vault.Title(rel)] = refs
		}
	}
	var sources []relationSource
	for rel, store := range stores {
		db := store.SchemaSnapshot()
		if db.Source.Type == database.SourceInline {
			continue
		}
		keys := map[string]map[string]string{}
		targets := db.RelatedTitles(rel, *m)
		for _, p := range db.Properties {
			if p.Type != database.PropRelation {
				continue
			}
			refs := targets[p.ID]
			if p.Relation == nil {
				refs = m.Records[rel]
			}
			if len(m.Moves) > 0 || len(refs) > 0 {
				keys[p.Key] = refs
			}
		}
		if len(keys) > 0 {
			sources = append(sources, relationSource{store.ResolveSourceDir(), db.Source.Type == database.SourceSpace || db.Source.Recursive, keys})
		}
	}
	return sources
}

type relationSource struct {
	dir       string
	recursive bool
	keys      map[string]map[string]string
}

func relationKeys(sources []relationSource, file string) map[string]map[string]string {
	var keys map[string]map[string]string
	for _, s := range sources {
		if s.dir != "" && !under(file, s.dir) || !s.recursive && parentDir(file) != s.dir {
			continue
		}
		if keys == nil {
			keys = map[string]map[string]string{}
		}
		for key, refs := range s.keys {
			if _, exists := keys[key]; exists {
				keys[key] = nil
			} else {
				keys[key] = refs
			}
		}
	}
	return keys
}
