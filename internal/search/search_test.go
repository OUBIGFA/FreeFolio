package search

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// plain treats a file's content as its text, counting reads.
type plain struct{ reads int }

func (p *plain) extract(name, content string) (Extracted, error) {
	p.reads++
	if strings.Contains(content, "BROKEN") {
		return Extracted{}, errors.New("broken")
	}
	icon, _, _ := strings.Cut(content, "ICON:")
	if !strings.Contains(content, "ICON:") {
		icon = ""
	}
	return Extracted{Text: content, Icon: icon}, nil
}

func TestExplicitFilesDoNotScanTheirParents(t *testing.T) {
	root := t.TempDir()
	write(t, root, "chosen.md", "allowed text")
	write(t, root, "sibling.md", "private text")
	p := &plain{}
	files := vault.Files{"chosen.md": filepath.Join(root, "chosen.md")}
	ix := Refresh(nil, []Root{{Space: "external", Path: root, Files: files}}, p.extract)
	if ix.Len() != 1 || len(ix.Search("private", nil, 10)) != 0 || len(ix.Search("allowed", nil, 10)) != 1 {
		t.Fatal("collection included an unopened file")
	}
	ix = Refresh(ix, []Root{{Space: "external", Path: root, Files: vault.Files{}}}, p.extract)
	if ix.Len() != 0 {
		t.Fatal("empty collection scanned a directory")
	}
}

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshAndSearch(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	write(t, a, "Notes.arcmd", "Quiet writing\nA calm place to write.")
	write(t, a, "Journal/Day.md", "Nothing here")
	write(t, a, ".hidden/Secret.md", "calm")
	write(t, a, "image.png", "calm")
	write(t, a, "Bad.arcmd", "calm BROKEN")
	write(t, b, "Plan.arcmd", "Calm, calm, CALM.")
	p := &plain{}
	roots := []Root{{Space: "a", Path: a}, {Space: "b", Path: b}}
	ix := Refresh(nil, roots, p.extract)
	if ix.Len() != 3 || p.reads != 4 {
		t.Fatalf("indexed %d documents with %d reads, want 3 and 4", ix.Len(), p.reads)
	}
	hits := ix.Search("calm", nil, 10)
	if len(hits) != 2 {
		t.Fatalf("hits = %+v", hits)
	}
	// More matches first.
	if hits[0].Path != "Plan.arcmd" || hits[0].Space != "b" || hits[0].Count != 3 {
		t.Errorf("first hit = %+v", hits[0])
	}
	h := hits[1]
	if h.Path != "Notes.arcmd" || h.Snippet != "A calm place to write." || h.Snippet[h.Match[0]:h.Match[1]] != "calm" {
		t.Errorf("second hit = %+v, match %q", h, h.Snippet[h.Match[0]:h.Match[1]])
	}

	// Unchanged files are not read again; a changed one is.
	p.reads = 0
	later := time.Now().Add(time.Minute)
	write(t, a, "Journal/Day.md", "Calm now")
	os.Chtimes(filepath.Join(a, "Journal/Day.md"), later, later)
	os.Remove(filepath.Join(b, "Plan.arcmd"))
	ix = Refresh(ix, roots, p.extract)
	if p.reads != 2 { // Day.md, and Bad.arcmd, which never made it in
		t.Errorf("reads = %d, want 2", p.reads)
	}
	hits = ix.Search("calm", nil, 10)
	if len(hits) != 2 || hits[0].Path != "Notes.arcmd" || hits[1].Path != "Journal/Day.md" {
		t.Errorf("after refresh: %+v", hits)
	}
}

func TestSearchLiveAndLimits(t *testing.T) {
	a := t.TempDir()
	write(t, a, "Notes.arcmd", "saved words")
	p := &plain{}
	ix := Refresh(nil, []Root{{Space: "a", Path: a}}, p.extract)
	live := &Live{Space: "a", Path: "Notes.arcmd", Text: "unsaved words"}
	if hits := ix.Search("unsaved", live, 10); len(hits) != 1 {
		t.Errorf("live text not searched: %+v", hits)
	}
	if hits := ix.Search("saved words", live, 10); len(hits) != 1 || hits[0].Snippet != "unsaved words" {
		t.Errorf("indexed text searched in place of the live: %+v", hits)
	}
	// A document not yet indexed is searched too.
	fresh := &Live{Space: "a", Path: "New.arcmd", Text: "brand new"}
	if hits := ix.Search("brand", fresh, 10); len(hits) != 1 || hits[0].Path != "New.arcmd" {
		t.Errorf("new live document: %+v", hits)
	}
	if hits := ix.Search("w", nil, 10); hits != nil {
		t.Error("one ASCII letter searched")
	}
	if !Worth("字") || Worth(" a ") || !Worth("ab") {
		t.Error("Worth")
	}
	var empty *Index
	if empty.Search("words", nil, 10) != nil || empty.Len() != 0 {
		t.Error("nil index")
	}
}

