package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// Property tags must stay visible while composing, committing and autosaving
// body text, including when the footer switches between live and disk indexes.
func TestFooterPropertyTagsStayVisibleWhileTyping(t *testing.T) {
	a, tt := newTestApp(t)
	const name = "Note.md"
	const source = "---\ntitle:\ntag: []\ndescription:\n---\n\nBody text"
	if err := vault.Write(root(a), name, source); err != nil {
		t.Fatal(err)
	}
	a.refreshSearch()
	a.open(name)
	caretAtEnd(a, tt)
	// The background disk index still holds the note before its tags were set.
	a.doc.ed.Engine.SetFrontmatter("title:\ntag:\n  - AI\n  - Example\ndescription:")
	check := func(stage string) {
		t.Helper()
		tt.Frame()
		if !slices.Equal(a.doc.footer.tags, []string{"AI", "Example"}) {
			t.Fatalf("%s: footer tags %v; dirty=%v, composing=%v, text=%q", stage, a.doc.footer.tags, a.doc.dirty(), a.doc.ed.Composing(), a.doc.plainText())
		}
		for _, tag := range []string{"AI", "Example"} {
			if _, ok := tt.Find("标签 " + tag); !ok {
				t.Fatalf("%s: tag %s disappeared", stage, tag)
			}
		}
	}
	check("opened")
	saveSettle(tt)
	check("saved property edit before reindex")
	for range 2 {
		tt.Type("!")
		check("typed")
		tt.Compose("zhong", 5)
		if !a.doc.ed.Composing() {
			t.Fatal("input method did not start composing")
		}
		check("composing")
		tt.Compose("中文", 2)
		check("candidate changed")
		saveSettle(tt)
		check("saved during composition")
		tt.Type("中文")
		check("committed")
		saveSettle(tt)
		check("saved")
		a.refreshSearch()
		check("reindexed")
		tt.Compose("quxiao", 6)
		check("composing again")
		tt.Compose("", 0)
		if a.doc.ed.Composing() {
			t.Fatal("input method did not cancel composition")
		}
		check("cancelled")
	}
	// Removing tags must not revive the previous indexed values after saving.
	a.doc.ed.Engine.SetFrontmatter("title:\ntag: []\ndescription:")
	tt.Frame()
	saveSettle(tt)
	if len(a.doc.footer.tags) != 0 || tt.HasText("#AI") || tt.HasText("#Example") {
		t.Fatalf("saved removal restored stale tags: %v", a.doc.footer.tags)
	}
	a.doc.ed.Undo()
	check("undone removal")
	saveSettle(tt)
	check("saved undo")
}

// The footer of a long page rereads it once typing pauses, not at each
// keystroke; a short page's footer follows each one.
func TestFooterWaitsForTypingOnLongPage(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	long := "# Long\n\n" + strings.Repeat("Some words to make the page long enough.\n\n", 2000) + "#old"
	for name, md := range map[string]string{"Long.arcmd": long, "Short.arcmd": "# Short\n\n#old"} {
		doc := editor.ImportMarkdown(md)
		doc.ImportSource = ""
		text, _ := doc.Encode()
		vault.Write(root(a), name, text)
	}
	a.refreshTree()
	for _, c := range []struct {
		name string
		wait bool
	}{{"Long.arcmd", true}, {"Short.arcmd", false}} {
		a.open(c.name)
		focusDocument(a, tt)
		if !slices.Contains(a.doc.footer.tags, "old") {
			t.Fatal(c.name, "footer tags", a.doc.footer.tags)
		}
		a.doc.ed.SetSelection(0, 0)
		a.doc.ed.ReplaceText(nil, "#fresh ")
		tt.Frame()
		if got := slices.Contains(a.doc.footer.tags, "fresh"); got == c.wait {
			t.Fatal(c.name, "footer read the edit at once:", got)
		}
		tt.Advance(footerSettle)
		tt.Frame()
		tt.Frame()
		if !slices.Contains(a.doc.footer.tags, "fresh") {
			t.Fatal(c.name, "footer never read the edit", a.doc.footer.tags)
		}
	}
}

func TestFootnotesStayAtBottomBeforeBacklinks(t *testing.T) {
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "Target.md", "# Target\n\nBody[^n1]\n\n[^n1]: Bottom footnote\n\nTrailing paragraph\n"); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(root(a), "Linker.md", "# Linker\n\nSee [[Target]]\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.refreshSearch()
	a.open("Target.md")
	tt.SetSize(1100, 900)
	tt.Frame()
	tt.Frame()

	backlinksRect, ok := tt.Find("反向链接 · 1")
	if !ok {
		t.Fatalf("expected backlinks section, texts=%q", tt.Texts())
	}
	if !a.doc.ed.HasFootnotes() {
		t.Fatal("expected editor HasFootnotes() to be true")
	}
	// Scroll to bottom so footnote section & backlinks are in view and check relative Y.
	a.doc.ed.Scroll.Y = 9999
	tt.Frame()
	tt.Frame()
	backlinksRect, ok = tt.Find("反向链接 · 1")
	if !ok {
		t.Fatalf("expected backlinks after scroll, texts=%q", tt.Texts())
	}
	docBounds, okDoc := tt.Find("文档")
	if !okDoc {
		t.Fatal("missing document surface")
	}
	fnTopOnScreen := docBounds.Y + a.doc.ed.FootnoteSectionTop() - a.doc.ed.Scroll.Y
	if fnTopOnScreen >= backlinksRect.Y {
		t.Fatalf("footnote section top (%v) must appear before backlinks (%v)", fnTopOnScreen, backlinksRect.Y)
	}
}
