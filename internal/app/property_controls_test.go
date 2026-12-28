package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
)

func TestPropertyTypesPersistPerSpace(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.NoAutosave = true
	id := addSpace(t, a, "Work", map[string]string{"One.md": "---\nscore:\n---\nBody", "Two.md": "---\nscore: 3\n---\nBody"})
	a.switchSpace(id)
	a.open("One.md")
	settle(tt)
	if err := tt.Click("属性类型 score · 文本"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("数字"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.prefs.PropertyTypes[id]["score"] != "number" {
		t.Fatal("type choice was not retained")
	}
	if a.doc.ed.Committed().Frontmatter != "score:" {
		t.Fatal("type choice rewrote value")
	}
	stored, err := a.prefStore.Load()
	if err != nil || stored.PropertyTypes[id]["score"] != "number" {
		t.Fatalf("type choice not persisted: %v", err)
	}
	if stored.PropertyTypes[a.state.Spaces[0].ID]["score"] != "" {
		t.Fatal("type leaked to another space")
	}
	a.open("Two.md")
	settle(tt)
	if !tt.HasText("数字") {
		t.Fatal("second note did not use space type")
	}
	if err := tt.Click("score"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("8.5")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !strings.Contains(a.doc.ed.Committed().Frontmatter, "score: 8.5") {
		t.Fatal("number did not commit")
	}
}

func TestPropertyTagExtractionForMarkdownAndNativeNotes(t *testing.T) {
	md := "---\ntags: [chosen, '#explicit']\ntag: legacy\naliases: [ignored]\n---\nBody #inline"
	native, err := editor.ImportMarkdown(md).Encode()
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"Note.md": md, "Note.arcmd": native} {
		extracted, err := extractText(name, content)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(extracted.PropertyTags, []string{"chosen", "explicit", "legacy"}) {
			t.Errorf("%s property tags: %v", name, extracted.PropertyTags)
		}
	}
}

func TestPropertyTagPickerUsesOwningSpace(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.NoAutosave = true
	id := addSpace(t, a, "Work", map[string]string{
		"Note.md":   "---\ntags: [selected]\n---\nBody #inline",
		"Other.md":  "---\ntags: [metadata, selected]\n---\nBody #bodytag",
		"Legacy.md": "---\ntag: legacy\naliases: [not-a-tag]\n---\nBody",
	})
	addSpace(t, a, "Private", map[string]string{"Other.md": "---\ntags: [elsewhere]\n---\n#foreign"})
	a.switchSpace(id)
	a.open("Note.md")
	a.refreshSearch()
	settle(tt)
	if err := tt.Click("tags"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	for _, label := range []string{"metadata", "legacy", "selected"} {
		if !tt.HasText(label) {
			t.Errorf("missing tag %s", label)
		}
	}
	if tt.HasText("elsewhere") || tt.HasText("foreign") {
		t.Fatal("foreign space tags leaked")
	}
	for _, unwanted := range []string{"inline", "bodytag", "elsewhere", "foreign", "not-a-tag"} {
		if slices.Contains(a.links.propertyTagsFor(a.doc), unwanted) {
			t.Errorf("property picker included %q", unwanted)
		}
	}
	if err := tt.Click("metadata"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if hits := a.liveIndex().Tagged("metadata", nil); len(hits) != 2 {
		t.Fatalf("unsaved tag missing: %+v; fm=%q text=%q dirty=%v", hits, a.doc.ed.Committed().Frontmatter, a.doc.plainText(), a.doc.dirty())
	}
	if len(a.liveIndex().Tagged("bodytag", nil)) != 1 {
		t.Fatal("inline tag search stopped working")
	}
	a.doc.ed.Engine.SetFrontmatter("tags: [fresh]\n")
	if tags := a.links.propertyTagsFor(a.doc); !slices.Contains(tags, "fresh") || slices.Contains(tags, "inline") {
		t.Fatalf("live property tags: %v", tags)
	}
	a.doc.ed.Undo()
	if slices.Contains(a.links.propertyTagsFor(a.doc), "fresh") {
		t.Fatal("undone property tag remained in picker")
	}
}

func TestReuseCustomPropertyTagsAcrossNotes(t *testing.T) {
	a, tt := newTestApp(t)
	id := addSpace(t, a, "Work", map[string]string{
		"Source.md": "---\nTags: [\"客户 A\", C++, 2026, \"a,b\"]\ntag:\n  - '旧 标签' # keep\n---\nBody #inline",
		"Target.md": "---\ntag: []\n---\nBody",
	})
	a.switchSpace(id)
	a.open("Target.md")
	a.refreshSearch()
	settle(tt)
	if err := tt.Click("tag"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	for _, value := range []string{"客户 A", "C++", "2026", "a,b", "旧 标签"} {
		if !tt.HasText(value) {
			t.Errorf("picker missing %q", value)
		}
	}
	if err := tt.Click("客户 A"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := rawPropertyTags(a.doc.ed.Committed().Frontmatter); !slices.Equal(got, []string{"客户 A"}) {
		t.Fatalf("reused tag = %q", got)
	}
}

func TestPropertyTagsRenameAndUndoWithProse(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.NoAutosave = true
	id := addSpace(t, a, "Work", map[string]string{"One.md": "---\n# kept\ntags: [work, other]\n---\nBody #work"})
	a.switchSpace(id)
	a.open("One.md")
	a.refreshSearch()
	settle(tt)
	a.renameTag("work", "renamed")
	if strings.Contains(a.doc.ed.Committed().Frontmatter, "work") || !strings.Contains(a.doc.ed.Text(), "#renamed") {
		t.Fatal("tag properties and body diverged")
	}
	a.doc.ed.Undo()
	if !strings.Contains(a.doc.ed.Committed().Frontmatter, "work") || !strings.Contains(a.doc.ed.Text(), "#work") {
		t.Fatal("tag rename was not one undo")
	}
}
