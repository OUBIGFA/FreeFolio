package app

import (
	"fmt"
	"maps"
	"path"
	"strings"

	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/OUBIGFA/FreeFolio/internal/wiki"
)

// exportSnapshot captures UI-owned data before the background job starts.
// Reads of unopened source notes and attachment paths happen only in the job.
func (s *sectionPanel) exportSnapshot(source *document, content *model.Document) func() (*model.Document, map[string]string, error) {
	spaces := map[string]*space.Space{}
	var orderedSpaces []*space.Space
	known := map[place]bool{}
	live := map[place]*model.Document{}
	for _, sp := range append([]*space.Space{source.space}, s.host.spaces().Spaces...) {
		copySpace := *sp
		copySpace.ExternalFiles = maps.Clone(sp.ExternalFiles)
		if spaces[sp.ID] == nil {
			orderedSpaces = append(orderedSpaces, &copySpace)
		}
		spaces[sp.ID] = &copySpace
		for _, rel := range s.host.liveIndex().Paths(sp.ID) {
			known[place{sp.ID, rel}] = true
		}
	}
	for _, d := range s.host.residentDocuments() {
		if d.loadErr == nil && !d.isPDF() && !d.isMDZ() && !d.isDatabase() {
			key := place{d.space.ID, d.rel}
			known[key], live[key] = true, s.host.documentForExport(d).Clone()
		}
	}
	root := &document{space: spaces[source.space.ID], rel: source.rel}
	initial := content.Clone()
	return func() (*model.Document, map[string]string, error) {
		assets := map[string]string{}
		resolve := func(owner *document, target string) (*document, error) {
			if strings.HasPrefix(target, "/") {
				sp, rel, ok := qualifiedSection(owner, target, func(id string) *space.Space { return spaces[id] }, func(id, rel string) bool {
					if known[place{id, rel}] {
						return true
					}
					_, err := readFile(spaces[id], rel)
					return err == nil
				})
				if !ok {
					return nil, fmt.Errorf("section source not found: %s", target)
				}
				return &document{space: sp, rel: rel}, nil
			}
			for _, candidate := range []string{path.Join(path.Dir(owner.rel), target), strings.TrimPrefix(target, "/")} {
				for _, rel := range []string{candidate, candidate + ".md", candidate + ".markdown", candidate + ".arcmd"} {
					if !vault.IsText(rel) {
						continue
					}
					if known[place{owner.space.ID, rel}] {
						return &document{space: owner.space, rel: rel}, nil
					}
					if _, err := readFile(owner.space, rel); err == nil {
						return &document{space: owner.space, rel: rel}, nil
					}
				}
			}
			order := []*space.Space{owner.space}
			for _, sp := range orderedSpaces {
				if sp.ID != owner.space.ID {
					order = append(order, sp)
				}
			}
			for _, sp := range order {
				var match *document
				for key := range known {
					if key.space != sp.ID || !wiki.Same(vault.Title(key.rel), target) || !vault.IsText(key.rel) {
						continue
					}
					if match != nil {
						return nil, fmt.Errorf("ambiguous section source: %s", target)
					}
					match = &document{space: sp, rel: key.rel}
				}
				if match != nil {
					return match, nil
				}
			}
			return nil, fmt.Errorf("section source not found: %s", target)
		}
		var expand func(*document, []*model.Block, map[string]bool) ([]*model.Block, error)
		expand = func(owner *document, blocks []*model.Block, ancestors map[string]bool) ([]*model.Block, error) {
			var out []*model.Block
			for _, b := range blocks {
				if target, heading, ok := wiki.ParseSectionRef(b.URL); b.Kind == "image" && ok {
					d, err := resolve(owner, target)
					if err != nil {
						return nil, err
					}
					key := d.space.ID + "/" + d.rel + "#" + heading
					if ancestors[key] || len(ancestors) >= 8 {
						return nil, fmt.Errorf("cyclic or too deeply nested section: %s", b.URL)
					}
					doc := live[place{d.space.ID, d.rel}]
					if doc == nil {
						raw, err := readFile(d.space, d.rel)
						if err != nil {
							return nil, err
						}
						loaded := openDocument(d.space, d.rel, raw, false)
						if loaded.loadErr != nil {
							return nil, loaded.loadErr
						}
						doc = loaded.committedForRead().Clone()
						loaded.close()
						live[place{d.space.ID, d.rel}] = doc
					}
					section, _ := doc.NamedSection(heading)
					if section == nil {
						return nil, fmt.Errorf("section heading not found: %s", b.URL)
					}
					ancestors[key] = true
					children, err := expand(d, section.Blocks, ancestors)
					delete(ancestors, key)
					if err != nil {
						return nil, err
					}
					out = append(out, children...)
					continue
				}
				clone := b.Clone()
				clone.ID = model.NewID()
				var resourceErr error
				rebase := func(raw string) string {
					if raw == "" || isRemoteImage(raw) || strings.HasPrefix(raw, "data:") {
						return raw
					}
					full, err := owner.localImage(raw)
					if err != nil {
						resourceErr = err
						return raw
					}
					ref := attachmentReference(root.fullPath(), full)
					assets[ref] = full
					return ref
				}
				if owner.rel != root.rel || owner.space.ID != root.space.ID {
					if clone.Kind == "code" && (clone.Language == "excalidraw" || clone.Language == "whiteboard") {
						scene, err := whiteboard.Decode(clone.Text())
						if err != nil {
							return nil, err
						}
						for _, file := range scene.Files {
							if file.Path != "" {
								file.Path = rebase(file.Path)
							}
						}
						encoded, err := scene.Encode()
						if err != nil {
							return nil, err
						}
						clone.Runs = []model.Run{{Text: encoded}}
					}
					if clone.Kind == "image" {
						clone.URL = rebase(clone.URL)
					}
					// Code examples are literal source, not attachment references.
					if clone.Kind != "code" && clone.Kind != "raw" && clone.Kind != "math" {
						for i := range clone.Runs {
							run := &clone.Runs[i]
							if !run.Style.Code && !run.Style.Kbd && run.Style.Link == "" {
								run.Text = editor.MapInlinePictureURLs(run.Text, rebase)
							}
						}
					}
				}
				if resourceErr != nil {
					return nil, resourceErr
				}
				var err error
				clone.Children, err = expand(owner, clone.Children, ancestors)
				if err != nil {
					return nil, err
				}
				out = append(out, clone)
			}
			return out, nil
		}
		var err error
		initial.Blocks, err = expand(root, initial.Blocks, map[string]bool{})
		return initial, assets, err
	}
}
