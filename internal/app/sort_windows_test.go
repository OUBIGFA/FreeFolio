package app

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestExplorerModifiedOrderInSidebarAndNoteList(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	second := time.Date(2025, 1, 2, 12, 0, 0, 0, time.UTC)
	for name, offset := range map[string]time.Duration{
		"Earlier.md": -time.Millisecond,
		"报告 2.md":    10 * time.Millisecond,
		"报告 3.md":    0,
		"报告 10.md":   999 * time.Millisecond,
		"Later.md":   time.Second,
	} {
		rel := path.Join("Writing", name)
		if err := writeNative(root(a), rel, "# note"); err != nil {
			t.Fatal(err)
		}
		at := second.Add(offset)
		if err := os.Chtimes(filepath.Join(root(a), filepath.FromSlash(rel)), at, at); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshSearch()
	a.navigation.selectFolder("Writing")
	settle(tt)
	if err := tt.Click("排序方式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("按修改时间（新→旧）"); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	// Explorer sorts by whole seconds. Its ascending numeric filename tie-break
	// is the same in both date directions, including at the second boundary.
	want := []string{"Later.md", "报告 2.md", "报告 3.md", "报告 10.md", "Earlier.md"}
	var tree []string
	for _, n := range a.childrenOf("Writing") {
		tree = append(tree, n.Name)
	}
	if !slices.Equal(tree, want) {
		t.Errorf("sidebar = %v, want %v", tree, want)
	}
	checkList := func(want []string) {
		t.Helper()
		var list []string
		for _, item := range a.navigation.items {
			list = append(list, path.Base(item.Path))
		}
		if !slices.Equal(list, want) {
			t.Errorf("note list = %v, want %v", list, want)
		}
	}
	checkList(want)
	a.navigation.sort = "oldest"
	settle(tt)
	checkList([]string{"Earlier.md", "报告 2.md", "报告 3.md", "报告 10.md", "Later.md"})
}
