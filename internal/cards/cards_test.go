package cards

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/wiki"
)

func TestFormatAndParseRoundTrip(t *testing.T) {
	created := time.Date(2026, 12, 10, 11, 0, 0, 0, time.FixedZone("CST", 8*3600))
	in := Card{
		ID:      "k8f2a1b0",
		Kind:    KindQuote,
		Title:   "费曼学习法的核心: 简化",
		Tags:    []string{"学习方法", "认知", "学习方法"},
		Created: created,
		Source: Source{
			Kind:    SourceEPUB,
			Path:    "书库/认知觉醒.epub",
			Locator: "chapter=4",
			Label:   "《认知觉醒》第 5 章",
		},
		Body:      "用自己的话把概念讲给外行听。\n\n![示意图](assets/feynman.png)\n",
		ExtraYAML: "custom_key: keep-me",
	}

	raw := Format(in)
	got := Parse("卡片/费曼学习法的核心.md", raw, created)

	if got.ParseError != "" {
		t.Fatalf("unexpected ParseError: %s", got.ParseError)
	}
	if got.ID != in.ID || got.Kind != KindQuote || got.Title != in.Title {
		t.Fatalf("identity mismatch: %+v", got)
	}
	if len(got.Tags) != 2 || got.Tags[0] != "学习方法" || got.Tags[1] != "认知" {
		t.Fatalf("tags mismatch: %+v", got.Tags)
	}
	if got.Source != in.Source {
		t.Fatalf("source mismatch:\ngot:  %+v\nwant: %+v", got.Source, in.Source)
	}
	if !got.Created.Equal(created) {
		t.Fatalf("created mismatch: %v vs %v", got.Created, created)
	}
	if got.CoverImage != "assets/feynman.png" {
		t.Fatalf("cover image = %q", got.CoverImage)
	}
	if !strings.Contains(got.ExtraYAML, "custom_key: keep-me") {
		t.Fatalf("extra YAML lost: %q", got.ExtraYAML)
	}
	if !strings.Contains(got.Body, "用自己的话") {
		t.Fatalf("body mismatch: %q", got.Body)
	}
}

func TestParseMalformedFrontmatterFallsBackGracefully(t *testing.T) {
	raw := "---\ntitle: broken without closing fence\nbody text"
	got := Parse("卡片/损坏卡片.md", raw, time.Now())
	if got.ParseError == "" {
		t.Fatalf("expected ParseError for unclosed frontmatter")
	}
	if got.Title != "损坏卡片" {
		t.Fatalf("fallback title = %q, want 损坏卡片", got.Title)
	}
}

func TestInferKind(t *testing.T) {
	if k := InferKind("![图](a.png)", Source{}); k != KindImage {
		t.Fatalf("image only = %q", k)
	}
	if k := InferKind("![图](a.png)\n说明文字", Source{}); k != KindMixed {
		t.Fatalf("image + text = %q", k)
	}
	if k := InferKind("原文摘录", Source{Kind: SourceEPUB, Path: "a.epub"}); k != KindQuote {
		t.Fatalf("epub quote = %q", k)
	}
	if k := InferKind("", Source{Kind: SourceURL, URL: "https://example.com"}); k != KindLink {
		t.Fatalf("url link = %q", k)
	}
	if k := InferKind("纯文字笔记", Source{}); k != KindText {
		t.Fatalf("text = %q", k)
	}
}