func TestSnippet(t *testing.T) {
	long := strings.Repeat("前文", 30) + "\n第二行 关键词 在这里" + strings.Repeat("后", 80)
	q := []rune("关键词")
	count, first := find(long, q)
	if count != 1 {
		t.Fatal(count)
	}
	s, m := snip(long, first, len(q))
	if !strings.HasPrefix(s, "第二行 ") || !strings.HasSuffix(s, "…") || s[m[0]:m[1]] != "关键词" {
		t.Errorf("snippet %q, match %q", s, s[m[0]:m[1]])
	}
	s, m = snip(strings.Repeat("x", 40)+"hit", 40, 3)
	if !strings.HasPrefix(s, "…") || s[m[0]:m[1]] != "hit" {
		t.Errorf("cut start: %q", s)
	}
}

// Backlinks, tags and icons come from the same snapshot.
func TestLinksTagsAndIcons(t *testing.T) {
	a := t.TempDir()
	write(t, a, "Plan.arcmd", "🚀ICON:# Plan\nsee [[Notes]] #work")
	write(t, a, "Notes.arcmd", "# Notes\n[[notes]] self #work/2026 #idea")
	write(t, a, "Other.arcmd", "nothing #Idea")
	var p plain
	ix := Refresh(nil, []Root{{Space: "s", Path: a}}, p.extract)
	hits := ix.Backlinks("Notes", Live{Space: "s", Path: "Notes.arcmd"}, nil)
	if len(hits) != 1 || hits[0].Path != "Plan.arcmd" || hits[0].Snippet[hits[0].Match[0]:hits[0].Match[1]] != "[[Notes]]" {
		t.Fatalf("backlinks = %+v", hits)
	}
	live := &Live{Space: "s", Path: "Other.arcmd", Text: "now [[Notes|n]]"}
	if hits := ix.Backlinks("notes", Live{Space: "s", Path: "Notes.arcmd"}, live); len(hits) != 2 {
		t.Errorf("live backlink missing: %+v", hits)
	}
	if hits := ix.Tagged("#work", nil); len(hits) != 2 {
		t.Errorf("tagged work = %+v", hits)
	}
	tags := ix.Tags(nil)
	if len(tags) != 3 || tags[0].Name != "idea" || tags[0].Count != 2 {
		t.Errorf("tags = %+v", tags)
	}
	if ix.Icon("s", "Plan.arcmd") != "🚀" || ix.Icon("s", "Notes.arcmd") != "" {
		t.Error("icons")
	}
}

