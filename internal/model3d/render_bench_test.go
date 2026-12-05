package model3d

import (
	"context"
	"math"
	"testing"

	"github.com/fogleman/fauxgl"
)

// A dense curved surface reproduces generated geometry without downloading a
// model or including user assets in the repository.
func denseModel(steps int) *Model {
	p := part{transform: fauxgl.Identity(), color: fauxgl.Color{R: .72, G: .75, B: .79, A: 1}}
	for y := 0; y <= steps; y++ {
		for x := 0; x <= steps; x++ {
			u, v := float64(x)/float64(steps)*math.Pi*2, float64(y)/float64(steps)*math.Pi
			n := [3]float32{float32(math.Sin(v) * math.Cos(u)), float32(math.Cos(v)), float32(math.Sin(v) * math.Sin(u))}
			p.positions = append(p.positions, n)
			p.normals = append(p.normals, n)
		}
	}
	for y := 0; y < steps; y++ {
		for x := 0; x < steps; x++ {
			i := uint32(y*(steps+1) + x)
			p.indices = append(p.indices, i, i+1, i+uint32(steps)+1, i+1, i+uint32(steps)+2, i+uint32(steps)+1)
		}
	}
	return &Model{Faces: len(p.indices) / 3, parts: []part{p}, radius: 1}
}

func BenchmarkDenseRender(b *testing.B) {
	m := denseModel(582) // 677,448 triangles, comparable to local Hunyuan output.
	v := View{Width: 800, Height: 600, Yaw: .45, Pitch: .2, Distance: 3}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := m.Render(context.Background(), v); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDenseInteractiveRender(b *testing.B) {
	m := denseModel(582)
	if err := m.preparePreview(context.Background()); err != nil {
		b.Fatal(err)
	}
	v := View{Width: 480, Height: 360, Yaw: .45, Pitch: .2, Distance: 3, Interactive: true}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := m.Render(context.Background(), v); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(len(m.parts[0].preview)/3), "faces")
}

func BenchmarkDensePreviewPreparation(b *testing.B) {
	m := denseModel(582)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := m.preparePreview(context.Background()); err != nil {
			b.Fatal(err)
		}
	}
}
