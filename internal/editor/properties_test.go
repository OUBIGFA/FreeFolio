package editor

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

// Opening a note must place its body below the actual property controls on
// the first visible frame, without a slide when their height becomes available.
func TestPropertiesOpenKeepsBodyPosition(t *testing.T) {
	for _, tc := range []struct {
		name, frontmatter string
		previous          string
		width             int
		readOnly          bool
		folded            bool
		dark              bool
	}{
		{name: "text", frontmatter: "title: Notes\nauthor: Writer", width: 900},
		{name: "wrapped-tags", frontmatter: "tags: [Reading, Design, Research, Writing, History, Science, Mathematics]", width: 480},
		{name: "read-only", frontmatter: "title: Notes\ntags: [Reading, Design]", width: 900, readOnly: true},
		{name: "folded", frontmatter: "title: Notes", width: 900, folded: true},
		{name: "switch-to-taller", previous: "title: Previous", frontmatter: "title: Notes\nauthor: Writer\ntags: [Reading, Design, Research]", width: 480, dark: true},
		{name: "switch-to-shorter", previous: "title: Previous\nauthor: Writer\ntags: [Reading, Design, Research]", frontmatter: "title: Notes", width: 480},
		{name: "no-properties", width: 900},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "Body text"
			if tc.frontmatter != "" {
				source = "---\n" + tc.frontmatter + "\n---\n\n" + source
			}
			var e *Editor
			tt := ui.NewTester(func(c *ui.Context) {
				if e == nil {
					return
				}
				w, _ := c.Size()
				View(c, e, Options{Width: w, Theme: c.Theme()})
			}, tc.width, 650)
			tt.SetDark(tc.dark)
			if tc.previous != "" {
				e = New("---\n" + tc.previous + "\n---\n\nPrevious body")
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
			}
			e = New(source)
			e.ReadOnly, e.propsFolded, e.RequestFocus = tc.readOnly, tc.folded, true
			// Measure the first visible frame; opening may finish layout before
			// exposing the document, but must never show its estimated position.
			visible := false
			for frame := 0; frame < 4; frame++ {
				tt.Frame()
				if _, visible = tt.Find("文档"); visible {
					break
				}
				tt.Advance(16 * time.Millisecond)
			}
			if !visible {
				t.Fatal("document did not become visible after opening")
			}
			_, dy := e.visualOffset(e.rows[0])
			firstY := e.rows[0].rect.Y + dy
			for frame := 1; frame <= 12; frame++ {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
				_, dy = e.visualOffset(e.rows[0])
				if y := e.rows[0].rect.Y + dy; math.Abs(float64(y-firstY)) > 0.1 {
					t.Fatalf("body moved after opening: frame=%d firstY=%v currentY=%v properties=%+v", frame, firstY, y, e.header.propsRect)
				}
			}
			if e.RequestFocus || !e.focused {
				t.Fatal("opening did not give the document its requested focus")
			}
			if tc.frontmatter != "" && !tc.folded {
				if r := e.header.propsRect; r.H <= 0 || firstY < r.Y+r.H {
					t.Fatalf("visible body overlaps properties: bodyY=%v properties=%+v", firstY, r)
				}
			}
		})
	}
}