func TestSearchMultiAndDiskCache(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "A.md", "Alpha topic\nLater unrelated line\nBeta outcome")
	write(t, dir, "B.md", "First line\nAlpha and Beta together here")
	write(t, dir, "C.md", "Only Alpha here")

	p := &plain{}
	roots := []Root{{Space: "s", Path: dir}}
	ix, changed := RefreshChanged(nil, roots, p.extract)
	if !changed || ix.Len() != 3 || p.reads != 3 {
		t.Fatalf("initial RefreshChanged: changed=%v len=%d reads=%d", changed, ix.Len(), p.reads)
	}

	if !WorthMulti("a 发布") || WorthMulti("a b") {
		t.Fatal("WorthMulti failed")
	}
	hits := ix.SearchMulti("Beta Alpha", nil, 10)
	if len(hits) != 2 || hits[0].Path != "B.md" {
		t.Fatalf("expected co-occurring B.md first, got %+v", hits)
	}
	for _, h := range hits {
		sub := h.Snippet[h.Match[0]:h.Match[1]]
		if !strings.EqualFold(sub, h.Term) {
			t.Fatalf("invalid snippet match %q for term %q", sub, h.Term)
		}
	}
	// Literal Search must still reject out-of-order multi-keyword queries (for replace.go).
	if lit := ix.Search("Beta Alpha", nil, 10); len(lit) != 0 {
		t.Fatalf("literal Search unexpectedly matched out-of-order terms: %+v", lit)
	}

	// Save & reload disk cache; second RefreshChanged should perform zero disk reads.
	cachePath := filepath.Join(t.TempDir(), "search-cache.bin")
	if err := SaveCache(cachePath, ix); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("cache permissions = %o, want 0600", mode)
		}
	}
	loaded, err := LoadCache(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	p.reads = 0
	ix2, changed2 := RefreshChanged(loaded, roots, p.extract)
	if changed2 || p.reads != 0 || ix2.Len() != 3 {
		t.Fatalf("cached RefreshChanged: changed=%v reads=%d len=%d", changed2, p.reads, ix2.Len())
	}

	// Corrupt cache fails gracefully without erroring caller assumptions.
	if err := os.WriteFile(cachePath, []byte("BAD_DATA"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCache(cachePath); err == nil {
		t.Fatal("expected LoadCache to reject corrupt data")
	}
}

func TestBacklinksInvertedIndexMatchesOverlaysAndLive(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"Target.md": "# Target\n",
		"A.md":      "See [[target]] once.\n",
		"B.md":      "No link yet.\n",
		"C.md":      "Old [[Target|alias]] link.\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	roots := []Root{{Space: "s1", Path: dir}}
	var p plain
	ix := Refresh(nil, roots, p.extract)
	self := Live{Space: "s1", Path: "Target.md"}

	got := ix.Backlinks("Target", self, nil)
	if len(got) != 2 || got[0].Path != "A.md" || got[1].Path != "C.md" {
		t.Fatalf("base backlinks = %+v, want [A.md C.md]", got)
	}

	// Overlay adds a link in B.md, removes the link in C.md, and adds an extra doc D.md.
	over := ix.WithLive([]Live{
		{Space: "s1", Path: "B.md", Text: "Added [[TARGET#sec]] live.\n"},
		{Space: "s1", Path: "C.md", Text: "Link removed.\n"},
		{Space: "s1", Path: "D.md", Text: "Brand new [[Target]].\n"},
	})
	gotOver := over.Backlinks("Target", self, nil)
	if len(gotOver) != 3 || gotOver[0].Path != "A.md" || gotOver[1].Path != "B.md" || gotOver[2].Path != "D.md" {
		t.Fatalf("overlay backlinks = %+v, want [A.md B.md D.md]", gotOver)
	}

	// Explicit live parameter overrides an indexed entry cleanly.
	gotLive := over.Backlinks("Target", self, &Live{Space: "s1", Path: "A.md", Text: "Edited away.\n"})
	if len(gotLive) != 2 || gotLive[0].Path != "B.md" || gotLive[1].Path != "D.md" {
		t.Fatalf("live override backlinks = %+v, want [B.md D.md]", gotLive)
	}
}

func TestScopedBacklinksDiskCache(t *testing.T) {
	prev := inlineTextBudget
	inlineTextBudget = 1
	t.Cleanup(func() { inlineTextBudget = prev })
	first, second := t.TempDir(), t.TempDir()
	write(t, first, "Note.md", "First")
	write(t, second, "Note.md", "Second")
	write(t, first, "Local.md", "[[Note]] [[//second/Note]]")
	write(t, first, "Plain.md", "[[./Note.md]]")
	roots := []Root{{Space: "first", Path: first}, {Space: "second", Path: second}}
	cache := filepath.Join(t.TempDir(), "cache.bin")
	extract := func(name, body string) (Extracted, error) {
		ex := Extracted{Text: body}

		return ex, nil
	}
	check := func(ix *Index) {
		t.Helper()
		for i, space := range []string{"first", "second"} {
			hits := ix.Backlinks("Note", Live{Space: space, Path: "Note.md"}, nil)
			if len(hits) != 2-i || hits[0].Count != 1 || hits[0].Path != "Local.md" || i == 0 && hits[1].Path != "Plain.md" {
				t.Fatalf("%s: %+v", space, hits)
			}
		}
	}
	ix, _ := RefreshToCache(nil, roots, cache, extract, nil)
	check(ix)
	fromDisk, err := LoadCache(cache)
	if err != nil {
		t.Fatal(err)
	}
	check(fromDisk)
	write(t, second, "Extra.md", "Extra")
	refreshed, _ := RefreshToCache(fromDisk, roots, cache, extract, nil)
	check(refreshed)
}

func TestBacklinkCandidateIsolation(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Z/Note.md", "original")
	write(t, dir, "From.md", "[[Note]] [[Other]]")
	write(t, dir, "Other.md", "other")
	roots := []Root{{Space: "s", Path: dir}}
	var files plain
	ix := Refresh(nil, roots, files.extract)
	original := Live{Space: "s", Path: "Z/Note.md"}
	earlier := Live{Space: "s", Path: "A/Note.md"}
	other := Live{Space: "s", Path: "Other.md"}
	check := func(t *testing.T, idx *Index, dest Live, n int) {
		t.Helper()
		if hits := idx.Backlinks(vault.Title(dest.Path), dest, nil); len(hits) != n {
			t.Errorf("%s: hits %v, want %d", dest.Path, hits, n)
		}
	}
	check(t, ix, original, 1)
	over := ix.WithLive([]Live{earlier})
	check(t, over, original, 0)
	check(t, over, earlier, 1)
	check(t, ix, original, 1)
	check(t, ix, other, 1)
	check(t, ix, original, 1)
	write(t, dir, earlier.Path, "new")
	updated := Refresh(ix, roots, files.extract)
	check(t, updated, original, 0)
	check(t, updated, earlier, 1)
	check(t, ix, original, 1)
}
