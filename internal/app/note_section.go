package app

import (
	"errors"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/database"
	"github.com/OUBIGFA/FreeFolio/internal/editor/dbview"
	"maps"
	"path"
	"strings"

	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/search"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/wiki"
)

type sectionHost interface {
	liveSearchRevision() uint64
	dbFeature() *databaseFeature
	boardOptionsWith(*ui.Theme, *document) editor.BoardOptions
	documentForExport(*document) *model.Document
	spaces() *space.State
	liveIndex() *search.Index
	residentDocument(string, string) *document
	residentDocuments() []*document
	backgroundResult(func() func())
	imageResourceFor(*document, string) editor.ImageResource
	openAnywhere(string, string) bool
	activeDocument() *document
	knownNotePath(string, string) bool
}

type sectionSource struct {
	doc        *document
	stamp      int64
	loading    bool
	err        error
	generation uint64
}
type sectionPanel struct {
	resolved        map[string]place
	resolveRevision uint64
	rendered        map[string]sectionRender

	host     sectionHost
	sources  map[place]*sectionSource
	sequence uint64
}

type sectionRender struct {
	source   *document
	revision uint64
	doc      *model.Document
}

func (s *sectionPanel) resolve(source *document, ref string) (*space.Space, string, string, error) {
	target, heading, ok := wiki.ParseSectionRef(ref)
	if !ok || source == nil || source.space == nil {
		return nil, "", "", errors.New(i18n.T("无法读取引用章节"))
	}
	base := source.space
	revision := s.host.liveSearchRevision()
	if revision != s.resolveRevision {
		s.resolved = nil
		s.resolveRevision = revision
	}
	cacheKey := base.ID + "\x00" + path.Dir(source.rel) + "\x00" + target
	if key, ok := s.resolved[cacheKey]; ok {
		sp := s.host.spaces().Get(key.space)
		if sp != nil && s.host.knownNotePath(key.space, key.rel) {
			return sp, key.rel, heading, nil
		}
	}
	remember := func(sp *space.Space, rel string) (*space.Space, string, string, error) {
		if s.resolved == nil {
			s.resolved = map[string]place{}
		}
		s.resolved[cacheKey] = place{sp.ID, rel}
		return sp, rel, heading, nil
	}
	if strings.HasPrefix(target, "/") {
		if sp, rel, ok := qualifiedSection(source, target, s.host.spaces().Get, s.host.knownNotePath); ok {
			return remember(sp, rel)
		}
		return nil, "", "", errors.New(i18n.T("无法读取引用章节"))
	}
	for _, candidate := range []string{path.Join(path.Dir(source.rel), target), strings.TrimPrefix(target, "/")} {
		for _, rel := range []string{candidate, candidate + ".md", candidate + ".arcmd", candidate + ".markdown"} {
			if s.host.knownNotePath(base.ID, rel) {
				return remember(base, rel)
			}
		}
	}
	ix := s.host.liveIndex()
	ordered := []*space.Space{base}
	for _, sp := range s.host.spaces().Spaces {
		if sp.ID != base.ID {
			ordered = append(ordered, sp)
		}
	}
	for _, sp := range ordered {
		match := ""
		for _, rel := range ix.Paths(sp.ID) {
			if wiki.Same(vault.Title(rel), target) {
				if match != "" {
					return nil, "", "", errors.New(i18n.T("存在同名笔记，请使用完整路径"))
				}
				match = rel
			}
		}
		if match != "" {
			return remember(sp, match)
		}
	}
	return nil, "", "", errors.New(i18n.T("无法读取引用章节"))
}