func TestPropertyCommitKeepsBodyPosition(t *testing.T) {
	for _, tc := range []struct {
		field, value, target, want string
	}{
		{"date", "2026-12-01", "December 24, 2026", "2026-12-24"},
		{"when", "2026-12-01T14:30:00", "December 24, 2026", "2026-12-24T14:30:00"},
		{"done", "false", "done", "true"},
		{"title", "Notes", "title", "Revised"},
		{"count", "12", "count", "23"},
		{"aliases", "[First, Second]", "First", "Revised"},
		{"tags", "[Reading]", "tags", "Design"},
		{"rename", "Notes", "属性名", "renamed"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			note := "---\n" + tc.field + ": " + tc.value + "\nauthor: Writer\nnotes: [one, two]\n---\n\nBody text"
			e, tt := newTester(note + strings.Repeat("\n\nAnother paragraph", 8))
			defer tt.Close()
			tt.Advance(time.Second)
			tt.Scroll(400, 520, 0, 32)
			tt.Advance(time.Second)
			body, h, scroll := e.indexedRow(0).rect, e.header.propsRect.H, e.Scroll.Y
			before := tt.Image()
			add, ok := tt.Find("添加属性")
			if !ok || scroll == 0 {
				t.Fatalf("expected visible properties on a scrolled page: add=%v scroll=%v", add, scroll)
			}
			// Drive the commit without settling. A missing row can return by
			// the next frame and still have supplied a truncated height.
			click := func(label string) {
				t.Helper()
				if err := tt.Tester.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			switch tc.field {
			case "date", "when":
				click(tc.field)
				tt.Frame()
				click(tc.target)
			case "done":
				click(tc.target)
			default:
				click(tc.target)
				tt.Frame()
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type(tc.want)
				tt.Tester.Key(0, ui.KeyEnter)
			}
			for frame := 0; frame < 8; frame++ {
				b, visible := tt.Find("添加属性")
				if !visible || b != add || e.header.propsRect.H != h || e.propsEdit.height != h {
					t.Fatalf("frame %d: add=%v want=%v, height=%v measured=%v want=%v", frame, b, add, e.header.propsRect.H, e.propsEdit.height, h)
				}
				if r := e.indexedRow(0).rect; r != body || e.firstBlockMotionDY() != 0 || e.Scroll.Y != scroll {
					t.Fatalf("frame %d: body=%v want=%v offset=%v scroll=%v want=%v", frame, r, body, e.firstBlockMotionDY(), e.Scroll.Y, scroll)
				}
				// The date popup can stay open to the right of this text.
				after := tt.Image()
				for y := int(body.Y - scroll); y < int(body.Y+body.H-scroll); y++ {
					x := int(body.X)
					start, end := before.PixOffset(x, y), before.PixOffset(x+100, y)
					if !bytes.Equal(before.Pix[start:end], after.Pix[start:end]) {
						t.Fatalf("frame %d: body pixels changed at y=%d", frame, y)
					}
				}
				tt.Tester.Frame()
			}
			if !strings.Contains(e.Doc.Frontmatter, tc.want) {
				t.Fatalf("edit not committed: %q", e.Doc.Frontmatter)
			}
		})
	}
}

