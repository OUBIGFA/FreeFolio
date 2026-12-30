package document

import (
	"fmt"
	"strings"
	"testing"
)

func pageOf(texts ...string) *Engine {
	d := New()
	d.Blocks = nil
	for _, t := range texts {
		d.Blocks = append(d.Blocks, NewBlock("paragraph", t))
	}
	return NewEngine(d)
}

func texts(e *Engine) string {
	var out []string
	for _, b := range e.Doc.Blocks {
		out = append(out, b.Text())
	}
	return strings.Join(out, ",")
}

func ids(e *Engine, at ...int) []string {
	var out []string
	for _, i := range at {
		out = append(out, e.Doc.Blocks[i].ID)
	}
	return out
}

func TestDeleteBlocksIsOneStep(t *testing.T) {
	e := pageOf("a", "b", "c", "d")
	e.DeleteBlocks(ids(e, 2, 1))
	if texts(e) != "a,d" {
		t.Fatal(texts(e))
	}
	if leaf := e.LeafAt(e.Caret); leaf.Block.Text() != "d" {
		t.Fatal("caret should go to the block after", leaf.Block.Text())
	}
	e.Undo()
	if texts(e) != "a,b,c,d" {
		t.Fatal("undo", texts(e))
	}
	e.DeleteBlocks(ids(e, 0, 1, 2, 3))
	if texts(e) != "" || len(e.Doc.Blocks) != 1 || e.Doc.Validate() != nil {
		t.Fatal("deleting everything leaves one empty paragraph")
	}
}

func TestMoveAndShiftBlocks(t *testing.T) {
	e := pageOf("a", "b", "c", "d", "e")
	e.MoveBlocks(ids(e, 1, 2), 5)
	if texts(e) != "a,d,e,b,c" {
		t.Fatal(texts(e))
	}
	e.MoveBlocks(ids(e, 3, 4), 0)
	if texts(e) != "b,c,a,d,e" {
		t.Fatal(texts(e))
	}
	e.ShiftBlocks(ids(e, 0, 1), 1)
	if texts(e) != "a,b,c,d,e" {
		t.Fatal(texts(e))
	}
	e.ShiftBlocks(ids(e, 3, 4), 1)
	if texts(e) != "a,b,c,d,e" {
		t.Fatal("the end does not move", texts(e))
	}
	e.ShiftBlocks(ids(e, 1, 2), -1)
	if texts(e) != "b,c,a,d,e" {
		t.Fatal(texts(e))
	}
	e.Undo()
	if texts(e) != "a,b,c,d,e" {
		t.Fatal("one undo step", texts(e))
	}
}

func TestKindIndentDuplicateBlocks(t *testing.T) {
	e := pageOf("a", "b", "c")
	e.Doc.Blocks = append(e.Doc.Blocks, Table(1, 1))
	e.SetBlocksKind(ids(e, 0, 1, 3), "bullet", 0)
	if e.Doc.Blocks[0].Kind != "bullet" || e.Doc.Blocks[1].Kind != "bullet" || e.Doc.Blocks[3].Kind != "table" || e.Doc.Blocks[2].Kind != "paragraph" {
		t.Fatal("kinds", e.Doc.Blocks[0].Kind, e.Doc.Blocks[3].Kind)
	}
	e.IndentBlocks(ids(e, 0, 1), 1)
	if e.Doc.Blocks[1].Indent != 1 {
		t.Fatal("indent")
	}
	copies := e.DuplicateBlocks(ids(e, 0, 1))
	if texts(e) != "a,b,a,b,c," || len(copies) != 2 || copies[0] == e.Doc.Blocks[0].ID {
		t.Fatal(texts(e))
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}
	frag := e.BlocksFragment(ids(e, 4, 2))
	if len(frag.Blocks) != 2 || frag.Blocks[0].Text() != "a" || frag.Blocks[1].Text() != "c" {
		t.Fatal("fragment keeps page order")
	}
}

