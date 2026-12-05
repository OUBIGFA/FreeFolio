package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSectionReferenceUsesLiveSourceAndRelativePath(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Folder/Source.md", "# Source\n\n## Part\n\nold\n\n## Next\n\nkeep out\n"); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(sp.Root, "Folder/Target.md", "![[Source#Part]]\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Folder/Source.md")
	source := a.doc
	a.openDocs[place{sp.ID, source.rel}] = source
	source.ed.Engine.MapText(func(s string) string { return strings.ReplaceAll(s, "old", "new live") })
	target := openDocument(sp, "Folder/Target.md", "![[Source#Part]]\n", false)
	section, err := a.sections.load(target, "Source#Part")
	if err != nil {
		t.Fatal(err)
	}
	if section.Document == nil || section.Document.PlainText() != "Part\nnew live" {
		t.Fatalf("section %+v", section.Document)
	}
}

func TestSectionExportFreezesLiveContentAndRebasesResources(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Parts/Source.md", "## Part\n\nold\n\n![photo](photo.png)\n"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sp.Root, "Parts", "photo.png"), []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	source := openDocument(sp, "Parts/Source.md", "## Part\n\nlive\n\n![photo](photo.png)\n", false)
	a.openDocs[place{sp.ID, source.rel}] = source
	target := openDocument(sp, "Target.md", "![[Source#Part]]\n", false)
	expand := a.sections.exportSnapshot(target, target.committedForRead())
	source.ed.Engine.MapText(func(s string) string { return strings.ReplaceAll(s, "live", "later") })
	doc, assets, err := expand()
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.PlainText(); !strings.Contains(got, "live") || strings.Contains(got, "later") {
		t.Fatal(got)
	}
	if assets["Parts/photo.png"] != filepath.Join(sp.Root, "Parts", "photo.png") {
		t.Fatal(assets)
	}
	if target.ed.Doc.Blocks[0].URL != "Source#Part" {
		t.Fatal("changed source reference")
	}
}

func TestSectionExportRejectsCyclesAndMissingHeadings(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	d := openDocument(sp, "Cycle.md", "## Part\n\n![[Cycle#Part]]\n", false)
	a.openDocs[place{sp.ID, d.rel}] = d
	if _, _, err := a.sections.exportSnapshot(d, d.committedForRead())(); err == nil {
		t.Fatal("cycle accepted")
	}
	d.ed.Engine.ReplaceDocument(editor.ImportMarkdown("![[Cycle#Missing]]\n"))
	if _, _, err := a.sections.exportSnapshot(d, d.committedForRead())(); err == nil {
		t.Fatal("missing section accepted")
	}
}

func TestSectionExportPreservesPictureSyntaxInCode(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	text := "## Part\n\n```markdown\n![example](missing.png)\n```\n\nInline `![example](missing.png)`\n"
	if err := vault.Write(sp.Root, "Parts/Examples.md", text); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	target := openDocument(sp, "Target.md", "![[Parts/Examples#Part]]\n", false)
	doc, assets, err := a.sections.exportSnapshot(target, target.committedForRead())()
	if err != nil {
		t.Fatalf("code example was resolved as an attachment: %v", err)
	}
	if len(assets) != 0 || strings.Count(editor.ExportMarkdown(doc), "![example](missing.png)") != 2 {
		t.Fatalf("code examples changed: assets=%v, text=%s", assets, editor.ExportMarkdown(doc))
	}
}

func TestSectionRenameKeepsHeadingAndUndo(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	d := openDocument(sp, "Target.md", "![[Source#Part|Label]]\n", false)
	a.doc = d
	a.links.relink("Source", "Renamed", map[string]bool{sp.ID: true})
	if got := editor.ExportMarkdown(d.ed.Doc); !strings.Contains(got, "![[Renamed#Part|Label]]") {
		t.Fatalf("reference did not follow rename: %s", got)
	}
	d.ed.Engine.Undo()
	if got := editor.ExportMarkdown(d.ed.Doc); !strings.Contains(got, "![[Source#Part|Label]]") {
		t.Fatal(got)
	}
}

func TestSectionReferenceRefreshesPendingSourceEdits(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	source := openDocument(sp, "Source.md", "## Part\n\nold\n", false)
	a.openDocs[place{sp.ID, source.rel}] = source
	target := openDocument(sp, "Target.md", "![[Source#Part]]\n", false)
	if _, err := a.sections.load(target, "Source#Part"); err != nil {
		t.Fatal(err)
	}
	source.source, source.sourceInit = true, true
	source.sourceSynced = editor.ExportMarkdown(source.ed.Doc)
	source.preview = "## Part\n\nchanged in source\n"
	section, err := a.sections.load(target, "Source#Part")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(section.Document.PlainText(), "changed in source") {
		t.Fatal(section.Document.PlainText())
	}
	items := a.sections.headings(target, "Source", "Part")
	if len(items) != 1 {
		t.Fatal(items)
	}
}
