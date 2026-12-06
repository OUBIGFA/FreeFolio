package search

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSummariesKeepPropertyTagsAndLiveContent(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "Note.md"), []byte("old body"), 0600)
	ix, _ := RefreshToCache(nil, []Root{{Space: "s", Path: dir}}, "", func(n, s string) (Extracted, error) { return Extracted{Text: s, PropertyTags: []string{"work"}}, nil }, nil)
	got := ix.WithLive([]Live{{Space: "s", Path: "Note.md", Text: "new body", PropertyTags: []string{"live"}}}).Summaries("s")
	if len(got) != 1 || got[0].Snippet != "new body" || got[0].Tags[0] != "live" {
		t.Fatal(got)
	}
}

// A loaded index already owns the list metadata. Listing it must not reopen
// the backing text file, which a concurrent refresh may have replaced.
func TestCachedSummariesNeedNoBodyReads(t *testing.T) {
	oldBudget := inlineTextBudget
	inlineTextBudget = 256
	t.Cleanup(func() { inlineTextBudget = oldBudget })
	root, cache := t.TempDir(), filepath.Join(t.TempDir(), "search-cache.bin")
	write(t, root, "Note.md", "Cached summary\n"+strings.Repeat("正文", 2000))
	write(t, root, "Empty.md", "")
	ix, _ := RefreshToCache(nil, []Root{{Space: "work", Path: root}}, cache, func(_, text string) (Extracted, error) {
		return Extracted{Text: text, PropertyTags: []string{"chosen"}}, nil
	}, nil)
	before := ix.Summaries("work")
	loaded, err := LoadCache(cache)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(cache, cache+".old"); err != nil {
		t.Fatal(err)
	}
	if got := loaded.Summaries("work"); len(got) != 2 || !reflect.DeepEqual(got, before) {
		t.Fatalf("cached list depends on body storage: before=%+v after=%+v", before, got)
	}
	if got := loaded.WithLive([]Live{{Space: "work", Path: "Note.md", Text: "Edited summary", PropertyTags: []string{"edited"}}}).Summaries("work"); len(got) != 2 || got[1].Snippet != "Edited summary" || !reflect.DeepEqual(got[1].Tags, []string{"edited"}) {
		t.Fatalf("live summary did not override cached metadata: %+v", got)
	}
}

func TestIncrementalSummaryKeepsUnchangedTags(t *testing.T) {
	root, cache := t.TempDir(), filepath.Join(t.TempDir(), "search-cache.bin")
	write(t, root, "Keep.md", "Keep summary")
	write(t, root, "Change.md", "Old body")
	extract := func(_, text string) (Extracted, error) {
		return Extracted{Text: text, PropertyTags: []string{"work"}}, nil
	}
	roots := []Root{{Space: "work", Path: root}}
	ix, _ := RefreshToCache(nil, roots, cache, extract, nil)
	write(t, root, "Change.md", "Changed body and length")
	ix, changed := RefreshToCache(ix, roots, cache, extract, nil)
	if !changed {
		t.Fatal("changed file was not refreshed")
	}
	for _, item := range ix.Summaries("work") {
		if !reflect.DeepEqual(item.Tags, []string{"work"}) || item.Snippet == "" {
			t.Fatalf("incremental refresh lost list metadata: %+v", item)
		}
	}
}

// Measure both restoring the existing disk cache and reusing its list data.
func BenchmarkCachedNoteList(b *testing.B) {
	root, cache := b.TempDir(), filepath.Join(b.TempDir(), "search-cache.bin")
	for i := range 512 {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("Note-%04d.md", i)), []byte("Cached summary\n"+strings.Repeat("Content ", 2048)), 0600); err != nil {
			b.Fatal(err)
		}
	}
	ix, _ := RefreshToCache(nil, []Root{{Space: "work", Path: root}}, cache, func(_, text string) (Extracted, error) {
		return Extracted{Text: text, PropertyTags: []string{"work"}}, nil
	}, nil)
	b.Run("Restore", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			loaded, err := LoadCache(cache)
			if err != nil || len(loaded.Summaries("work")) != 512 {
				b.Fatal("cache restore failed", err)
			}
		}
	})
	b.Run("Reuse", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if len(ix.Summaries("work")) != 512 {
				b.Fatal("cached list lost notes")
			}
		}
	})
}
