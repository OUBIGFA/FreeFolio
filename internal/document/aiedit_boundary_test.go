package document

import "testing"

// A range ending where the next leaf starts covers the previous leaf whole;
// one ending at an empty leaf keeps that leaf instead of stepping past it.
func TestCaptureEditAtLeafBoundaries(t *testing.T) {
	d := New()
	d.Blocks = []*Block{NewBlock("paragraph", "hello"), NewBlock("paragraph", "after")}
	e := NewEngine(d)
	target, err := e.CaptureEdit(0, 6)
	if err != nil {
		t.Fatal(err)
	}
	if a, z, err := e.ResolveEdit(target); err != nil || a != 0 || z != 5 || target.Text != "hello" || len(target.Blocks) != 1 {
		t.Fatalf("next leaf start: %d %d %v %+v", a, z, err, target)
	}

	d = New()
	d.Blocks = []*Block{NewBlock("paragraph", "hello"), NewBlock("paragraph", ""), NewBlock("paragraph", "after")}
	e = NewEngine(d)
	empty := e.LeafAtIndex(1)
	target, err = e.CaptureEdit(0, empty.End)
	if err != nil {
		t.Fatal(err)
	}
	if a, z, err := e.ResolveEdit(target); err != nil || a != 0 || z != empty.End || len(target.Blocks) != 2 {
		t.Fatalf("empty leaf: %d %d %v %+v", a, z, err, target)
	}
}