func TestBlocksCarryWhatTheyFold(t *testing.T) {
	d := New()
	d.Blocks = []*Block{{ID: NewID(), Kind: "heading", Level: 1, Runs: []Run{{Text: "h"}}, Folded: true}, NewBlock("paragraph", "x"), NewBlock("paragraph", "y")}
	d.Blocks[2] = &Block{ID: NewID(), Kind: "heading", Level: 1, Runs: []Run{{Text: "next"}}}
	e := NewEngine(d)
	e.DeleteBlocks(ids(e, 0))
	if texts(e) != "next" {
		t.Fatal("a folded heading goes with what it hides", texts(e))
	}
}

func TestToggleFoldsItsContent(t *testing.T) {
	d := New()
	toggle := &Block{ID: NewID(), Kind: "toggle", Runs: []Run{{Text: "更多"}}}
	inner := NewBlock("paragraph", "inside")
	toggle.Children = []*Block{inner}
	indentedAfter := NewBlock("paragraph", "indented-after")
	indentedAfter.Indent = 1
	after := NewBlock("paragraph", "after")
	d.Blocks = []*Block{toggle, indentedAfter, after}
	e := NewEngine(d)
	if !e.Doc.CanFold(toggle.ID) || !e.Doc.FoldableBlocks()[toggle.ID] {
		t.Fatal("a toggle always folds")
	}
	e.ToggleFold(toggle.ID)
	hidden := e.HiddenBlocks()
	if hidden[inner.ID] != toggle.ID || hidden[indentedAfter.ID] != "" || hidden[after.ID] != "" {
		t.Fatal("a folded toggle hides only its Children, not a following indented sibling", hidden)
	}
	s, err := e.Doc.Encode()
	if err != nil {
		t.Fatal(err)
	}
	back, err := Decode(s)
	if err != nil || back.Blocks[0].Folded || back.Blocks[0].Kind != "toggle" || len(back.Blocks[0].Children) != 1 || back.Blocks[1].Indent != 1 {
		t.Fatal("round trip", err)
	}
	if _, err := Decode(strings.Replace(s, fmt.Sprintf(`"version": %d`, CurrentVersion), `"version": 7`, 1)); err == nil {
		t.Fatal("a v7 document has no toggles")
	}
	// Turned into a paragraph, it no longer folds and unwraps its children cleanly.
	e.SetBlocksKind([]string{toggle.ID}, "paragraph", 0)
	if e.Doc.Blocks[0].Folded || len(e.Doc.Blocks[0].Children) != 0 || e.Doc.Blocks[1].ID != inner.ID {
		t.Fatal("converting a toggle should unwrap its children and clear Folded")
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("document invalid after converting toggle: %v", err)
	}
}

func TestEnterInToggle(t *testing.T) {
	d := New()
	toggle := &Block{ID: NewID(), Kind: "toggle", Runs: []Run{{Text: "标题"}}}
	d.Blocks = []*Block{toggle, NewBlock("paragraph", "after")}
	e := NewEngine(d)
	e.SetSelection(2, 2)
	e.Enter(false)
	tg := e.Doc.Blocks[0]
	if len(tg.Children) != 1 || tg.Children[0].Kind != "paragraph" || tg.Children[0].Indent != 0 || e.LeafAt(e.Caret).Block != tg.Children[0] {
		t.Fatal("enter at the end of an open toggle writes inside its Children")
	}
	e.Undo()
	tg = e.Doc.Blocks[0]
	e.ToggleFold(tg.ID)
	tg.Children = []*Block{{ID: NewID(), Kind: "paragraph", Runs: []Run{{Text: "in"}}}}
	e.InvalidateIndex()
	e.SetSelection(2, 2)
	e.Enter(false)
	if b := e.Doc.Blocks[1]; b.Indent != 0 || b.Text() != "" || len(e.Doc.Blocks[0].Children) != 1 {
		t.Fatal("enter at a folded toggle goes after it as a sibling", texts(e))
	}
	empty := &Block{ID: NewID(), Kind: "toggle"}
	e.Doc.Blocks = []*Block{empty}
	e.InvalidateIndex()
	e.SetSelection(0, 0)
	e.Enter(false)
	if e.Doc.Blocks[0].Kind != "paragraph" {
		t.Fatal("enter in an empty toggle turns it into a paragraph")
	}
}

