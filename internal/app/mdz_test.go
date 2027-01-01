package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/mdz"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo"
)

func buildTestProjectMDZ(t testing.TB) []byte {
	t.Helper()
	banner := makeBookSnapshotPNG(t, 480, 180, color.RGBA{37, 99, 235, 255}, color.RGBA{239, 246, 255, 255}, color.RGBA{96, 165, 250, 255})
	diagram := makeBookSnapshotPNG(t, 360, 160, color.RGBA{16, 138, 92, 255}, color.RGBA{240, 253, 244, 255}, color.RGBA{52, 211, 153, 255})
	data, err := mdz.Build(mdz.WriteOptions{
		Manifest: mdz.Manifest{
			Title:       "FreeFolio 架构手册",
			Mode:        mdz.ModeProject,
			EntryPoint:  "index.md",
			Language:    "zh-CN",
			Description: "多页只读项目归档",
			Cover:       "images/banner.png",
		},
		Files: []mdz.File{
			{
				Path: "index.md",
				Data: []byte("# FreeFolio 架构手册\n\n欢迎阅读项目总览。前往 [快速开始](guide/setup.md) 或查看下方示意图。\n\n![架构图](images/diagram.png)\n"),
			},
			{
				Path: "guide/setup.md",
				Data: []byte("# 快速开始\n\n安装并运行原生应用。下一步查看 [API 参考](api.md#auth)。\n\n![流程图](../images/diagram.png)\n"),
			},
			{
				Path: "guide/api.md",
				Data: []byte("# API 参考\n\n核心调用说明。\n\n## Auth\n\n使用本地凭据隔离策略（MDZSearchToken99）。\n"),
			},
			{Path: "images/banner.png", Data: banner},
			{Path: "images/diagram.png", Data: diagram},
		},
	})
	if err != nil {
		t.Fatalf("mdz.Build project: %v", err)
	}
	return data
}

func makeCustomZIPForTest(t testing.TB, entries map[string][]byte, encrypted bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range entries {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if encrypted {
			hdr.Flags |= 0x1
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("CreateHeader(%s): %v", name, err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatalf("Write(%s): %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("Close zip: %v", err)
	}
	return buf.Bytes()
}

func TestExportAndOpenMDZRoundTrip(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()

	coverPNG := makeBookSnapshotPNG(t, 320, 120, color.RGBA{45, 95, 220, 255}, color.RGBA{244, 247, 255, 255}, color.RGBA{99, 102, 241, 255})
	diagPNG := makeBookSnapshotPNG(t, 240, 120, color.RGBA{18, 138, 92, 255}, color.RGBA{243, 250, 247, 255}, color.RGBA{56, 189, 148, 255})
	wbScene := whiteboard.NewScene()
	wbSVG, err := encodeBoard("Flow.excalidraw.svg", wbScene)
	if err != nil {
		t.Fatalf("encodeWhiteboardFile: %v", err)
	}
	assetsPath := filepath.Join(sp.Root, "assets")
	if err := os.MkdirAll(assetsPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsPath, "Cover.png"), coverPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsPath, "Diagram.png"), diagPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsPath, "Flow.excalidraw.svg"), []byte(wbSVG), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsPath, "spec.txt"), []byte("attached spec"), 0o644); err != nil {
		t.Fatal(err)
	}

	mdSource := "---\ncover: assets/Cover.png\n---\n\n# 架构设计\n\n正文段落，带 [附件说明](assets/spec.txt)。\n\n![架构图](assets/Diagram.png)\n\n![白板](assets/Flow.excalidraw.svg)\n"
	if err := os.WriteFile(filepath.Join(sp.Root, "Architecture.md"), []byte(mdSource), 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Architecture.md")
	if a.doc == nil || a.doc.rel != "Architecture.md" {
		t.Fatalf("failed to open Architecture.md")
	}
	settle(tt)

	// Export twice to verify auto-numbering never overwrites.
	a.mdzFiles.exportMDZ()
	a.mdzFiles.exportMDZ()
	mdz1 := filepath.Join(sp.Root, "Architecture.mdz")
	mdz2 := filepath.Join(sp.Root, "Architecture 2.mdz")
	if _, err := os.Stat(mdz1); err != nil {
		t.Fatalf("expected Architecture.mdz: %v", err)
	}
	if _, err := os.Stat(mdz2); err != nil {
		t.Fatalf("expected Architecture 2.mdz: %v", err)
	}

	// Verify archive contents conform to MDZip v1.2.0 and kept original assets/ paths intact.
	arc, err := mdz.Open(mdz1)
	if err != nil {
		t.Fatalf("mdz.Open(exported): %v", err)
	}
	if arc.EntryPoint() != "index.md" || arc.Mode() != mdz.ModeDocument || arc.CoverPath() != "assets/Cover.png" {
		t.Fatalf("unexpected exported manifest state: ep=%q mode=%q cover=%q", arc.EntryPoint(), arc.Mode(), arc.CoverPath())
	}
	wantVersion := mygo.App.Version()
	if wantVersion == "" {
		data, err := os.ReadFile("../../mygo.json")
		if err != nil {
			t.Fatal(err)
		}
		var config struct{ Version string }
		if err := json.Unmarshal(data, &config); err != nil || config.Version == "" {
			t.Fatalf("missing build version: %v", err)
		}
		wantVersion = config.Version
	}
	producer := arc.Manifest().Producer
	if producer == nil || producer.Application == nil {
		t.Fatal("missing application metadata in exported manifest")
	}
	if app := producer.Application; app.Name != "FreeFolio" || app.Version != wantVersion {
		t.Fatalf("exported producer = %s %s, want FreeFolio %s", app.Name, app.Version, wantVersion)
	}
	for _, want := range []string{"index.md", "assets/Cover.png", "assets/Diagram.png", "assets/Flow.excalidraw.svg", "assets/spec.txt"} {
		if !arc.HasFile(want) {
			t.Fatalf("exported archive missing %q; files=%v", want, arc.Files())
		}
	}
	indexText, err := arc.ReadMarkdown("index.md")
	if err != nil || !strings.Contains(indexText, "assets/Diagram.png") {
		t.Fatalf("expected original relative path preserved in index.md, got %q (err=%v)", indexText, err)
	}
	_ = arc.Close()

	// Open the exported document and verify page rendering and asset decoding.
	a.open("Architecture.mdz")
	settle(tt)
	if a.doc == nil || !a.doc.isMDZ() || !a.doc.mdz.hasActivePage() {
		t.Fatalf("expected active MDZ document")
	}
	if a.doc.dirty() {
		t.Fatalf("fresh MDZ document should be clean")
	}
	if ed := a.doc.mdz.activeEditor(); ed == nil || ed.ReadOnly {
		t.Fatalf("MDZ page should be editable")
	}
	imgRes := a.mdzFiles.mdzLoadImage(a.doc, "assets/Diagram.png")
	if imgRes.Bitmap == nil || imgRes.Problem != 0 {
		t.Fatalf("expected in-memory image bitmap, got %+v", imgRes)
	}
	if sc, _, wbErr := a.mdzFiles.mdzLoadWhiteboard(a.doc, "assets/Flow.excalidraw.svg"); wbErr != nil || sc == nil {
		t.Fatalf("expected in-memory whiteboard scene, got err=%v", wbErr)
	}
	if !strings.Contains(a.doc.mdz.activeEditor().Text(), "架构设计") || !tt.HasText("MDZ") || !tt.HasText("解包另存为文档") {
		t.Fatalf("expected rendered MDZ content and controls in UI")
	}
}

