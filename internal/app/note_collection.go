package app

import (
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/mdz"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// exportNotes keeps original note paths in a portable collection. Local images
// and linked non-note files are bundled; references to other notes stay links.
func (p *navigationPanel) exportNotes(paths []string) (string, error) {
	sp := p.host.navigationSpace()
	if sp == nil || sp.IsExternal() {
		return "", fmt.Errorf("select a regular workspace")
	}
	live := p.host.navigationLiveSources(paths)
	return exportNoteCollection(sp, paths, live)
}

func exportNoteCollection(sp *space.Space, paths []string, live map[string]string) (string, error) {
	var files []mdz.File
	seen := map[string]bool{}
	var index strings.Builder
	index.WriteString("# Notes\n\n")
	for _, rel := range paths {
		if !vault.IsMarkdown(rel) {
			return "", fmt.Errorf("collection export requires Markdown notes: %s", rel)
		}
		raw, ok := live[rel]
		var err error
		if !ok {
			raw, err = readFile(sp, rel)
		}
		if err != nil {
			return "", err
		}
		doc := editor.ImportMarkdown(raw)
		source := &document{space: sp, rel: rel}
		refs := map[string]bool{}
		doc.MapImages(func(ref string) string { refs[ref] = true; return ref })
		doc.MapFileLinks(func(ref string) string {
			if !vault.IsMarkdown(ref) {
				refs[ref] = true
			}
			return ref
		})
		mapping := map[string]string{}
		for ref := range refs {
			u, e := url.Parse(ref)
			if e != nil {
				return "", e
			}
			if ref == "" || u.Scheme != "" && u.Scheme != "file" || u.Host != "" || strings.HasPrefix(ref, "#") {
				continue
			}
			full, e := source.localImage(ref)
			if e != nil {
				return "", e
			}
			info, e := os.Stat(full)
			if e != nil {
				return "", e
			}
			if !info.Mode().IsRegular() || info.Size() > mdz.MaxEntryBytes {
				return "", fmt.Errorf("invalid attachment: %s", ref)
			}
			data, e := os.ReadFile(full)
			if e != nil {
				return "", e
			}
			target, e := filepath.Rel(sp.Root, full)
			if e != nil || !filepath.IsLocal(target) {
				target = path.Join("assets", fmt.Sprintf("%d-%s", len(files), filepath.Base(full)))
			} else {
				target = filepath.ToSlash(target)
			}
			if !seen[target] {
				files = append(files, mdz.File{Path: target, Data: data})
				seen[target] = true
			}
			mapping[ref] = relativeAssetURL(path.Dir(rel), target)
		}
		next, err := copyDocumentText(rel, raw, mapping, mapping)
		if err != nil {
			return "", err
		}
		if !seen[rel] {
			files = append(files, mdz.File{Path: rel, Data: []byte(next)})
			seen[rel] = true
		}
		fmt.Fprintf(&index, "- [%s](<%s>)\n", vault.Title(rel), rel)
	}
	entry := "index.md"
	for seen[entry] {
		entry = "_" + entry
	}
	files = append(files, mdz.File{Path: entry, Data: []byte(index.String())})
	raw, err := mdz.Build(mdz.WriteOptions{Manifest: mdz.Manifest{Mode: mdz.ModeProject, EntryPoint: entry, Title: "Notes"}, Files: files})
	if err != nil {
		return "", err
	}
	rel, err := createNumbered(sp.Root, "", "Notes", vault.ExtMDZ, raw)
	if err != nil {
		return "", err
	}
	return vault.Resolve(sp.Root, rel)
}