func TestWordGoal(t *testing.T) {
	e := pageOf("a")
	e.SetGoal(1000)
	s, err := e.Doc.Encode()
	if err != nil || !strings.Contains(s, `"goal": 1000`) {
		t.Fatal(s, err)
	}
	if _, err := Decode(strings.Replace(s, fmt.Sprintf(`"version": %d`, CurrentVersion), `"version": 7`, 1)); err == nil {
		t.Fatal("a v7 document has no goal")
	}
	e.SetGoal(-1)
	if e.Doc.Goal != 1000 {
		t.Fatal("negative goals are ignored")
	}
	e.Undo()
	if e.Doc.Goal != 0 {
		t.Fatal("undo")
	}
}

// Exact colors and sizes are version 9's: an older document claiming
// them is damaged.
func TestExactTextColorsRequireVersion9(t *testing.T) {
	d := New()
	d.Blocks[0].Runs = []Run{{Text: "x", Style: Style{Color: "#123abc", Size: 1.5}}}
	s, err := d.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if back, err := Decode(s); err != nil || back.Blocks[0].Runs[0].Style != d.Blocks[0].Runs[0].Style {
		t.Fatal("round trip", err)
	}
	if _, err := Decode(strings.Replace(s, fmt.Sprintf(`"version": %d`, CurrentVersion), `"version": 8`, 1)); err == nil {
		t.Fatal("a v8 document has no exact colors")
	}
	d.Blocks[0].Runs[0].Style = Style{Color: "#XYZ"}
	if d.Validate() == nil {
		t.Fatal("accepted a bad color")
	}
	d.Blocks[0].Runs[0].Style = Style{Size: 9}
	if d.Validate() == nil {
		t.Fatal("accepted a bad size")
	}
}

func TestToggleFirstChildBackspaceReturnsCaretToSummary(t *testing.T) {
	first := NewBlock("paragraph", "")
	second := NewBlock("paragraph", "第二行")
	e := makeToggleDoc(false, first, second)
	tg := e.Doc.Blocks[0]

	e.FocusBlock(first.ID)
	if !e.Join(true) {
		t.Fatal("expected Backspace on empty first toggle child to be handled")
	}
	if len(tg.Children) != 1 || tg.Children[0].ID != second.ID {
		t.Fatalf("children after Backspace = %+v, want only %q", tg.Children, second.ID)
	}
	tgLeaf, ok := e.LeafByID(tg.ID)
	if !ok {
		t.Fatal("toggle summary leaf missing")
	}
	if e.Anchor != tgLeaf.End || e.Caret != tgLeaf.End {
		t.Fatalf("caret after deleting first child = (%d,%d), want toggle summary end %d", e.Anchor, e.Caret, tgLeaf.End)
	}
	if tg.Text() != "折叠标题" {
		t.Fatalf("toggle summary damaged: %q", tg.Text())
	}

	// Undo restores both children, and forward Delete (backward=false) focuses the next child.
	e.Undo()
	if len(e.Doc.Blocks[0].Children) != 2 {
		t.Fatalf("undo did not restore both children: %d", len(e.Doc.Blocks[0].Children))
	}
	e.RemoveBlock(e.Doc.Blocks[0].Children[0].ID, false)
	secLeaf, ok := e.LeafByID(second.ID)
	if !ok {
		t.Fatal("second child leaf missing")
	}
	if e.Anchor != secLeaf.Start || e.Caret != secLeaf.Start {
		t.Fatalf("caret after forward delete = (%d,%d), want second child start %d", e.Anchor, e.Caret, secLeaf.Start)
	}

	// An empty toggle with an empty child removes only the child on Backspace, not the whole toggle.
	emptyToggle := NewBlock("toggle", "")
	emptyChild := NewBlock("paragraph", "")
	emptyToggle.Children = []*Block{emptyChild}
	e2 := NewEngine(&Document{Format: "arcmd", Version: CurrentVersion, Blocks: []*Block{emptyToggle, NewBlock("paragraph", "tail")}})
	e2.FocusBlock(emptyChild.ID)
	if !e2.Join(true) {
		t.Fatal("expected Backspace on empty child of empty toggle to be handled")
	}
	if len(e2.Doc.Blocks) != 2 || e2.Doc.Blocks[0].Kind != "toggle" || len(e2.Doc.Blocks[0].Children) != 0 {
		t.Fatalf("empty toggle was unexpectedly removed: blocks=%d kind=%q children=%d", len(e2.Doc.Blocks), e2.Doc.Blocks[0].Kind, len(e2.Doc.Blocks[0].Children))
	}
}

