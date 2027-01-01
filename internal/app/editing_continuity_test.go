package app

import (
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/search"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/wiki"
)

func TestMoveKeepsLockedReferenceAndLiveSection(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	dst := a.state.Add("Other", t.TempDir())
	const ref = "[[Bundle/Trip#Details|alias]]\n\n![[Bundle/Trip#Details]]\n\n[[Trip]]\n"
	for rel, data := range map[string]string{"Host.md": ref, "Locked.md": ref, "Bundle/Trip.md": "## Details\n\nInside\n", "Trip.md": "wrong"} {
		writeSpaceFile(t, sp.Root, rel, data)
	}
	locked := openDocument(sp, "Locked.md", ref, false)
	locked.toggleLock(a.prefs, a.savePrefs)
	a.refreshTree()
	if got := a.moveAcross(sp.ID, "Bundle", dst.ID, ""); got != "Bundle" {
		t.Fatal(got)
	}
	if got, _ := vault.Read(sp.Root, "Locked.md"); got != ref {
		t.Fatal(got)
	}
	got, err := vault.Read(sp.Root, "Host.md")
	target := "//" + dst.ID + "/Bundle/Trip#Details"
	// The original lexical tie-break picks Bundle/Trip, even for [[Trip]].
	if err != nil || !strings.Contains(got, target+"|alias") || !strings.Contains(got, "![["+target+"]]") ||
		!strings.Contains(got, "[[//"+dst.ID+"/Bundle/Trip]]") {
		t.Fatal(got, err)
	}
	source := openDocument(dst, "Bundle/Trip.md", "## Details\n\nInside\n", false)
	a.openDocs[place{dst.ID, source.rel}] = source
	source.ed.Engine.MapText(func(s string) string { return strings.ReplaceAll(s, "Inside", "draft") })
	host := openDocument(sp, "Host.md", got, false)
	section, err := a.sections.load(host, target)
	if err != nil || section.Document == nil || !strings.Contains(section.Document.PlainText(), "draft") {
		t.Fatalf("section %v %v", section, err)
	}
	doc, _, err := a.sections.exportSnapshot(host, host.committedForRead())()
	if err != nil || !strings.Contains(doc.PlainText(), "draft") {
		t.Fatal(err)
	}
}

