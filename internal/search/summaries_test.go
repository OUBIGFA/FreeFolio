package search

import (
	"os"
	"path/filepath"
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