func TestStoreSaveRefreshQueryAndSourceRename(t *testing.T) {
	root := t.TempDir()

	c1, _, err := Save(root, Card{
		Title: "认知觉醒摘录",
		Tags:  []string{"阅读", "认知"},
		Source: Source{
			Kind:    SourceEPUB,
			Path:    "书库/认知觉醒.epub",
			Locator: "chapter=5",
			Label:   "《认知觉醒》第 6 章",
		},
		Body: "元认知是人类独有的能力。",
	})
	if err != nil {
		t.Fatalf("save c1: %v", err)
	}
	c2, _, err := Save(root, Card{
		Title: "认知觉醒第一章",
		Tags:  []string{"阅读"},
		Source: Source{
			Kind:    SourceEPUB,
			Path:    "书库/认知觉醒.epub",
			Locator: "chapter=1",
			Label:   "《认知觉醒》第 2 章",
		},
		Body: "大脑的三重结构。",
	})
	if err != nil {
		t.Fatalf("save c2: %v", err)
	}
	if c1.RelPath == c2.RelPath {
		t.Fatalf("expected distinct rel paths")
	}

	idx := NewIndex()
	spaces := []SpaceRef{{ID: "sp1", Name: "学习", Root: root}}
	idx.Refresh(spaces)

	if len(idx.All()) != 2 {
		t.Fatalf("indexed %d cards, want 2", len(idx.All()))
	}

	// Pinyin query matches "认知" via "renzhi".
	found := idx.Query(Filter{SpaceID: "sp1", Query: "renzhi"})
	if len(found) != 2 {
		t.Fatalf("pinyin query = %d, want 2", len(found))
	}

	// ForSource orders by chapter locator ascending (chapter=1 before chapter=5).
	relCards := idx.ForSource("sp1", SourceEPUB, "书库/认知觉醒.epub")
	if len(relCards) != 2 || relCards[0].Source.Locator != "chapter=1" || relCards[1].Source.Locator != "chapter=5" {
		t.Fatalf("ForSource order: %+v", relCards)
	}

	// Source rename updates all matching cards on disk.
	n, err := spaces[0].UpdateSourcePath("sp1", "书库/认知觉醒.epub", "电子书/认知觉醒.epub")
	if err != nil || n != 2 {
		t.Fatalf("UpdateSourcePath = %d, %v", n, err)
	}
	// Ensure mtime advances or content size changes so incremental refresh sees it.
	for _, rel := range []string{c1.RelPath, c2.RelPath} {
		full := filepath.Join(root, filepath.FromSlash(rel))
		now := time.Now().Add(2 * time.Second)
		_ = os.Chtimes(full, now, now)
	}
	idx.Refresh(spaces)
	if len(idx.ForSource("sp1", SourceEPUB, "电子书/认知觉醒.epub")) != 2 {
		t.Fatalf("cards did not follow renamed source")
	}

	// A stale title edit must not undo the source move.
	c1.Title = "元认知能力"
	if _, _, err := Save(root, c1); err == nil {
		t.Fatal("stale save overwrote moved source")
	}
	current, ok := idx.FindByRel("sp1", c1.RelPath)
	if !ok || current.Source.Path != "电子书/认知觉醒.epub" {
		t.Fatal("missing refreshed card", current)
	}
	c1 = current
	c1.Title = "元认知能力"
	updated, oldRel, err := Save(root, c1)
	if err != nil {
		t.Fatalf("rename save: %v", err)
	}
	if oldRel != c1.RelPath || updated.RelPath == oldRel || updated.Source.Path != c1.Source.Path {
		t.Fatalf("expected rename from %q to %q", oldRel, updated.RelPath)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(oldRel))); !os.IsNotExist(err) {
		t.Fatalf("old card file should be removed after rename")
	}
}

func TestCardFileNamesAndIndependentSaves(t *testing.T) {
	root := t.TempDir()
	saved, _, err := Save(root, Card{Title: "Example", Body: "initial"})
	if err != nil {
		t.Fatal(err)
	}
	saved.Title, saved.Body = "example", "edited"
	next, _, err := Save(root, saved)
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(root, next.RelPath)); err != nil || !strings.Contains(string(raw), "edited") {
		t.Fatalf("case-only rename lost the card: %q, %v", raw, err)
	}
	const n = 8
	results := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			_, _, err := Save(root, Card{Title: "shared"})
			results <- err
		}()
	}
	for i := 0; i < n; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	idx := NewIndex()
	idx.Refresh([]SpaceRef{{ID: "one", Root: root}})
	if len(idx.All()) != n+1 {
		t.Fatalf("after concurrent saves found %d files, want %d", len(idx.All()), n+1)
	}
}