func TestReloadSourceKeepsReverseSelectionAndUndoBase(t *testing.T) {
	a, tt := newTestApp(t)
	const old = "# Note\n\nedit"
	const prefix = "🌿 新增\n\n"
	writeSpaceFile(t, root(a), "Source.md", old)
	a.open("Source.md")
	a.toggleSource()
	tt.Frame()
	if err := tt.Click("Markdown 源码编辑区"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyEnd)
	for range 4 {
		tt.Key(ui.Shift, ui.KeyLeft)
	}
	tt.Frame()
	writeSpaceFile(t, root(a), "Source.md", prefix+old)
	a.checkDisk()
	tt.Frame()
	d := a.doc
	end := len([]rune(prefix + old))
	if !d.sourceFocused || d.sourceCaret != end-4 || d.sourceSelStart != end-4 || d.sourceSelEnd != end {
		t.Fatalf("focus=%v start=%d end=%d caret=%d want [%d,%d]", d.sourceFocused, d.sourceSelStart, d.sourceSelEnd, d.sourceCaret, end-4, end)
	}
	tt.Type("替换")
	if d.preview != prefix+"# Note\n\n替换" {
		t.Fatal(d.preview)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.preview != prefix+old {
		t.Fatalf("undo lost the external update: %q", d.preview)
	}
}

func TestEscapedSearchTag(t *testing.T) {
	a, _ := newTestApp(t)
	for _, prefix := range []string{"", "![[Note#Part]]\n\n", "whiteboard\n\n"} {
		raw := prefix + "🌿 \\#abc #real"
		x, err := extractText("a.md", raw)
		if err != nil {
			t.Fatal(err)
		}
		d := openDocument(a.state.ActiveSpace(), "a.md", raw, false)
		for _, text := range []string{x.Text, d.plainText()} {
			if strings.Join(wiki.TagNames(text), ",") != "real" {
				t.Errorf("unexpected tags in %q: %v", text, wiki.TagNames(text))
			}
		}
	}
}

func TestEscapedSearchTagAcrossSaveAndCacheReload(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.NoAutosave = true
	const name = "Mixed.md"
	writeSpaceFile(t, root(a), name, "![[Note#Part]]\n\nwhiteboard\n\n🌿 \\#literalTag #diskTag\n")
	a.refreshSearch()
	check := func(ix *search.Index, want, stale string) {
		t.Helper()
		if len(ix.Tagged("literalTag", nil)) != 0 || len(ix.Tagged(stale, nil)) != 0 || len(ix.Tagged(want, nil)) != 1 {
			t.Fatalf("want only %q for %s, got %v", want, name, ix.Tags(nil))
		}
		if hits := ix.Search("literalTag", nil, 2); len(hits) != 1 || hits[0].Path != name {
			t.Fatalf("literal text no longer searchable: %+v", hits)
		}
	}
	reopen := func() *search.Index {
		t.Helper()
		ix, err := search.LoadCache(a.searchCachePath())
		if err != nil {
			t.Fatal(err)
		}
		return ix
	}
	check(reopen(), "diskTag", "draftTag")
	a.open(name)
	a.toggleSource()
	tt.Frame()
	a.doc.preview = strings.Replace(a.doc.preview, "#diskTag", "#draftTag", 1)
	tt.Frame()
	check(a.liveIndex(), "draftTag", "diskTag")
	check(reopen(), "diskTag", "draftTag")
	a.toggleSource()
	tt.Frame()
	check(a.liveIndex(), "draftTag", "diskTag")
	if err := a.doc.save(); err != nil {
		t.Fatal(err)
	}
	check(a.liveIndex(), "draftTag", "diskTag")
	a.refreshSearch()
	check(reopen(), "draftTag", "diskTag")
}

func TestReloadKeepsCaretAndComposition(t *testing.T) {
	a, tt := newTestApp(t)
	writeSpaceFile(t, root(a), "Note.md", "# 标题\n\n编辑处ABC\n\n后文\n")
	a.open("Note.md")
	focusDocument(a, tt)
	e := a.doc.ed
	at := strings.Index(e.Text(), "ABC")
	pos := len([]rune(e.Text()[:at])) + 3
	e.SetSelection(pos, pos)
	writeSpaceFile(t, root(a), "Note.md", "# 长标题\n\n新增🌿\n\n编辑处ABC\n\n后文\n")
	a.checkDisk()
	tt.Frame()
	if !a.doc.ed.Focused() || a.doc.ed.Caret != pos+6 {
		t.Fatalf("focus=%v caret=%d old=%d", a.doc.ed.Focused(), a.doc.ed.Caret, pos)
	}
	tt.Type("XYZ")
	if !strings.Contains(a.doc.ed.Text(), "ABCXYZ") {
		t.Fatal(a.doc.ed.Text())
	}
	if err := a.doc.save(); err != nil {
		t.Fatal(err)
	}
	tt.Compose("pinyin", 6)
	writeSpaceFile(t, root(a), "Note.md", "changed\n")
	a.checkDisk()
	tt.Frame()
	if !a.doc.ed.Composing() {
		t.Fatal("preedit lost")
	}
	tt.Type("拼音")
	tt.Frame()
	if !a.doc.conflict || !strings.Contains(a.doc.ed.Text(), "拼音") {
		t.Fatal(a.doc.conflict, a.doc.ed.Text())
	}
}

func TestOneBotDisabledButtonKeepsIME(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	if err := tt.Click("问题"); err != nil {
		t.Fatal(err)
	}
	tt.Compose("zhao", 4)
	b, ok := tt.Find("发送 (Enter)")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	tt.Frame()
	if a.qa.input != "" {
		t.Fatal(a.qa.input)
	}
	tt.Type("找")
	if a.qa.input != "找" {
		t.Fatal(a.qa.input)
	}
}
