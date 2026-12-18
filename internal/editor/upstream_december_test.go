package editor

import (
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"strings"
	"testing"
)

func TestDecemberRoundTrip(t *testing.T) {
	for _, text := range []string{"[重要]", "\\[a\\]", "# 计划", "- 字面", "1. 字面", "    正文", "常规正文"} {
		d := document.New()
		d.Blocks = []*document.Block{document.NewBlock("paragraph", text), document.NewBlock("paragraph", "收尾")}
		saved := ExportMarkdown(d)
		got := ImportMarkdown(saved)
		if len(got.Blocks) != 2 || got.Blocks[0].Kind != "paragraph" || got.Blocks[0].Text() != text || got.Blocks[1].Text() != "收尾" {
			t.Errorf("%q -> %q -> %q", text, saved, got.PlainText())
		}
	}
	for _, s := range []string{"- [ ] \n", "- [x]\n", "- [x] 完成\n"} {
		d := ImportMarkdown(s)
		if b := d.Blocks[0]; b.Kind != "task" || b.Checked != strings.Contains(s, "[x]") {
			t.Errorf("task %q %s", s, b.Kind)
		}
	}
	d := ImportMarkdown("> 方案\n> 1. 甲\n> 2. 乙\n\n## 下文\n")
	if b := d.Blocks[0]; b.Kind != "blockquote" || len(b.Children) != 3 || b.Children[1].Kind != "numbered" {
		t.Errorf("quote: %+v", b)
	}
	d = ImportMarkdown("1. 首项\n   - 其中\n     $$x=3$$\n\n2. 结尾\n")
	if len(d.Blocks) != 4 || d.Blocks[2].Kind != "math" || !d.CanFold(d.Blocks[1].ID) {
		t.Errorf("nest: %q %+v", d.PlainText(), d.Blocks)
	}
	d = ImportMarkdown("<details open>\n<summary>标题</summary>\n\n详情\n\n</details>\n")
	e := document.NewEngineOwned(d)
	e.ToggleFold(d.Blocks[0].ID)
	d.ImportSource = ""
	if !strings.Contains(ExportMarkdown(d), "<details open") {
		t.Error("authored toggle lost")
	}
	const html = "<p>1 < 2</p>"
	var raw string
	for _, s := range codeSpansFor("", "html", html, Page{}, nil) {
		raw += s.Text
	}
	if raw != html {
		t.Fatal(raw)
	}
	table := document.Table(3, 3)
	d.Blocks = []*document.Block{table}
	e = document.NewEngineOwned(d)
	e.FocusBlock(table.Children[1].Children[1].ID)
	e.Paste(tabTable("A\tB\nC\tD"))
	for i, v := range []string{"A", "B", "C", "D"} {
		if table.Children[i/2+1].Children[i%2+1].Text() != v {
			t.Fatal(ExportMarkdown(d))
		}
	}
}

func TestLivePairAndImageRowRoundtrip(t *testing.T) {
	e := New("")
	e.ReplaceText(nil, "****")
	e.SetSelection(2, 2)
	e.ReplaceText(nil, "字")
	if e.Doc.PlainText() != "字" || !e.Doc.Blocks[0].Runs[0].Style.Bold {
		t.Fatal(ExportMarkdown(e.Doc))
	}
	d := ImportMarkdown("![a](a.png)\n\n![b](b.png)\n\n![c](c.png)\n")
	a, b, c := d.Blocks[0].ID, d.Blocks[1].ID, d.Blocks[2].ID
	eng := document.NewEngineOwned(d)
	if !eng.PlaceSideBySide(b, a, true) || !eng.PlaceSideBySide(c, b, true) {
		t.Fatal("cannot place images")
	}
	md := ExportMarkdown(d)
	round := ImportMarkdown(md)
	if !document.IsImageRow(round.Blocks[0]) || len(round.Blocks[0].Children) != 3 {
		t.Fatal(md)
	}
}
