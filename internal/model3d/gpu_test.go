package model3d

import (
	"bytes"
	"context"
	"image"
	"testing"
)

func TestSessionRenderWireframePanAndReuse(t *testing.T) {
	m, err := Parse(triangleGLB())
	if err != nil {
		t.Fatal(err)
	}
	s, err := m.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	t.Logf("3D session backend=%s gpu=%v", s.Backend(), s.GPU())

	view := View{Width: 160, Height: 120, Distance: 3}
	buf := image.NewRGBA(image.Rect(0, 0, view.Width, view.Height))
	out, err := s.RenderInto(context.Background(), view, buf)
	if err != nil {
		t.Fatal(err)
	}
	if out != buf {
		t.Fatal("expected RenderInto to reuse matching RGBA buffer")
	}
	if out.RGBAAt(80, 60).A == 0 {
		t.Fatal("solid session frame did not render triangle")
	}
	solidCopy := bytes.Clone(out.Pix)

	panView := view
	panView.PanX = 0.8
	if _, err := s.RenderInto(context.Background(), panView, buf); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(solidCopy, buf.Pix) {
		t.Fatal("panning did not shift rendered image")
	}

	wireView := view
	wireView.Wireframe = true
	if _, err := s.RenderInto(context.Background(), wireView, buf); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(solidCopy, buf.Pix) {
		t.Fatal("wireframe render matched solid render")
	}
}

func BenchmarkSessionDenseRender(b *testing.B) {
	m := denseModel(582) // 677,448 triangles
	s, err := m.NewSession()
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	view := View{Width: 1000, Height: 800, Yaw: .45, Pitch: .2, Distance: 3}
	buf := image.NewRGBA(image.Rect(0, 0, view.Width, view.Height))
	if _, err := s.RenderInto(context.Background(), view, buf); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		view.Yaw += 0.02
		if _, err := s.RenderInto(context.Background(), view, buf); err != nil {
			b.Fatal(err)
		}
	}
}