func TestCardEmbedRefRoundTripsTitles(t *testing.T) {
	root := t.TempDir()
	for _, title := range []string{"C# [入门]", "guide.pdf", "notes.md", "demo.db", "end.png", "title | alias"} {
		saved, _, err := Save(root, Card{Title: title})
		if err != nil {
			t.Fatal(err)
		}
		ref := EmbedRef(saved.RelPath)
		if !wiki.IsCardEmbedRef(ref) || saved.Title != title || !vault.IsMarkdown(saved.RelPath) {
			t.Errorf("title %q saved as %q has invalid embed %q", title, saved.RelPath, ref)
		}
	}
}

func TestCardCoverSelectionAndFocalPointRoundTrip(t *testing.T) {
	body := "![first](assets/a.png)\n\n文字说明\n\n![[assets/b.jpg]]\n\n<img src=\"assets/c.webp\" />\n\n![dup](assets/a.png)"
	imgs := AllImages(body)
	if len(imgs) != 3 || imgs[0] != "assets/a.png" || imgs[1] != "assets/b.jpg" || imgs[2] != "assets/c.webp" {
		t.Fatalf("AllImages = %v, want [assets/a.png assets/b.jpg assets/c.webp]", imgs)
	}

	root := t.TempDir()
	saved, _, err := Save(root, Card{
		Title:    "多图卡片",
		Body:     body,
		Cover:    "assets/b.jpg",
		CoverFit: CoverFitContain,
		CoverX:   0.45,
		CoverY:   -0.65,
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Cover != "assets/b.jpg" || saved.CoverImage != "assets/b.jpg" {
		t.Fatalf("saved cover = (%q, %q), want assets/b.jpg", saved.Cover, saved.CoverImage)
	}
	if !saved.IsCoverContain() {
		t.Fatalf("saved CoverFit = %q, want contain", saved.CoverFit)
	}
	if saved.CoverX != 0.45 || saved.CoverY != -0.65 {
		t.Fatalf("saved focal = (%v, %v), want (0.45, -0.65)", saved.CoverX, saved.CoverY)
	}

	raw, err := vault.Read(root, saved.RelPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, "cover-fit: contain") {
		t.Fatalf("formatted YAML missing cover-fit: contain:\n%s", raw)
	}
	reparsed := Parse(saved.RelPath, raw, saved.Modified)
	if reparsed.Cover != "assets/b.jpg" || reparsed.CoverImage != "assets/b.jpg" || !reparsed.IsCoverContain() || reparsed.CoverX != 0.45 || reparsed.CoverY != -0.65 {
		t.Fatalf("round-trip mismatch: %+v", reparsed)
	}

	// Removing the explicit cover image from body falls back to the remaining first image.
	reparsed.Body = "![first](assets/a.png)\n\n保留文字"
	fallback := Parse(saved.RelPath, Format(reparsed), saved.Modified)
	if fallback.Cover != "" || fallback.CoverImage != "assets/a.png" {
		t.Fatalf("fallback cover = (%q, %q), want (\"\", assets/a.png)", fallback.Cover, fallback.CoverImage)
	}

	// Out-of-range offsets clamp to [-1, 1].
	if ClampCoverOffset(2.5) != 1 || ClampCoverOffset(-3.1) != -1 || ClampCoverOffset(0.0001) != 0 {
		t.Fatalf("ClampCoverOffset failed")
	}
}

func TestIndexUpdateSaved(t *testing.T) {
	root := t.TempDir()
	c, _, err := Save(root, Card{Title: "One", SpaceID: "s", Body: "![](assets/one.png)"})
	if err != nil {
		t.Fatal(err)
	}
	idx := NewIndex()
	spaces := []SpaceRef{{ID: "s", Root: root}}
	idx.Refresh(spaces)
	c.CoverFit = CoverFitContain
	c, _, err = Save(root, c)
	if err != nil || !idx.UpdateSaved(c) {
		t.Fatalf("in-place save: %v", err)
	}
	other := c
	other.ID = "unknown"
	if idx.UpdateSaved(other) {
		t.Fatal("replaced unrelated card")
	}
	for range 2 {
		got, ok := idx.FindByRel("s", c.RelPath)
		if !ok || !got.IsCoverContain() || !idx.Query(Filter{})[0].IsCoverContain() {
			t.Fatalf("index out of sync: %+v", got)
		}
		idx.Refresh(spaces)
	}
}