func TestExportMDZCustomAttachmentsAndMissingTolerance(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	sp.AttachmentsDir = "media"
	if err := os.MkdirAll(filepath.Join(sp.Root, "media"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sp.Root, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	pngBytes := makeBookSnapshotPNG(t, 120, 80, color.RGBA{200, 50, 50, 255}, color.RGBA{255, 245, 245, 255}, color.RGBA{240, 120, 120, 255})
	if err := os.WriteFile(filepath.Join(sp.Root, "media", "Chart Photo.png"), pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	md := "# 报告\n\n![图表](../media/Chart%20Photo.png)\n\n![缺失](assets/gone.png)\n"
	if err := os.WriteFile(filepath.Join(sp.Root, "notes", "Report.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("notes/Report.md")
	if a.doc == nil || a.doc.rel != "notes/Report.md" {
		t.Fatal("open notes/Report.md failed")
	}
	settle(tt)

	a.notices = nil
	a.mdzFiles.exportMDZ()
	exported := filepath.Join(sp.Root, "notes", "Report.mdz")
	arc, err := mdz.Open(exported)
	if err != nil {
		t.Fatalf("mdz.Open(Report.mdz): %v", err)
	}
	defer func() { _ = arc.Close() }()

	if !arc.HasFile("assets/Chart Photo.png") {
		t.Fatalf("expected consolidated assets/Chart Photo.png preserving capitalization, got files=%v", arc.Files())
	}
	idx, _ := arc.ReadMarkdown("index.md")
	if !strings.Contains(idx, "assets/Chart%20Photo.png") {
		t.Fatalf("expected rewritten URL in index.md, got %q", idx)
	}
	// Live open document must remain untouched.
	if strings.Contains(a.doc.text(), "assets/Chart%20Photo.png") {
		t.Fatalf("live document should not have been mutated by export")
	}
	if len(a.notices) == 0 || !strings.Contains(a.notices[len(a.notices)-1], "缺失附件") {
		t.Fatalf("expected missing attachment hint in notices, got %v", a.notices)
	}
}

func TestOpenMultiPageProjectMDZAndNavigation(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := os.WriteFile(filepath.Join(sp.Root, "Handbook.mdz"), buildTestProjectMDZ(t), 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Handbook.mdz")
	settle(tt)

	if a.doc == nil || !a.doc.isMDZ() || !a.doc.mdz.sidebarOpen {
		t.Fatalf("expected multi-page project MDZ with rail open")
	}
	if !tt.HasText("项目文档") || !tt.HasText("1 / 3 页") || !tt.HasText("setup.md") {
		t.Fatalf("expected project mode rail and page indicator")
	}

	// Follow relative internal link to setup.md then api.md#auth.
	a.mdzFiles.mdzOpenLink(a.doc, "guide/setup.md")
	settle(tt)
	if a.doc.mdz.currentPage != "guide/setup.md" {
		t.Fatalf("currentPage = %q, want guide/setup.md", a.doc.mdz.currentPage)
	}
	a.mdzFiles.mdzOpenLink(a.doc, "api.md#auth")
	settle(tt)
	if a.doc.mdz.currentPage != "guide/api.md" {
		t.Fatalf("currentPage = %q, want guide/api.md", a.doc.mdz.currentPage)
	}
	if !a.doc.mdz.canBack() || !a.doc.mdz.goBack() || a.doc.mdz.currentPage != "guide/setup.md" {
		t.Fatalf("in-archive back navigation failed: cur=%q", a.doc.mdz.currentPage)
	}

	// Relative link escaping archive root must be blocked per Spec §9.3 / §9.6.
	a.notices = nil
	a.mdzFiles.mdzOpenLink(a.doc, "../../outside.md")
	if a.doc.mdz.currentPage != "guide/setup.md" || len(a.notices) == 0 || !strings.Contains(a.notices[len(a.notices)-1], "归档外部") {
		t.Fatalf("expected outside-archive link blocked, cur=%q notices=%v", a.doc.mdz.currentPage, a.notices)
	}
}

func TestMDZDirectLinkClickInView(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1000, 680)
	sp := a.state.ActiveSpace()
	raw, err := mdz.Build(mdz.WriteOptions{
		Manifest: mdz.Manifest{
			Title:      "LinkClickTest",
			Mode:       mdz.ModeProject,
			EntryPoint: "index.md",
		},
		Files: []mdz.File{
			{Path: "index.md", Data: []byte("[ClickToOpenSetupPageLinkText](guide/setup.md)\n")},
			{Path: "guide/setup.md", Data: []byte("[ClickToAttemptEscapeLinkText](../../outside.md)\n")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sp.Root, "LinkClick.mdz"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("LinkClick.mdz")
	settle(tt)

	b, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing editor surface in MDZ view")
	}
	// Single-click the link on index.md without holding Cmd/Ctrl.
	for dy := float32(28); dy <= 140; dy += 10 {
		tt.ClickAt(b.X+b.W*0.32, b.Y+dy)
		settle(tt)
		if a.doc.mdz.currentPage == "guide/setup.md" {
			break
		}
	}
	if a.doc.mdz.currentPage != "guide/setup.md" {
		t.Fatalf("single-clicking link in MDZ view did not navigate; currentPage = %q", a.doc.mdz.currentPage)
	}

	// Single-click the out-of-archive link on guide/setup.md and verify blocked notice toast.
	b, ok = tt.Find("文档")
	if !ok {
		t.Fatal("missing editor surface after navigation")
	}
	blocked := false
	for dy := float32(28); dy <= 140; dy += 10 {
		tt.ClickAt(b.X+b.W*0.32, b.Y+dy)
		tt.Frame()
		if tt.HasText("该链接指向归档外部文件，已按安全策略拦截") {
			blocked = true
			break
		}
	}
	if !blocked || a.doc.mdz.currentPage != "guide/setup.md" {
		t.Fatalf("single-clicking outside-archive link did not show blocked notice; blocked=%v page=%q", blocked, a.doc.mdz.currentPage)
	}
}

func TestOpenAmbiguousAndErrorMDZ(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()

	// Ambiguous entry point (no manifest, 2 root markdown files).
	ambig := makeCustomZIPForTest(t, map[string][]byte{
		"alpha.md": []byte("# Alpha Page\n"),
		"beta.md":  []byte("# Beta Page\n"),
	}, false)
	if err := os.WriteFile(filepath.Join(sp.Root, "Ambig.mdz"), ambig, 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Ambig.mdz")
	settle(tt)
	if a.doc == nil || !a.doc.isMDZ() || !errors.Is(a.doc.mdz.loadErr, mdz.ErrEntryPointUnresolved) || a.doc.mdz.hasActivePage() {
		t.Fatalf("expected unresolved entry point picker")
	}
	if !tt.HasText("请选择要打开的文档") || !tt.HasText("beta.md") {
		t.Fatalf("expected picker UI showing beta.md")
	}
	a.doc.mdz.openPage("beta.md", true, "")
	settle(tt)
	if !strings.Contains(a.doc.mdz.activeEditor().Text(), "Beta Page") {
		t.Fatalf("expected Beta Page rendered after picking")
	}

	// Encrypted / invalid / unsupported major / unsupported mode error cards.
	badCases := map[string][]byte{
		"Encrypted.mdz": makeCustomZIPForTest(t, map[string][]byte{"index.md": []byte("# Secret")}, true),
		"BadMajor.mdz":  makeCustomZIPForTest(t, map[string][]byte{"manifest.json": []byte(`{"spec":{"version":"2.0.0"},"entryPoint":"index.md"}`), "index.md": []byte("# Future")}, false),
		"BadMode.mdz":   makeCustomZIPForTest(t, map[string][]byte{"manifest.json": []byte(`{"mode":"slides","entryPoint":"index.md"}`), "index.md": []byte("# Slides")}, false),
		"Corrupt.mdz":   []byte("not-a-zip-at-all"),
	}
	for name, raw := range badCases {
		if err := os.WriteFile(filepath.Join(sp.Root, name), raw, 0o644); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open(name)
		settle(tt)
		if !tt.HasText("无法打开 MDZip 文档") {
			t.Fatalf("%s: expected friendly error card", name)
		}
	}
}

func TestUnpackMDZAsEditableDocument(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := os.WriteFile(filepath.Join(sp.Root, "Bundle.mdz"), buildTestProjectMDZ(t), 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Bundle.mdz")
	settle(tt)

	a.mdzFiles.unpackMDZAsDocument(a.doc)
	settle(tt)
	if a.doc == nil || a.doc.isMDZ() || !strings.HasSuffix(a.doc.rel, ".md") || a.doc.ed.ReadOnly {
		t.Fatalf("expected unpacked editable .md document open, got rel=%q mdz=%v", a.doc.rel, a.doc.isMDZ())
	}
	content := a.doc.text()
	if !strings.Contains(content, "assets/diagram.png") {
		t.Fatalf("expected unpacked image link in .md, got %q", content)
	}
	if _, err := os.Stat(filepath.Join(sp.Root, "assets", "diagram.png")); err != nil {
		t.Fatalf("expected unpacked asset file on disk: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sp.Root, "assets", "banner.png")); err != nil {
		t.Fatalf("expected unpacked cover file on disk: %v", err)
	}
}

func TestMDZSearchQAExternalAndI18n(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	mdzBytes := buildTestProjectMDZ(t)
	if err := os.WriteFile(filepath.Join(sp.Root, "Handbook.mdz"), mdzBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.refreshSearch()

	// Full-text search hits nested page inside .mdz and openAtTextTerm jumps to it.
	hits := a.search.index.Search("MDZSearchToken99", nil, 10)
	if len(hits) == 0 || hits[0].Path != "Handbook.mdz" {
		t.Fatalf("expected search hit inside Handbook.mdz, got %+v", hits)
	}
	a.openAtTextTerm(sp.ID, "Handbook.mdz", "MDZSearchToken99", "MDZSearchToken99")
	settle(tt)
	if !a.doc.isMDZ() || a.doc.mdz.currentPage != "guide/api.md" {
		t.Fatalf("expected openAtTextTerm to jump to guide/api.md, got %q", a.doc.mdz.currentPage)
	}

	// QAPage extracts archive pages.
	page, err := QAPage("Handbook.mdz", string(mdzBytes))
	if err != nil || page == nil || !strings.Contains(strings.Join(page.Lines, "\n"), "MDZSearchToken99") {
		t.Fatalf("QAPage failed for .mdz: err=%v", err)
	}

	// OS file association opens external .mdz cleanly.
	extDir := t.TempDir()
	extFile := filepath.Join(extDir, "ExternalPack.mdz")
	if err := os.WriteFile(extFile, mdzBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if !a.openSystemFile(extFile) {
		t.Fatalf("openSystemFile(.mdz) failed")
	}
	settle(tt)
	if a.doc == nil || !a.doc.isMDZ() || !a.doc.space.IsExternal() {
		t.Fatalf("expected external .mdz opened in External space")
	}

	// English UI strings render cleanly.
	prevLang := i18n.Language()
	defer i18n.SetLanguage(prevLang)
	i18n.SetLanguage("en")
	settle(tt)
	if !tt.HasText("Unpack to Document") {
		t.Fatalf("expected English MDZ corner label")
	}
}

func TestMDZBugFixes(t *testing.T) {
	t.Run("ctlDocRead_returns_archive_content_not_stat_stamp", func(t *testing.T) {
		a, _ := newTestApp(t)
		sp := a.state.ActiveSpace()
		if err := os.WriteFile(filepath.Join(sp.Root, "Handbook.mdz"), buildTestProjectMDZ(t), 0o644); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		req, err := json.Marshal(map[string]any{
			"space": sp.Name,
			"path":  "Handbook.mdz",
		})
		if err != nil {
			t.Fatal(err)
		}
		resAny, err := a.ctlDocRead(req)
		if err != nil {
			t.Fatalf("ctlDocRead(.mdz) failed: %v", err)
		}
		res, ok := resAny.(map[string]any)
		if !ok {
			t.Fatalf("unexpected ctlDocRead result type: %T", resAny)
		}
		if res["kind"] != "mdz" {
			t.Fatalf("kind = %v, want mdz", res["kind"])
		}
		content, _ := res["content"].(string)
		if !strings.Contains(content, "MDZSearchToken99") || strings.HasPrefix(content, "mdz:") {
			t.Fatalf("expected archive markdown content, got %q", content)
		}
	})

	t.Run("exportMDZ_with_extensionless_assets_file_does_not_hang", func(t *testing.T) {
		a, tt := newTestApp(t)
		sp := a.state.ActiveSpace()
		sp.AttachmentsDir = "media"
		if err := os.MkdirAll(filepath.Join(sp.Root, "media"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(sp.Root, "notes"), 0o755); err != nil {
			t.Fatal(err)
		}
		// Extensionless file named "assets" beside the document + external attachment in media/.
		if err := os.WriteFile(filepath.Join(sp.Root, "notes", "assets"), []byte("plain file named assets"), 0o644); err != nil {
			t.Fatal(err)
		}
		imgBytes := makeBookSnapshotPNG(t, 80, 60, color.RGBA{40, 120, 200, 255}, color.RGBA{240, 248, 255, 255}, color.RGBA{96, 165, 250, 255})
		if err := os.WriteFile(filepath.Join(sp.Root, "media", "pic.png"), imgBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		md := "# Collision\n\n[raw file](assets)\n\n![pic](../media/pic.png)\n"
		if err := os.WriteFile(filepath.Join(sp.Root, "notes", "Collision.md"), []byte(md), 0o644); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open("notes/Collision.md")
		settle(tt)

		a.mdzFiles.exportMDZ()
		exported := filepath.Join(sp.Root, "notes", "Collision.mdz")
		arc, err := mdz.Open(exported)
		if err != nil {
			t.Fatalf("mdz.Open(Collision.mdz): %v", err)
		}
		defer func() { _ = arc.Close() }()
		if !arc.HasFile("assets") || !arc.HasFile("assets-2/pic.png") {
			t.Fatalf("expected assets and assets-2/pic.png in archive, got files=%v", arc.Files())
		}
	})

	t.Run("activeEditor_caches_read_error_editor", func(t *testing.T) {
		a, tt := newTestApp(t)
		sp := a.state.ActiveSpace()
		raw := makeCustomZIPForTest(t, map[string][]byte{
			"index.md": {0xff, 0xfe, 0xfd}, // invalid UTF-8 triggers ReadMarkdown error
		}, false)
		if err := os.WriteFile(filepath.Join(sp.Root, "BadUTF8.mdz"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open("BadUTF8.mdz")
		settle(tt)
		ed1 := a.doc.mdz.activeEditor()
		ed2 := a.doc.mdz.activeEditor()
		if ed1 == nil || ed1 != ed2 {
			t.Fatalf("expected error editor to be cached across frames")
		}
	})

	t.Run("orderedMDZPages_groups_directories_contiguously_for_subdir_entry", func(t *testing.T) {
		a, tt := newTestApp(t)
		sp := a.state.ActiveSpace()
		raw, err := mdz.Build(mdz.WriteOptions{
			Manifest: mdz.Manifest{
				Title:      "Subdir Entry",
				Mode:       mdz.ModeProject,
				EntryPoint: "guide/intro.md",
			},
			Files: []mdz.File{
				{Path: "guide/intro.md", Data: []byte("# Intro\n")},
				{Path: "guide/setup.md", Data: []byte("# Setup\n")},
				{Path: "guide/sub/deep.md", Data: []byte("# Deep\n")},
				{Path: "api/ref.md", Data: []byte("# Ref\n")},
				{Path: "root.md", Data: []byte("# Root\n")},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sp.Root, "Subdir.mdz"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open("Subdir.mdz")
		settle(tt)
		want := []string{"guide/intro.md", "guide/setup.md", "root.md", "api/ref.md", "guide/sub/deep.md"}
		if !slices.Equal(a.doc.mdz.pages, want) {
			t.Fatalf("orderedMDZPages = %v, want %v", a.doc.mdz.pages, want)
		}
	})

	t.Run("toggleOutline_collapses_multipage_rail_and_opens_outline", func(t *testing.T) {
		a, tt := newTestApp(t)
		tt.SetSize(1200, 760)
		sp := a.state.ActiveSpace()
		raw, err := mdz.Build(mdz.WriteOptions{
			Manifest: mdz.Manifest{
				Title:      "Outline Test",
				Mode:       mdz.ModeProject,
				EntryPoint: "index.md",
			},
			Files: []mdz.File{
				{Path: "index.md", Data: []byte("# Title\n\n## Section One\n\nBody.\n\n## Section Two\n\nMore.\n")},
				{Path: "other.md", Data: []byte("# Other\n")},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sp.Root, "Outline.mdz"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open("Outline.mdz")
		settle(tt)
		if !a.doc.mdz.sidebarOpen || a.outlineOpen() {
			t.Fatalf("expected rail open and outline closed initially, rail=%v outline=%v", a.doc.mdz.sidebarOpen, a.outlineOpen())
		}
		a.toggleOutline()
		settle(tt)
		if a.doc.mdz.sidebarOpen || !a.outlineOpen() {
			t.Fatalf("expected toggleOutline to collapse rail and open outline, rail=%v outline=%v", a.doc.mdz.sidebarOpen, a.outlineOpen())
		}
	})

	t.Run("subdir_image_not_shadowed_by_manifest_cover_and_html_book_img_relative", func(t *testing.T) {
		a, tt := newTestApp(t)
		sp := a.state.ActiveSpace()
		rootCover := makeBookSnapshotPNG(t, 200, 100, color.RGBA{220, 40, 40, 255}, color.RGBA{255, 240, 240, 255}, color.RGBA{240, 100, 100, 255})
		subImg := makeBookSnapshotPNG(t, 123, 77, color.RGBA{30, 150, 70, 255}, color.RGBA{240, 255, 245, 255}, color.RGBA{80, 200, 120, 255})
		htmlImg := makeBookSnapshotPNG(t, 91, 55, color.RGBA{40, 90, 220, 255}, color.RGBA{240, 245, 255, 255}, color.RGBA{90, 140, 240, 255})
		raw, err := mdz.Build(mdz.WriteOptions{
			Manifest: mdz.Manifest{
				Title:      "Cover Shadow Test",
				Mode:       mdz.ModeProject,
				EntryPoint: "docs/entry.md",
				Cover:      "assets/cover.png",
			},
			Files: []mdz.File{
				{Path: "assets/cover.png", Data: rootCover},
				{Path: "docs/assets/cover.png", Data: subImg},
				{Path: "docs/entry.md", Data: []byte("# Entry\n\n![sub](assets/cover.png)\n")},
				{Path: "docs/embeds/demo.html", Data: []byte("<html><body><img src=\"pic.png\"></body></html>")},
				{Path: "docs/embeds/pic.png", Data: htmlImg},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sp.Root, "Shadow.mdz"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open("Shadow.mdz")
		settle(tt)

		// Relative "assets/cover.png" inside docs/entry.md must resolve to docs/assets/cover.png (123x77), not root 200x100.
		gotSub := a.mdzFiles.mdzLoadImage(a.doc, "assets/cover.png")
		if gotSub.Width != 123 || gotSub.Height != 77 {
			t.Fatalf("docs/entry.md assets/cover.png loaded %dx%d, want 123x77 (docs/assets/cover.png)", gotSub.Width, gotSub.Height)
		}
		// Manifest cover was wired as ../assets/cover.png and resolves to root cover (200x100).
		ed := a.doc.mdz.activeEditor()
		gotCover := a.mdzFiles.mdzLoadImage(a.doc, ed.Doc.Cover)
		if gotCover.Width != 200 || gotCover.Height != 100 {
			t.Fatalf("manifest cover %q loaded %dx%d, want 200x100", ed.Doc.Cover, gotCover.Width, gotCover.Height)
		}
		// Embedded HTML external image resolves relative to docs/embeds/demo.html -> docs/embeds/pic.png (91x55).
		res := a.mdzFiles.mdzLoadBookExternalImage(a.doc, "embeds/demo.html", "pic.png")
		if res.Width != 91 || res.Height != 55 {
			t.Fatalf("embedded HTML relative image loaded %dx%d, want 91x55", res.Width, res.Height)
		}
		// Unpacking docs/entry.md must extract BOTH root cover (200x100) and docs/assets/cover.png (123x77) without conflating them.
		a.mdzFiles.unpackMDZAsDocument(a.doc)
		settle(tt)
		if a.doc.isMDZ() {
			t.Fatalf("expected unpacked .md open")
		}
		if a.doc.ed.Doc.Cover == "" {
			t.Fatalf("expected unpacked cover preserved")
		}
		var imgURL string
		for _, b := range a.doc.ed.Doc.Blocks {
			if b.Kind == "image" {
				imgURL = b.URL
				break
			}
		}
		if imgURL == "" || imgURL == a.doc.ed.Doc.Cover {
			t.Fatalf("expected distinct unpacked URLs for root cover (%q) and subdir image (%q)", a.doc.ed.Doc.Cover, imgURL)
		}
	})

	t.Run("bookmarks_and_templates_guarded_for_mdz", func(t *testing.T) {
		a, tt := newTestApp(t)
		sp := a.state.ActiveSpace()
		if err := os.WriteFile(filepath.Join(sp.Root, "ReadOnly.mdz"), buildTestProjectMDZ(t), 0o644); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open("ReadOnly.mdz")
		settle(tt)

		if a.bookmarks.bookmarkable() != nil {
			t.Fatalf("bookmarkable() must be nil for MDZ")
		}
		beforeMarks := len(a.state.Bookmarks)
		a.bookmarks.toggleBookmarkAtCaret()
		if len(a.state.Bookmarks) != beforeMarks {
			t.Fatalf("toggleBookmarkAtCaret mutated bookmarks for MDZ")
		}
		beforeTemplates := len(a.spaceTemplates(sp))
		a.saveAsTemplate()
		if len(a.spaceTemplates(sp)) != beforeTemplates {
			t.Fatalf("saveAsTemplate created a template from MDZ")
		}
	})

	t.Run("exportMDZ_includes_unsaved_source_mode_edits", func(t *testing.T) {
		a, tt := newTestApp(t)
		sp := a.state.ActiveSpace()
		if err := os.WriteFile(filepath.Join(sp.Root, "SourceNote.md"), []byte("# Initial\n\nOld text.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open("SourceNote.md")
		settle(tt)
		a.toggleSource()
		settle(tt)
		if !a.doc.source {
			t.Fatal("expected document to enter source mode")
		}
		a.doc.preview = "# Source Edited\n\nLive source content 0.5.0.\n"
		a.doc.noteSourceText()

		a.mdzFiles.exportMDZ()
		arc, err := mdz.Open(filepath.Join(sp.Root, "SourceNote.mdz"))
		if err != nil {
			t.Fatalf("mdz.Open(SourceNote.mdz): %v", err)
		}
		defer func() { _ = arc.Close() }()
		md, err := arc.ReadMarkdown("index.md")
		if err != nil || !strings.Contains(md, "Live source content 0.5.0.") {
			t.Fatalf("expected exported .mdz to contain unsaved source edits, got %q (err=%v)", md, err)
		}
	})
}

func TestMDZSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render MDZip snapshots")

	// 1. Single-page .mdz light
	t.Run("mdz-single-light", func(t *testing.T) {
		a, tt := newTestApp(t)
		tt.SetSize(1120, 720)
		sp := a.state.ActiveSpace()
		cover := makeBookSnapshotPNG(t, 640, 180, color.RGBA{30, 88, 210, 255}, color.RGBA{238, 245, 255, 255}, color.RGBA{96, 165, 250, 255})
		diag := makeBookSnapshotPNG(t, 440, 180, color.RGBA{16, 138, 92, 255}, color.RGBA{240, 253, 244, 255}, color.RGBA{52, 211, 153, 255})
		raw, err := mdz.Build(mdz.WriteOptions{
			Manifest: mdz.Manifest{
				Title: "系统架构设计",
				Mode:  mdz.ModeDocument,
				Cover: "assets/cover.png",
			},
			Files: []mdz.File{
				{Path: "index.md", Data: []byte("# 系统架构设计\n\n这是一份单文件 `.mdz` 归档，正文与内嵌图片完全在内存中直接渲染，不向磁盘解压临时文件。\n\n![系统架构图](assets/diagram.png)\n\n## 核心特性\n\n- 遵循 MDZip 1.2.0 规范\n- 支持包内图片、白板与 PDF 原地预览\n- 右上角可一键解包另存为可编辑 `.md`\n")},
				{Path: "assets/cover.png", Data: cover},
				{Path: "assets/diagram.png", Data: diag},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sp.Root, "系统架构设计.mdz"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open("系统架构设计.mdz")
		settle(tt)
		writePNG(t, filepath.Join(dir, "mdz-single-light.png"), tt.Image())
	})

	// 2 & 3. Multi-page project .mdz in light and dark
	for _, dark := range []bool{false, true} {
		name := "mdz-project-light"
		if dark {
			name = "mdz-project-dark"
		}
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetSize(1120, 720)
			tt.SetDark(dark)
			sp := a.state.ActiveSpace()
			if err := os.WriteFile(filepath.Join(sp.Root, "FreeFolio 架构手册.mdz"), buildTestProjectMDZ(t), 0o644); err != nil {
				t.Fatal(err)
			}
			a.refreshTree()
			a.open("FreeFolio 架构手册.mdz")
			settle(tt)
			writePNG(t, filepath.Join(dir, name+".png"), tt.Image())
		})
	}

	// 4. Ambiguous entry point picker
	t.Run("mdz-picker-light", func(t *testing.T) {
		a, tt := newTestApp(t)
		tt.SetSize(1120, 720)
		sp := a.state.ActiveSpace()
		ambig := makeCustomZIPForTest(t, map[string][]byte{
			"guide/getting-started.md": []byte("# Getting Started\n"),
			"notes/design.md":          []byte("# Design\n"),
			"notes/roadmap.md":         []byte("# Roadmap\n"),
		}, false)
		if err := os.WriteFile(filepath.Join(sp.Root, "未指定入口合集.mdz"), ambig, 0o644); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open("未指定入口合集.mdz")
		settle(tt)
		writePNG(t, filepath.Join(dir, "mdz-picker-light.png"), tt.Image())
	})
}

func makeBookSnapshotPNG(t testing.TB, w, h int, top, body, accent color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: body}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, w, max(16, h/3)), &image.Uniform{C: top}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(16, max(20, h/3-10), w-16, max(28, h/3+4)), &image.Uniform{C: accent}, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestMDZPageEditsAndConflict(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	full := filepath.Join(sp.Root, "Edit.mdz")
	original := buildTestProjectMDZ(t)
	if err := os.WriteFile(full, original, 0644); err != nil {
		t.Fatal(err)
	}
	d := openMDZDocument(sp, "Edit.mdz", "")
	defer d.mdz.close()
	m := d.mdz
	image, err := m.archive.ReadFile("images/diagram.png")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"index.md", "guide/setup.md"} {
		m.openPage(p, false, "")
		ed := m.activeEditor()
		ed.SetSelection(0, 0)
		ed.Engine.Replace(0, 0, "Changed")
	}
	if !d.dirty() {
		t.Fatal("missing edits")
	}
	if err := d.save(); err != nil || d.dirty() {
		t.Fatal(err, d.dirty())
	}
	saved := openMDZDocument(sp, "Edit.mdz", "")
	defer saved.mdz.close()
	for _, p := range []string{"index.md", "guide/setup.md"} {
		s, err := saved.mdz.archive.ReadMarkdown(p)
		if err != nil || !strings.Contains(s, "Changed") {
			t.Fatal(p, err, s)
		}
	}
	if data, err := saved.mdz.archive.ReadFile("images/diagram.png"); err != nil || !bytes.Equal(data, image) {
		t.Fatal("changed attachment", err)
	}
	m.activeEditor().Engine.Replace(0, 0, "Pending")
	if err := os.WriteFile(full, original, 0644); err != nil {
		t.Fatal(err)
	}
	if err := d.save(); !errors.Is(err, errConflict) || !d.dirty() {
		t.Fatal("missing conflict", err)
	}
	if data, err := os.ReadFile(full); err != nil || !bytes.Equal(data, original) {
		t.Fatal("external archive overwritten", err)
	}
}

func TestMDZSaveDuringEditAndCachePressure(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	var files []mdz.File
	for i := 0; i < maxCachedMDZEditors+3; i++ {
		files = append(files, mdz.File{Path: fmt.Sprintf("p%d.md", i), Data: []byte("Initial\n")})
	}
	raw, err := mdz.Build(mdz.WriteOptions{Manifest: mdz.Manifest{Mode: mdz.ModeProject, EntryPoint: "p0.md"}, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(sp.Root, "Book.mdz"), raw, 0644); err != nil {
		t.Fatal(err)
	}
	d := openMDZDocument(sp, "Book.mdz", "")
	defer d.close()
	m := d.mdz
	for _, f := range files {
		if !m.openPage(f.Path, false, "") {
			t.Fatal(f.Path, m.loadErr)
		}
		m.activeEditor().Engine.Replace(0, 0, "Saved ")
	}
	first := m.editors["p0.md"]
	if first == nil || !d.changed() {
		t.Fatal("pending page evicted")
	}
	done := make(chan func(), 1)
	d.startAsyncAutosave(func(f func()) { done <- f })
	first.Engine.Replace(0, 0, "Later ")
	(<-done)()
	if d.saveErr != nil || !d.dirty() || m.editors["p0.md"] != first || len(m.editors) > maxCachedMDZEditors {
		t.Fatal(d.saveErr, len(m.editors), d.dirty())
	}
	if err = d.save(); err != nil || d.dirty() {
		t.Fatal(err, d.dirty())
	}
	reopened := openMDZDocument(sp, "Book.mdz", "")
	defer reopened.close()
	for i, f := range files {
		got, err := reopened.mdz.archive.ReadMarkdown(f.Path)
		want := "Saved Initial"
		if i == 0 {
			want = "Later " + want
		}
		if err != nil || strings.TrimSpace(got) != want {
			t.Fatalf("%s: %q %v", f.Path, got, err)
		}
	}
}