func TestPropertyListBlurKeepsFollowingEdit(t *testing.T) {
	e, tt := newTester("---\naliases: [First]\ndone: false\nauthor: Writer\n---\n\nBody")
	defer tt.Close()
	tt.Advance(time.Second)
	body := e.indexedRow(0).rect
	if err := tt.Click("aliases"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Second")
	// Leaving the list expands it to three YAML lines during the click.
	if err := tt.Tester.Click("done"); err != nil {
		t.Fatal(err)
	}
	for frame := 0; frame < 8; frame++ {
		if _, ok := tt.Find("author"); !ok || e.indexedRow(0).rect != body || e.firstBlockMotionDY() != 0 {
			t.Fatalf("frame %d: author=%v body=%v want=%v offset=%v", frame, ok, e.indexedRow(0).rect, body, e.firstBlockMotionDY())
		}
		tt.Tester.Frame()
	}
	if e.Doc.Frontmatter != "aliases:\n  - First\n  - Second\ndone: true\nauthor: Writer" {
		t.Fatalf("wrong field after list edit: %q", e.Doc.Frontmatter)
	}
}

func TestPropertyTagPickerKeepsChoicesOnCommit(t *testing.T) {
	e := New("---\ntags: [Reading]\nauthor: Writer\n---\n\nBody")
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{Width: 900, Theme: c.Theme(), PropertyTags: func() []string {
			return []string{"Design", "Research", "Writing"}
		}})
	}, 900, 650)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("tags"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	last, ok := tt.Find("Writing")
	if !ok {
		t.Fatal("missing last choice")
	}
	if err := tt.Tester.Click("Design"); err != nil {
		t.Fatal(err)
	}
	if r, ok := tt.Find("Writing"); !ok || r != last || !strings.Contains(e.Doc.Frontmatter, "Design") {
		t.Fatalf("tag selection truncated the picker: last=%v want=%v note=%q", r, last, e.Doc.Frontmatter)
	}
	tt.Frame()
	if err := tt.Click("搜索或新增标签"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Fieldwork")
	tt.Tester.Key(0, ui.KeyEnter)
	if !tt.HasText("Writing") || !tt.HasText("Fieldwork") || !strings.Contains(e.Doc.Frontmatter, "Fieldwork") {
		t.Fatalf("keyboard selection hid the choices: %q", e.Doc.Frontmatter)
	}
}

func TestPropertyDeleteKeepsFollowingRows(t *testing.T) {
	e, tt := newTester("---\ndate: 2026-12-01\nactive: false\nauthor: Writer\n---\n\nBody")
	defer tt.Close()
	tt.Advance(time.Second)
	tt.SetReduceMotion(true)
	start := e.indexedRow(0).rect.Y
	if err := tt.Tester.Click("删除属性"); err != nil {
		t.Fatal(err)
	}
	for frame := 0; frame < 6; frame++ {
		for _, label := range []string{"active", "author", "添加属性"} {
			if _, ok := tt.Find(label); !ok {
				t.Fatalf("frame %d: missing %q", frame, label)
			}
		}
		if y := e.indexedRow(0).rect.Y; y < start-propsRowH || y > start {
			t.Fatalf("frame %d: body moved from %v to %v for one deletion", frame, start, y)
		}
		tt.Tester.Frame()
	}
	if e.indexedRow(0).rect.Y != start-propsRowH || e.Doc.Frontmatter != "active: false\nauthor: Writer" {
		t.Fatalf("unexpected deletion: body=%v note=%q", e.indexedRow(0).rect, e.Doc.Frontmatter)
	}
}

func TestParseProperties(t *testing.T) {
	fm := "title:\n" +
		"date: 2026-05-24\n" +
		"# a comment\n" +
		"tag:\n  - Evergreen\n  - \"历史存档\"\n" +
		"aliases: [one, 'two']\n" +
		"description: 什么时候: 自由\n" +
		"note: |\n  first line\n  second line\n" +
		"show: true\n" +
		"meta:\n  a: 1\n" +
		"ref: &x anchor\n"
	got := parseProperties(fm)
	want := []property{
		{key: "title", start: 0, end: 1},
		{key: "date", values: []string{"2026-05-24"}, start: 1, end: 2},
		{key: "tag", values: []string{"Evergreen", "历史存档"}, list: true, start: 3, end: 6},
		{key: "aliases", values: []string{"one", "two"}, list: true, start: 6, end: 7},
		{key: "description", values: []string{"什么时候: 自由"}, start: 7, end: 8, fixed: true},
		{key: "note", values: []string{"first line second line"}, start: 8, end: 11, fixed: true},
		{key: "show", values: []string{"true"}, start: 11, end: 12},
		{key: "meta", values: []string{"a: 1"}, start: 12, end: 14, fixed: true},
		{key: "ref", values: []string{"&x anchor"}, start: 14, end: 15, fixed: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if parseProperties("") != nil {
		t.Fatal("no frontmatter, no properties")
	}
}

// Editing a property rewrites its lines only: comments and the other keys
// keep their text, and the history takes each edit back in one step.
func TestPropertyEditsKeepOtherLines(t *testing.T) {
	md := "---\n# kept comment\ntitle: Notes\ntags: [a, b]\nnote: |\n  keep me\nflag: false\n---\n\nBody"
	e, _ := newTester(md)
	e.properties()
	at := func(key string) int {
		for i, p := range e.properties() {
			if p.key == key {
				return i
			}
		}
		t.Fatalf("no property %q in %+v", key, e.properties())
		return -1
	}
	e.setProperty(at("title"), []string{"Notes: draft"}, false)
	e.setProperty(at("tags"), []string{"a", "b", "c"}, true)
	e.renameProperty(at("flag"), "done")
	e.setProperty(at("done"), []string{"true"}, false)
	want := "# kept comment\ntitle: \"Notes: draft\"\ntags:\n  - a\n  - b\n  - c\nnote: |\n  keep me\ndone: true"
	if e.Doc.Frontmatter != want {
		t.Fatalf("frontmatter %q\nwant %q", e.Doc.Frontmatter, want)
	}
	if !e.addProperty("status") || e.addProperty("status") || e.addProperty("icon") || e.addProperty("a: b") {
		t.Fatal("a new name, then the same, a reserved and a broken one")
	}
	e.deleteProperty(at("title"))
	if strings.Contains(e.Doc.Frontmatter, "title") || !strings.HasSuffix(e.Doc.Frontmatter, "done: true\nstatus:") {
		t.Fatalf("delete and add: %q", e.Doc.Frontmatter)
	}
	md2 := ExportMarkdown(e.Doc)
	if !strings.HasPrefix(md2, "---\n# kept comment\n") || !strings.Contains(md2, "note: |\n  keep me\n") {
		t.Fatalf("exported %q", md2)
	}
	for range 6 {
		e.Undo()
	}
	if e.Doc.Frontmatter != "# kept comment\ntitle: Notes\ntags: [a, b]\nnote: |\n  keep me\nflag: false" {
		t.Fatalf("undone to %q", e.Doc.Frontmatter)
	}
}

// The properties show above the first block, unfolded at first; their
// toggle folds them to one row and the blocks move up with them.
func TestPropertiesShowAndFold(t *testing.T) {
	e, tt := newTester("---\ntitle: Notes\ntag:\n  - a\n  - b\ncover: gradient:sea\n---\n\nBody text")
	tt.Frame()
	if len(e.properties()) != 2 || !tt.HasText("tag") {
		t.Fatalf("properties %+v not shown", e.properties())
	}
	open := e.rows[0].rect.Y
	if r := e.header.propsRect; r.H == 0 || open < r.Y+r.H {
		t.Fatalf("first block at %v overlaps the properties %+v", open, r)
	}
	if err := tt.Click("笔记属性"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !e.propsFolded || tt.HasText("tag") {
		t.Fatal("the toggle folds the properties")
	}
	if folded := e.rows[0].rect.Y; folded >= open {
		t.Fatalf("first block at %v once folded, %v open", folded, open)
	}
	// Folding only shows less: the frontmatter is the document's as read.
	if md := ExportMarkdown(e.Doc); !strings.HasPrefix(md, "---\n") || !strings.Contains(md, "tag:\n  - a\n  - b") {
		t.Fatalf("frontmatter changed: %q", md)
	}
}

// The list's fields edit the properties: text commits on Enter, a check box
// on a click, a new property takes the name typed; a property only shown
// has no field, and a locked page shows them all without fields.
func TestPropertiesEditInPlace(t *testing.T) {
	e, tt := newTester("---\ntitle: Notes\ndone: false\nnote: |\n  keep\n---\n\nBody")
	tt.Frame()
	tt.Frame()
	field, ok := tt.Find("title")
	if !ok {
		t.Fatal("no field for the title")
	}
	tt.Move(field.X+field.W/2, field.Y+field.H/2)
	tt.ClickAt(field.X+field.W-4, field.Y+field.H/2)
	tt.Frame()
	tt.Type(" v2")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !strings.Contains(e.Doc.Frontmatter, "title: Notes v2") {
		t.Fatalf("text not committed: %q", e.Doc.Frontmatter)
	}
	if err := tt.Click("done"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !strings.Contains(e.Doc.Frontmatter, "done: true") {
		t.Fatalf("check box not committed: %q", e.Doc.Frontmatter)
	}
	if _, ok := e.propsEdit.focused["value:note"]; ok || !tt.HasText("note") {
		t.Fatal("a block scalar has a field, or does not show")
	}
	if err := tt.Click("添加属性"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	tt.Type("status")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !strings.HasSuffix(e.Doc.Frontmatter, "\nstatus:") || e.propsEdit.adding {
		t.Fatalf("property not added: %q", e.Doc.Frontmatter)
	}
	tt.Frame()
	if err := tt.Click("删除属性"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if strings.Contains(e.Doc.Frontmatter, "title") {
		t.Fatalf("property not deleted: %q", e.Doc.Frontmatter)
	}
	e.SetReadOnly(true)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("删除属性"); ok || !tt.HasText("done") {
		t.Fatal("a locked page edits its properties")
	}
}

// A list property edits as chips: Enter and a comma add what was typed,
// a chip's minus button takes the tag out, and the input empties after each.
func TestTagListAddsAndRemoves(t *testing.T) {
	e, tt := newTester("---\ntags:\n  - Design\n---\n\nBody")
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	field, ok := tt.Find("tags")
	if !ok {
		t.Fatal("no input for the tags")
	}
	tt.ClickAt(field.X+field.W/2, field.Y+field.H/2)
	tt.Frame()
	tt.Type("AI")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Type("prompt,")
	tt.Frame()
	tt.Frame()
	if got := parseProperties(e.Doc.Frontmatter); len(got) != 1 || strings.Join(got[0].values, "|") != "Design|AI|prompt" {
		t.Fatalf("tags not added: %q", e.Doc.Frontmatter)
	}
	if e.propsEdit.drafts["tags:tags"] != "" {
		t.Fatalf("input kept %q", e.propsEdit.drafts["tags:tags"])
	}
	chip, ok := tt.Find("AI")
	if !ok {
		t.Fatal("missing added tag")
	}
	tt.Move(chip.X+chip.W/2, chip.Y+chip.H/2)
	if err := tt.Click("移除标签 AI"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := parseProperties(e.Doc.Frontmatter); strings.Join(got[0].values, "|") != "Design|prompt" {
		t.Fatalf("tag not removed: %q", e.Doc.Frontmatter)
	}
	e.SetReadOnly(true)
	tt.Frame()
	label, ok := tt.Find("Design")
	if !ok {
		t.Fatal("missing tag on a locked note")
	}
	tt.Move(label.Center().X, label.Center().Y)
	if _, ok := tt.Find("移除标签 Design"); ok {
		t.Fatal("remove button on a locked note")
	}
}

func TestTagChipCentersLabelAndFloatsRemoveButton(t *testing.T) {
	for _, text := range []string{"i", "阅读", "Design", "一个需要换行显示的长标签"} {
		t.Run(text, func(t *testing.T) {
			removed := 0
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Row(c).Width(126).Padding(12).AlignItems(ui.Center).Children(func() {
					tagChip(c, text, func() { removed++ }).Label("chip")
				})
			}, 160, 130)
			defer tt.Close()
			tt.Frame()
			chip, ok := tt.Find("chip")
			label, found := tt.Find(text)
			if !ok || !found || math.Abs(float64(chip.Center().X-label.Center().X)) > 0.5 ||
				math.Abs(float64(chip.Center().Y-label.Center().Y)) > 0.5 {
				t.Fatalf("label %+v not centered in chip %+v", label, chip)
			}
			if chip.W > 102.5 || math.Abs(float64(chip.W-label.W-16)) > 0.5 {
				t.Fatalf("chip %+v exceeds its row or reserves space beyond label %+v and padding", chip, label)
			}
			rest := tt.Image()
			tt.Move(label.Center().X, label.Center().Y)
			x, ok := tt.Find("移除标签 " + text)
			if !ok || x.X < label.X+label.W-0.5 || x.X >= chip.X+chip.W || x.Y >= label.Y ||
				x.X+x.W > chip.X+chip.W+4.5 || x.Y < chip.Y-4.5 {
				t.Fatalf("remove button %+v outside corner or over label %+v in %+v", x, label, chip)
			}
			if got, _ := tt.Find(text); got != label || bytes.Equal(rest.Pix, tt.Image().Pix) {
				t.Fatalf("hover must reveal the button without moving the label: %+v -> %+v", label, got)
			}
			if x.W != 12 || x.H != 12 {
				t.Fatalf("unexpected remove target size: %+v", x)
			}
			tt.Move(x.X+1, x.Y+1)
			if bytes.Equal(rest.Pix, tt.Image().Pix) {
				t.Fatal("remove button vanished while the pointer was over its outer corner")
			}
			tt.Move(0, 0)
			if !bytes.Equal(rest.Pix, tt.Image().Pix) {
				t.Fatal("chip did not return to its resting appearance")
			}
			tt.ClickAt(x.X+x.W-1, x.Y+1)
			tt.Move(label.Center().X, label.Center().Y)
			tt.ClickAt(label.X+label.W-1, label.Y+1)
			if removed != 0 {
				t.Fatal("clicking the empty gap or the label removed a tag")
			}
			tt.ClickAt(x.Center().X, x.Center().Y)
			if removed != 1 {
				t.Fatalf("corner click removed %d tags", removed)
			}
		})
	}
}

func TestTagChipRoundRemoveIcon(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Row(c).Padding(12).Children(func() { tagChip(c, "阅读", func() {}) })
		}, 160, 80)
		defer tt.Close()
		tt.SetDark(dark)
		tt.SetScale(2)
		tt.Frame()
		label, _ := tt.Find("阅读")
		rest := tt.Image()
		tt.Move(label.Center().X, label.Center().Y)
		x, ok := tt.Find("移除标签 阅读")
		if !ok {
			t.Fatal("missing remove button")
		}
		hover := tt.Image()
		cx, cy := int(math.Round(float64(x.Center().X*2))), int(math.Round(float64(x.Center().Y*2)))
		fill := hover.RGBAAt(cx, cy-8)
		// Sample the disk on the axes and outside its top corners.
		for _, dx := range []int{-9, 8} {
			if hover.RGBAAt(cx+dx, cy) == rest.RGBAAt(cx+dx, cy) ||
				hover.RGBAAt(cx+dx, cy-9) != rest.RGBAAt(cx+dx, cy-9) {
				t.Fatalf("expected a round background, dark=%t", dark)
			}
		}
		for _, dx := range []int{-4, 0, 3} {
			if hover.RGBAAt(cx+dx, cy) == fill || hover.RGBAAt(cx+dx, cy-4) != fill || hover.RGBAAt(cx+dx, cy+3) != fill {
				t.Fatalf("expected a centered minus on the remove button, dark=%t", dark)
			}
		}
	}
}

func TestTagChipFocusRevealsRemoveButton(t *testing.T) {
	removed := 0
	tt := ui.NewTester(func(c *ui.Context) {
		tagChip(c, "Reading", func() { removed++ })
	}, 160, 80)
	defer tt.Close()
	tt.Frame()
	rest := tt.Image()
	tt.Key(0, ui.KeyTab)
	if bytes.Equal(rest.Pix, tt.Image().Pix) {
		t.Fatal("keyboard focus did not show the remove button")
	}
	tt.Key(0, ui.KeyEnter)
	if removed != 1 {
		t.Fatalf("keyboard removed %d tags, want 1", removed)
	}
}

func TestPropertyHoverKeepsGeometry(t *testing.T) {
	_, tt := newTester("---\ntitle: A stable title\nother: Notes\n---\n\nBody")
	for range 3 {
		tt.Frame()
	}
	before, ok := tt.Find("title")
	if !ok {
		t.Fatal("missing title field")
	}
	for range 6 {
		tt.Move(before.X+before.W/2, before.Y+before.H/2)
		tt.Frame()
		if got, _ := tt.Find("title"); got != before {
			t.Fatalf("hover moved title: %+v -> %+v", before, got)
		}
		tt.Move(0, 0)
		tt.Frame()
	}
}

func TestPropertyHoverKeepsText(t *testing.T) {
	e, tt := newTester("---\ntitle: Reading notes\ncount: 123\nlink: https://example.org\nempty:\n---\n\nBody")
	defer tt.Close()
	tt.Advance(time.Second)
	tt.Frame()
	original := e.Doc.Frontmatter
	// Only the border and row actions may change. A field can still be
	// accessible and correctly sized even when it no longer paints text.
	ink := func(img *image.RGBA, r ui.Rect) int {
		box := image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H)).Inset(5)
		bg := img.RGBAAt(box.Min.X, box.Min.Y)
		n := 0
		for y := box.Min.Y; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Max.X; x++ {
				if img.RGBAAt(x, y) != bg {
					n++
				}
			}
		}
		return n
	}
	before := tt.Image()
	for _, label := range []string{"属性名", "title", "count", "link", "empty"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		want := ink(before, r)
		if want == 0 {
			t.Fatalf("%q was blank before hover", label)
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		if got := ink(tt.Image(), r); got != want {
			t.Errorf("%q ink on hover = %d pixels, want %d", label, got, want)
		}
		tt.Move(0, 0)
		if got := ink(tt.Image(), r); got != want {
			t.Errorf("%q ink after hover = %d pixels, want %d", label, got, want)
		}
	}
	if e.Doc.Frontmatter != original {
		t.Fatal("hover changed the note")
	}
}

// Expanding note properties must keep its measured height intact, smoothly
// advance its clip height without extra pointer input, and reveal every row
// once the body finishes sliding.
func TestPropertiesExpandRevealsWithoutPointerMove(t *testing.T) {
	md := "---\ntitle: Architecture Notes\nauthor: Alice\ntags:\n  - Reading\n  - Design\n  - Research\n  - Writing\n  - History\n  - Science\n---\n\nFirst body paragraph."
	e, tt := newTester(md)
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	settledHeight := e.propsEdit.height
	if settledHeight <= propsToggleH {
		t.Fatalf("expected expanded properties height > %d, got %v", propsToggleH, settledHeight)
	}

	if err := tt.Click("笔记属性"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(400 * time.Millisecond)
	if !e.propsFolded {
		t.Fatal("properties did not collapse")
	}
	if e.propsEdit.height != settledHeight {
		t.Fatalf("collapse altered cached height: got %v want %v", e.propsEdit.height, settledHeight)
	}

	// Re-expand and advance time without moving the pointer or calling tt.Frame.
	if err := tt.Click("笔记属性"); err != nil {
		t.Fatal(err)
	}
	if e.propsFolded {
		t.Fatal("properties did not expand")
	}
	if e.propsEdit.height != settledHeight {
		t.Fatalf("expand clobbered cached height with collapsed bounds: got %v want %v", e.propsEdit.height, settledHeight)
	}
	tt.Advance(400 * time.Millisecond)
	if dy := e.firstBlockMotionDY(); math.Abs(float64(dy)) > 0.5 {
		t.Fatalf("body slide did not settle after expand: dy=%v", dy)
	}
	titleBox, ok := tt.Find("title")
	if !ok || titleBox.W <= 0 || titleBox.H <= 0 {
		t.Fatalf("expanded property stayed clipped without pointer move: ok=%v box=%+v", ok, titleBox)
	}
	if bodyTop := e.indexedRow(0).rect.Y; bodyTop < e.header.propsRect.Y+e.header.propsRect.H {
		t.Fatalf("body overlaps expanded properties: bodyTop=%v propsRect=%+v", bodyTop, e.header.propsRect)
	}

	// Opening collapsed (height == 0) with wrapped tags must also expand cleanly
	// under both normal motion and ReduceMotion.
	for _, reduceMotion := range []bool{false, true} {
		name := "motion"
		if reduceMotion {
			name = "reduce-motion"
		}
		t.Run(name, func(t *testing.T) {
			ed := New(md)
			ed.propsFolded = true
			tester := ui.NewTesterWith(func(c *ui.Context) {
				w, _ := c.Size()
				View(c, ed, Options{Width: w, Theme: c.Theme()})
			}, 480, 650, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduceMotion}})
			tester.Frame()
			tester.Advance(400 * time.Millisecond)
			if err := tester.Click("笔记属性"); err != nil {
				t.Fatal(err)
			}
			tester.Advance(400 * time.Millisecond)
			box, found := tester.Find("title")
			if !found || box.W <= 0 || box.H <= 0 {
				t.Fatalf("first expand from folded stayed hidden: found=%v box=%+v", found, box)
			}
			if ed.propsEdit.height <= propsToggleH {
				t.Fatalf("first expand did not record measured height: %v", ed.propsEdit.height)
			}
			if bodyTop := ed.indexedRow(0).rect.Y; bodyTop < ed.header.propsRect.Y+ed.header.propsRect.H {
				t.Fatalf("body overlaps wrapped properties after first expand: bodyTop=%v propsRect=%+v", bodyTop, ed.header.propsRect)
			}
		})
	}
}