func (s *sectionPanel) load(source *document, ref string) (editor.NoteSection, error) {
	sp, rel, heading, err := s.resolve(source, ref)
	if err != nil {
		return editor.NoteSection{}, err
	}
	key := place{sp.ID, rel}
	d := s.host.residentDocument(sp.ID, rel)
	var generation uint64
	if d == nil {
		if s.sources == nil {
			s.sources = map[place]*sectionSource{}
		}
		stamp := s.host.liveIndex().Modified(sp.ID, rel).UnixNano()
		cached := s.sources[key]
		if cached == nil || !cached.loading && cached.stamp != stamp {
			if cached != nil && cached.doc != nil {
				cached.doc.close()
			}
			s.sequence++
			cached = &sectionSource{stamp: stamp, loading: true, generation: s.sequence}
			s.sources[key] = cached
			copySpace := *sp
			copySpace.ExternalFiles = maps.Clone(sp.ExternalFiles)
			s.host.backgroundResult(func() func() {
				raw, e := readFile(&copySpace, rel)
				var loaded *document
				if e == nil {
					loaded = openDocument(&copySpace, rel, raw, false)
					e = loaded.loadErr
				}
				return func() {
					if s.sources[key] != cached {
						if loaded != nil {
							loaded.close()
						}
						return
					}
					cached.doc, cached.err, cached.loading = loaded, e, false
					for _, parent := range s.host.residentDocuments() {
						parent.ed.InvalidateSections()
					}
				}
			})
		}
		if cached.loading {
			return editor.NoteSection{Key: sp.ID + "/" + rel + "#" + heading}, errors.New(i18n.T("正在读取引用章节"))
		}
		if cached.err != nil {
			return editor.NoteSection{}, cached.err
		}
		d, generation = cached.doc, cached.generation
	}
	if d == nil || d.loadErr != nil {
		return editor.NoteSection{}, errors.New(i18n.T("无法读取引用章节"))
	}
	d.noteSourceText()
	revision := d.ed.Revision() + d.sourceVersion + generation
	cacheKey := sp.ID + "/" + rel + "#" + heading
	cached := s.rendered[cacheKey]
	section := cached.doc
	if cached.source != d || cached.revision != revision || section == nil {
		var doc *model.Document
		if d.sourceHasPendingEdits() {
			doc = editor.ImportMarkdown(d.preview)
		} else {
			doc = d.ed.Committed()
		}
		section, _ = doc.NamedSection(heading)
		if section == nil {
			return editor.NoteSection{}, errors.New(i18n.T("找不到引用标题"))
		}
		if s.rendered == nil {
			s.rendered = map[string]sectionRender{}
		}
		s.rendered[cacheKey] = sectionRender{d, revision, section}
	}

	return editor.NoteSection{Document: section, Key: sp.ID + "/" + rel + "#" + heading, Revision: revision, Options: editor.Options{
		LoadDatabase: func(target string) (*database.Store, dbview.Options, uint64, error) {
			return s.host.dbFeature().loadDatabaseFor(d, target)
		},
		DatabaseSnapshot: func(target, view string) string { return s.host.dbFeature().databaseSnapshotFor(d, target, view) },
		BoardOptions:     s.host.boardOptionsWith(documentTheme(false), d),
		LoadImage:        func(url string) editor.ImageResource { return s.host.imageResourceFor(d, url) },
		LoadNoteSection:  func(ref string) (editor.NoteSection, error) { return s.load(d, ref) },
	}}, nil
}

func (s *sectionPanel) open(source *document, ref string) {
	sp, rel, heading, err := s.resolve(source, ref)
	if err != nil {
		return
	}
	if s.host.openAnywhere(sp.ID, rel) {
		d := s.host.activeDocument()
		for _, b := range d.ed.Doc.Blocks {
			if b.Kind == "heading" && model.HeadingName(b.Text()) == model.HeadingName(heading) {
				d.ed.ScrollToBlock(b.ID)
				break
			}
		}
	}
}

func (s *sectionPanel) headings(source *document, target, query string) []editor.WikiItem {
	sp, rel, _, err := s.resolve(source, target+"#placeholder")
	if err != nil {
		return nil
	}
	var raw string
	if d := s.host.residentDocument(sp.ID, rel); d != nil {
		raw = editor.ExportMarkdown(d.committedForRead())
	} else {
		if cached := s.sources[place{sp.ID, rel}]; cached != nil && cached.doc != nil {
			raw = editor.ExportMarkdown(cached.doc.ed.Committed())
		} else {
			_, _ = s.load(source, target+"#placeholder")
			return nil
		}
	}
	var out []editor.WikiItem
	for _, b := range editor.ImportMarkdown(raw).Blocks {
		if b.Kind == "heading" && strings.Contains(strings.ToLower(b.Text()), strings.ToLower(query)) {
			out = append(out, editor.WikiItem{Name: target + "#" + b.Text()})
		}
	}
	return out
}

// clear releases source editors once their parent view is retired or disk
// events invalidate a source. Pending reads are discarded by identity checks.
func (s *sectionPanel) clear() {
	for _, source := range s.sources {
		if source.doc != nil {
			source.doc.close()
		}
	}
	s.sources, s.rendered = nil, nil
	s.resolved = nil
}

// Both live and frozen references must resolve within the named space.
func qualifiedSection(source *document, target string, get func(string) *space.Space, known func(string, string) bool) (*space.Space, string, bool) {
	sp := source.space
	rel := strings.TrimPrefix(target, "/")
	if strings.HasPrefix(rel, "/") {
		id, p, valid := strings.Cut(rel[1:], "/")
		if !valid || id == "" {
			return nil, "", false
		}
		sp, rel = get(id), p
	}
	if sp == nil || sp.IsExternal() || path.Clean(rel) != rel || rel == ".." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") {
		return nil, "", false
	}
	var pages []wiki.Page
	for _, p := range []string{rel, rel + ".md", rel + ".arcmd", rel + ".markdown", rel + ".mdx"} {
		if vault.IsText(p) && known(sp.ID, p) {
			pages = append(pages, wiki.Page{Space: sp.ID, Path: p, Title: vault.Title(p)})
		}
	}
	dest, ok := wiki.Resolve(pages, source.space.ID, source.rel, target)
	return sp, dest.Path, ok
}