func TestToggleContainerEditingAndDigests(t *testing.T) {
	inner := NewBlock("paragraph", "")
	e := makeToggleDoc(false, inner)
	tg := e.Doc.Blocks[0]

	// Editing the toggle summary text must keep SkeletonDigest identical and match DigestWithLeafRuns.
	skelBefore := e.Doc.SkeletonDigest()
	origDigest, err := e.Doc.Digest()
	if err != nil {
		t.Fatal(err)
	}
	origRuns := append([]Run(nil), tg.Runs...)
	e.Replace(0, 0, "新")
	if e.Doc.SkeletonDigest() != skelBefore {
		t.Fatal("text-only edit to toggle summary changed SkeletonDigest")
	}
	reconstructed, err := e.Doc.DigestWithLeafRuns(map[string][]Run{tg.ID: origRuns})
	if err != nil || reconstructed != origDigest {
		t.Fatalf("DigestWithLeafRuns mismatch: err=%v", err)
	}
	e.Undo()

	// Partial selection on toggle summary copies only the selected text without leaking Children.
	e.SetSelection(0, 2)
	frag := e.Fragment()
	if err := frag.Validate(); err != nil {
		t.Fatalf("partial toggle summary Fragment invalid: %v", err)
	}
	if len(frag.Blocks) != 1 || frag.Blocks[0].Kind != "paragraph" || len(frag.Blocks[0].Children) != 0 || frag.Blocks[0].Text() != "折叠" {
		t.Fatalf("unexpected partial toggle fragment: %+v", frag.Blocks)
	}

	// Backspace on an empty sole child removes only that child, keeping the toggle summary intact.
	e.FocusBlock(inner.ID)
	if !e.Join(true) {
		t.Fatal("expected Backspace on empty sole toggle child to be handled")
	}
	if len(e.Doc.Blocks) != 2 || e.Doc.Blocks[0].Kind != "toggle" || e.Doc.Blocks[0].Text() != "折叠标题" || len(e.Doc.Blocks[0].Children) != 0 {
		t.Fatalf("unexpected state after Backspace on empty toggle child: %+v", e.Doc.Blocks[0])
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}

	// Undo restores the child, then Backspace at start of toggle summary converts to paragraph and unwraps children.
	e.Undo()
	e.SetSelection(0, 0)
	if !e.Join(true) {
		t.Fatal("expected Backspace at start of toggle summary to convert toggle")
	}
	if len(e.Doc.Blocks) != 3 || e.Doc.Blocks[0].Kind != "paragraph" || len(e.Doc.Blocks[0].Children) != 0 || e.Doc.Blocks[1].ID != inner.ID {
		t.Fatalf("unexpected state after Backspace on toggle summary: len=%d b0=%+v", len(e.Doc.Blocks), e.Doc.Blocks[0])
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestToggleCrossBoundarySelectionReplace(t *testing.T) {
	// 1. Selection from toggle summary across all its children into a following top-level paragraph
	// must discard the covered toggle children instead of leaving them hidden inside the toggle.
	c1 := NewBlock("paragraph", "子块一")
	c2 := NewBlock("paragraph", "子块二")
	e := makeToggleDoc(false, c1, c2) // Blocks[0] = Toggle("折叠标题", [c1, c2]), Blocks[1] = P("尾部段落")
	leaves := e.Doc.Leaves()
	// Select from after "折叠" in toggle summary to after "尾部" in trailing paragraph.
	e.Replace(leaves[0].Start+2, leaves[3].Start+2, "-")
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("case 1 validate: %v", err)
	}
	if len(e.Doc.Blocks) != 1 || e.Doc.Blocks[0].Kind != "toggle" || e.Doc.Blocks[0].Text() != "折叠-ter" || len(e.Doc.Blocks[0].Children) != 0 {
		t.Fatalf("case 1 unexpected blocks: len=%d b0=%+v children=%d", len(e.Doc.Blocks), e.Doc.Blocks[0], len(e.Doc.Blocks[0].Children))
	}

	// 2. Selection from preceding paragraph into a toggle summary (without touching toggle's children)
	// must unwrap and preserve the unselected children after the merged paragraph.
	d2 := New()
	pBefore := NewBlock("paragraph", "前言内容")
	tg2 := NewBlock("toggle", "折叠标题")
	tg2.Indent = 1
	keepChild := NewBlock("paragraph", "未选中的子块")
	tg2.Children = []*Block{keepChild}
	d2.Blocks = []*Block{pBefore, tg2}
	e2 := NewEngine(d2)
	l2 := e2.Doc.Leaves()
	e2.Replace(l2[0].Start+2, l2[1].Start+2, "+")
	if err := e2.Doc.Validate(); err != nil {
		t.Fatalf("case 2 validate: %v", err)
	}
	if len(e2.Doc.Blocks) != 2 || e2.Doc.Blocks[0].Text() != "前言+标题" || e2.Doc.Blocks[1].Text() != "未选中的子块" || e2.Doc.Blocks[1].Indent != 1 {
		t.Fatalf("case 2 lost or mis-indented unselected toggle child: %+v", e2.Doc.Blocks)
	}

	// 3. Selection from toggle summary into its second child across a text child, an image, and a rule
	// must remove the fully covered intermediate children cleanly.
	imgChild := NewBlock("image", "")
	imgChild.URL = "pic.png"
	ruleChild := NewBlock("rule", "")
	e3 := makeToggleDoc(false, NewBlock("paragraph", "第一行"), imgChild, ruleChild, NewBlock("paragraph", "最后一行"))
	l3 := e3.Doc.Leaves()
	// l3: [0]=toggle, [1]="第一行", [2]=img, [3]=rule, [4]="最后一行", [5]="尾部段落"
	e3.Replace(l3[0].Start+2, l3[4].Start+2, "!")
	if err := e3.Doc.Validate(); err != nil {
		t.Fatalf("case 3 validate: %v", err)
	}
	tg3 := e3.Doc.Blocks[0]
	if tg3.Text() != "折叠!" || len(tg3.Children) != 1 || tg3.Children[0].Text() != "一行" {
		t.Fatalf("case 3 unexpected toggle state: title=%q children=%+v", tg3.Text(), tg3.Children)
	}
}

func TestToggleChildMenuOperations(t *testing.T) {
	c0 := NewBlock("paragraph", "甲")
	c1 := NewBlock("paragraph", "乙")
	c2 := NewBlock("paragraph", "丙")
	e := makeToggleDoc(false, c0, c1, c2)
	tg := e.Doc.Blocks[0]

	// InsertAfter inserts inside toggle.Children right after the target child.
	inserted := NewBlock("paragraph", "插")
	e.InsertAfter(c0.ID, inserted)
	if len(tg.Children) != 4 || tg.Children[1].ID != inserted.ID {
		t.Fatalf("InsertAfter in toggle failed: got %d children", len(tg.Children))
	}

	// ShiftBlocks moves a toggle child up/down within toggle.Children.
	if !e.ShiftBlocks([]string{inserted.ID}, 1) {
		t.Fatal("expected ShiftBlocks down on toggle child to succeed")
	}
	if tg.Children[2].ID != inserted.ID {
		t.Fatalf("expected shifted child at index 2, got %q", tg.Children[2].Text())
	}
	if !e.ShiftBlocks([]string{inserted.ID}, -1) || tg.Children[1].ID != inserted.ID {
		t.Fatal("expected ShiftBlocks up on toggle child to restore index 1")
	}

	// MoveBlockTo reorders within toggle.Children, moves out to top-level,
	// moves top-level blocks into a toggle, and blocks moving a toggle into itself.
	e.MoveBlockTo(c0.ID, tg.ID, 4)
	if tg.Children[3].ID != c0.ID {
		t.Fatalf("MoveBlockTo within toggle did not move c0 to end, got %q", tg.Children[3].Text())
	}
	e.MoveBlockTo(c0.ID, "", 0)
	if len(e.Doc.Blocks) != 3 || e.Doc.Blocks[0].ID != c0.ID || len(tg.Children) != 3 {
		t.Fatalf("MoveBlockTo out of toggle failed: top=%d b0=%q children=%d", len(e.Doc.Blocks), e.Doc.Blocks[0].Text(), len(tg.Children))
	}
	e.MoveBlockTo(c0.ID, tg.ID, 0)
	if len(e.Doc.Blocks) != 2 || tg.Children[0].ID != c0.ID {
		t.Fatalf("MoveBlockTo into toggle failed: top=%d c0=%q", len(e.Doc.Blocks), tg.Children[0].Text())
	}
	// Dropping a toggle inside itself is ignored.
	e.MoveBlockTo(tg.ID, tg.ID, 0)
	if len(e.Doc.Blocks) != 2 || e.Doc.Blocks[0].ID != tg.ID {
		t.Fatalf("MoveBlockTo into self broke doc: top=%d", len(e.Doc.Blocks))
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}

	// Duplicate on an expanded toggle puts the clone as a sibling, not inside Children.
	beforeCount := len(e.Doc.Blocks)
	beforeChildren := len(tg.Children)
	e.Duplicate(tg.ID)
	if len(e.Doc.Blocks) != beforeCount+1 || len(tg.Children) != beforeChildren {
		t.Fatalf("Duplicate(toggle) = top %d (want %d), orig children %d (want %d)", len(e.Doc.Blocks), beforeCount+1, len(tg.Children), beforeChildren)
	}
	if e.Doc.Blocks[1].Kind != "toggle" || len(e.Doc.Blocks[1].Children) != beforeChildren {
		t.Fatalf("duplicated toggle mismatch: %+v", e.Doc.Blocks[1])
	}
}

func TestToggleSummaryPreservesInlineCommentsAndImagesAcrossEdits(t *testing.T) {
	child := NewBlock("paragraph", "body")
	e := makeToggleDoc(false, child)
	tg := e.Doc.Blocks[0]
	tg.Runs = []Run{
		{Text: "标题"},
		InlineImageRun(InlineImage{URL: "badge.png", Alt: "徽章"}, Style{}),
	}
	tg.Comments = []InlineComment{{Offset: 2, Text: "<!-- summary-note -->"}}
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("initial toggle with inline image & comment invalid: %v", err)
	}
	// Trigger a structural Engine.Edit elsewhere in the document.
	e.FocusBlock(e.Doc.Blocks[1].ID)
	e.Insert(NewBlock("paragraph", "tail"))
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("after structural edit: %v", err)
	}
	if len(tg.Comments) != 1 || tg.Comments[0].Text != "<!-- summary-note -->" {
		t.Fatalf("dropStrayColors stripped toggle summary comments: %+v", tg.Comments)
	}
	if len(tg.Runs) != 2 || !tg.Runs[1].IsImage() || tg.Runs[1].Image.URL != "badge.png" {
		t.Fatalf("dropStrayColors stripped toggle summary inline image: %+v", tg.Runs)
	}
}

func makeToggleDoc(folded bool, body ...*Block) *Engine {
	d := New()
	t := NewBlock("toggle", "折叠标题")
	t.Folded = folded
	t.Children = append([]*Block(nil), body...)
	d.Blocks = []*Block{t, NewBlock("paragraph", "after")}
	return NewEngine(d)
}