// Toggling properties or frontmatter shifts all body geometry via relayoutHeader
// and must match a full document layout in both direct and virtualized modes.
func TestRelayoutHeaderMatchesFullLayout(t *testing.T) {
	for _, tc := range []struct {
		name     string
		sections int
		wantLazy bool
	}{
		{name: "direct", sections: 8, wantLazy: false},
		{name: "virtualized", sections: 400, wantLazy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sb strings.Builder
			sb.WriteString("---\ntitle: Notes\nauthor: Alice\ntags:\n  - Go\n  - MyGo\n---\n\n")
			for i := range tc.sections {
				fmt.Fprintf(&sb, "## Heading %d\n\nParagraph %d with text.\n\n", i, i)
				if i%10 == 0 {
					sb.WriteString("```go\nfunc f() {}\n```\n\n")
				}
				if i%15 == 0 {
					sb.WriteString("| A | B |\n| - | - |\n| 1 | 2 |\n\n")
				}
			}
			sb.WriteString("Ref[^1]\n\n[^1]: Footnote body.\n")
			e := New(sb.String())
			var theme *ui.Theme
			tt := ui.NewTester(func(c *ui.Context) {
				theme = c.Theme()
				w, _ := c.Size()
				View(c, e, Options{Width: w, Theme: theme})
			}, 960, 720)
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			if e.hasLazyY != tc.wantLazy {
				t.Fatalf("hasLazyY=%v want %v (rows=%d)", e.hasLazyY, tc.wantLazy, len(e.rows))
			}
			o := Options{Width: 960, Theme: theme}
			e.propsFolded = true
			e.layout(o)

			gotHeight, gotEnd, gotFoot := e.height, e.contentEnd, e.footnoteSectionTop
			gotRows := make([]ui.Rect, len(e.rows))
			for i := range e.rows {
				gotRows[i] = e.indexedRow(i).rect
			}
			gotHandles := make([]float32, len(e.handles))
			for i := range e.handles {
				gotHandles[i] = e.indexedHandle(i).top
			}
			gotOutlines := make([]float32, len(e.outline))
			for i := range e.outline {
				gotOutlines[i] = e.indexedOutline(i).y
			}

			// Force a full layout and verify exact geometric parity.
			e.ready = false
			e.layout(o)
			if math.Abs(float64(gotHeight-e.height)) > 0.05 || math.Abs(float64(gotEnd-e.contentEnd)) > 0.05 || math.Abs(float64(gotFoot-e.footnoteSectionTop)) > 0.05 {
				t.Fatalf("totals mismatch: got (h=%v end=%v foot=%v) want (h=%v end=%v foot=%v)",
					gotHeight, gotEnd, gotFoot, e.height, e.contentEnd, e.footnoteSectionTop)
			}
			for i := range e.rows {
				want := e.indexedRow(i).rect
				if math.Abs(float64(gotRows[i].Y-want.Y)) > 0.05 || math.Abs(float64(gotRows[i].H-want.H)) > 0.05 {
					t.Fatalf("row %d mismatch: got %+v want %+v", i, gotRows[i], want)
				}
			}
			for i := range e.handles {
				want := e.indexedHandle(i).top
				if math.Abs(float64(gotHandles[i]-want)) > 0.05 {
					t.Fatalf("handle %d mismatch: got %v want %v", i, gotHandles[i], want)
				}
			}
			for i := range e.outline {
				want := e.indexedOutline(i).y
				if math.Abs(float64(gotOutlines[i]-want)) > 0.05 {
					t.Fatalf("outline %d mismatch: got %v want %v", i, gotOutlines[i], want)
				}
			}
		})
	}
}

func TestFoldedPropertiesInvalidatesHeightOnPageChange(t *testing.T) {
	e := New("---\ntags:\n  - alpha\n  - beta\nauthor: Alice\n---\n\nBody\n")
	zoom := float32(1.0)
	tt := ui.NewTester(func(c *ui.Context) {
		w, _ := c.Size()
		View(c, e, Options{Width: w, Theme: c.Theme(), Zoom: zoom})
	}, 900, 600)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Advance(20 * time.Millisecond)
	tt.Frame()
	if e.propsEdit.height <= 0 {
		t.Fatalf("expected measured properties height, got %v", e.propsEdit.height)
	}
	e.propsFolded = true
	tt.Frame()
	zoom = 1.5
	tt.Frame()
	if e.propsEdit.height != 0 {
		t.Fatalf("zoom change while folded did not invalidate cached properties height: %v", e.propsEdit.height)
	}
}
