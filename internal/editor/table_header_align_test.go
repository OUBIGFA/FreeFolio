package editor

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
)

func rowTextAlignment(r row) (leftGap, rightGap float32) {
	line := r.layout.Lines()[0].Rect
	textLeft := r.x + line.X
	textRight := textLeft + line.W
	return textLeft - r.rect.X, (r.rect.X + r.rect.W) - textRight
}

func isRowCentered(r row) bool {
	leftGap, rightGap := rowTextAlignment(r)
	return math.Abs(float64(leftGap-rightGap)) < 2
}

func isRowLeftAligned(r row) bool {
	line := r.layout.Lines()[0].Rect
	return line.X < 1
}

func isRowRightAligned(r row) bool {
	leftGap, rightGap := rowTextAlignment(r)
	return leftGap > rightGap+4
}

func TestTableHeaderScrollPreference(t *testing.T) {
	const md = "| 标题 | 说明 |\n| --- | --- |\n"
	for _, mode := range []string{"edit", "read", "no-header"} {
		t.Run(mode, func(t *testing.T) {
			e := New(md + strings.Repeat("| 正文 | 内容 |\n", 36))
			if mode == "no-header" {
				e.SetTableHeader(e.Doc.Blocks[0].ID, false)
			}
			e.SetReadOnly(mode == "read")
			opts := Options{Width: 720}
			tt := ui.NewTester(func(c *ui.Context) {
				opts.Theme = c.Theme()
				View(c, e, opts)
			}, 720, 420)
			tt.Frame()
			table := firstTable(t, e)
			y := table.rows[7]
			e.Scroll.Y = y
			tt.Frame()
			// The same screen point belongs to the pinned header or to the
			// visible body row, even when the preference changes mid-scroll.
			point := ui.Point{X: table.cols[0] + 40, Y: y + 32}
			tt.Move(point.X, point.Y-y)
			for _, disabled := range []bool{false, true, false} {
				opts.NoStickyTableHeaders = disabled
				tt.Frame()
				want := "标题"
				if disabled || mode == "no-header" {
					want = "正文"
				}
				index, ok := e.IndexForPoint(point)
				if got := e.LeafAt(index).Block.Text(); !ok || got != want || e.Scroll.Y != y {
					t.Fatalf("disabled=%v: picked %q at scroll %g, want %q at %g", disabled, got, e.Scroll.Y, want, y)
				}
				if mode == "edit" && e.tableStripAt(table, point.X, y+10) == disabled {
					t.Fatalf("column control hit area did not follow the header, disabled=%v", disabled)
				}
			}
		})
	}
}

func TestMarkdownTableHeaderCentersByDefaultAndRespectsExplicitAlign(t *testing.T) {
	previewMD := strings.Join([]string{
		"## 界面预览",
		"",
		"| 拖入文件夹，直接创建空间 | 在一个窗口中阅读和整理笔记 |",
		"| --- | --- |",
		"| 把现有文件夹拖到空间栏的 **+**，其中的文件保留在原处 | 在笔记、列表和文件夹之间切换 |",
		"",
		"| 左标题 | 居中标题 | 右标题 |",
		"| :--- | :---: | ---: |",
		"| 左内容 | 居中内容 | 右内容 |",
		"",
		"<table><thead><tr><th>默认 HTML 表头</th><th align=\"left\">显式左表头</th></tr></thead><tbody><tr><td>默认正文</td><td>正文</td></tr></tbody></table>",
	}, "\n")

	e, tt := newTester(previewMD)
	tt.Frame()
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "table-header-align.png"))
	}

	// Table 1 (default pipe table like README preview): header cells centered,
	// body text cells left-aligned, and Markdown round-trip stays "---".
	findRow := func(text string) row {
		t.Helper()
		for _, r := range e.rows {
			if r.leaf.Block != nil && r.leaf.Block.Text() == text {
				return r
			}
		}
		t.Fatalf("row %q not found", text)
		return row{}
	}

	for _, header := range []string{"拖入文件夹，直接创建空间", "在一个窗口中阅读和整理笔记"} {
		r := findRow(header)
		if !r.tableHeader || !isRowCentered(r) {
			lg, rg := rowTextAlignment(r)
			t.Fatalf("default pipe header %q not centered: leftGap=%g rightGap=%g", header, lg, rg)
		}
	}
	bodyCell := findRow("在笔记、列表和文件夹之间切换")
	if bodyCell.tableHeader || !isRowLeftAligned(bodyCell) {
		lg, rg := rowTextAlignment(bodyCell)
		t.Fatalf("default pipe body cell not left-aligned: leftGap=%g rightGap=%g", lg, rg)
	}

	// Table 2 (explicit column alignment markers).
	if r := findRow("左标题"); !isRowLeftAligned(r) {
		t.Fatalf("explicit :--- header not left-aligned: %+v", r.layout.Lines()[0].Rect)
	}
	if r := findRow("居中标题"); !isRowCentered(r) {
		t.Fatalf("explicit :---: header not centered: %+v", r.layout.Lines()[0].Rect)
	}
	if r := findRow("右标题"); !isRowRightAligned(r) {
		t.Fatalf("explicit ---: header not right-aligned: %+v", r.layout.Lines()[0].Rect)
	}

	// Table 3 (HTML <th> default center vs <th align="left">).
	if r := findRow("默认 HTML 表头"); !isRowCentered(r) {
		t.Fatalf("default HTML <th> not centered: %+v", r.layout.Lines()[0].Rect)
	}
	if r := findRow("显式左表头"); !isRowLeftAligned(r) {
		t.Fatalf("explicit HTML <th align=left> not left-aligned: %+v", r.layout.Lines()[0].Rect)
	}
	if r := findRow("默认正文"); !isRowLeftAligned(r) {
		t.Fatalf("default HTML <td> not left-aligned: %+v", r.layout.Lines()[0].Rect)
	}

	// Default header cell reports center in alignment UI helper, and aligning it
	// left persists as explicit ":---" / style="text-align:left".
	single := New("| 标题 |\n| --- |\n| 正文 |\n")
	table := single.Doc.Blocks[0]
	if got := single.defaultBlockAlign(table.Children[0].Children[0]); got != "center" {
		t.Fatalf("defaultBlockAlign(header)=%q, want center", got)
	}
	if got := single.defaultBlockAlign(table.Children[1].Children[0]); got != "left" {
		t.Fatalf("defaultBlockAlign(body)=%q, want left", got)
	}
	if out := ExportMarkdown(single.Doc); !strings.Contains(out, "| --- |") {
		t.Fatalf("default table round-trip changed delimiter: %q", out)
	}
	single.Engine.AlignCells(table.ID, document.CellRange{Row0: 0, Col0: 0, Row1: 1, Col1: 0}, "left")
	ttSingle := ui.NewTester(func(c *ui.Context) {
		View(c, single, Options{Width: 700, Theme: c.Theme()})
	}, 700, 320)
	ttSingle.Frame()
	if !isRowLeftAligned(single.rows[0]) {
		t.Fatalf("explicitly left-aligned header did not render left")
	}
	if out := ExportMarkdown(single.Doc); !strings.Contains(out, "| :--- |") {
		t.Fatalf("explicit left column did not export as :---: %q", out)
	}
	if htmlOut := ExportHTML(single.Doc); !strings.Contains(htmlOut, `<th colspan="1" rowspan="1" style="text-align:left">`) {
		t.Fatalf("ExportHTML did not preserve explicit left header alignment: %s", htmlOut)
	}
}
