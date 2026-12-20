package model3d

import (
	"context"
	"errors"
	"image"
	"image/draw"
	"math"

	"github.com/fogleman/fauxgl"
)

type Shading uint8

const (
	Material Shading = iota
	Clay
	Normals
	Unlit
	UVChecker
)

type StudioOptions struct {
	Enabled, Grid, Axis, AO, Tone, Environment, Bones, Glyphs, Points, Depth, Raytrace, Denoise bool
	Samples                                                                                     int
	Light, Time                                                                                 float64
}

type View struct {
	Studio               StudioOptions
	Width, Height        int
	Yaw, Pitch, Distance float64
	PanX, PanY           float64
	Wireframe            bool
	Shading              Shading
	Edges, Orthographic  bool
	Interactive          bool
}

func PreviewView(width, height int, distance float64) View {
	return View{Width: width, Height: height, Yaw: .45, Pitch: .2, Distance: distance, Shading: Clay, Edges: true}
}

func ThumbnailView(size int) View {
	return View{Width: size, Height: size, Yaw: .45, Pitch: .2, Distance: 2.35, Shading: Material}
}

// Render renders one frame using hardware GPU (gogpu/wgpu) when available and
// falls back to the pure-Go CPU rasterizer otherwise.
func (m *Model) Render(ctx context.Context, v View) (*image.NRGBA, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateView(v); err != nil {
		return nil, err
	}
	if im, err := renderOneShotGPU(ctx, m, v); err == nil {
		return im, nil
	}
	return m.renderCPU(ctx, v)
}

// renderCPU is the pure-Go software fallback used when no GPU adapter is present.
func (m *Model) renderCPU(ctx context.Context, v View) (*image.NRGBA, error) {
	eye, target := cameraVectors(v)
	aspect := float64(v.Width) / float64(v.Height)
	projection := fauxgl.Perspective(45, aspect, .01, 40)
	if v.Orthographic {
		half := v.orthoHalfHeight()
		projection = fauxgl.Orthographic(-half*aspect, half*aspect, -half, half, .01, 40)
	}
	view := projection.Mul(fauxgl.LookAt(eye, target, fauxgl.V(0, 1, 0)))
	normalize := fauxgl.Scale(fauxgl.V(1/m.radius, 1/m.radius, 1/m.radius)).Mul(fauxgl.Translate(m.center.Negate()))
	dc := fauxgl.NewContext(v.Width, v.Height)
	dc.Cull = fauxgl.CullNone
	for pass := 0; pass < 2; pass++ {
		lines := pass == 1
		if !lines && v.Wireframe || lines && !v.Edges && !v.Wireframe {
			continue
		}
		dc.Wireframe = lines
		if lines && !v.Wireframe {
			dc.DepthBias = -0.00002
		}
		dc.LineWidth = 1
		for _, part := range m.parts {
			indices := part.indices
			if v.Interactive && part.preview != nil {
				indices = part.preview
			}
			transform := normalize.Mul(part.transform)
			normals := transform.Inverse().Transpose()
			shader := fauxgl.NewPhongShader(view, fauxgl.V(.4, .7, 1).Normalize(), eye)
			shader.AmbientColor = fauxgl.Color{R: .4, G: .4, B: .4, A: 1}
			shader.DiffuseColor = fauxgl.Color{R: .6, G: .6, B: .6, A: 1}
			shader.SpecularColor = fauxgl.Color{R: .08, G: .08, B: .08, A: 1}
			dc.Shader = materialShader{PhongShader: shader, texture: part.texture, unlit: part.unlit, shading: v.Shading, lines: lines, wire: v.Wireframe}
			vertexAt := func(idx uint32) fauxgl.Vertex {
				var vx fauxgl.Vertex
				vx.Position = transform.MulPosition(vector(part.positions[idx]))
				vx.Color = part.color
				if len(part.colors) > 0 {
					c := part.colors[idx]
					vx.Color = vx.Color.Mul(fauxgl.Color{R: float64(c[0]) / 65535, G: float64(c[1]) / 65535, B: float64(c[2]) / 65535, A: float64(c[3]) / 65535})
				}
				if len(part.normals) > 0 {
					vx.Normal = normals.MulDirection(vector(part.normals[idx])).Normalize()
				}
				if len(part.uv) > 0 {
					uv := part.uv[idx]
					vx.Texture = fauxgl.V(float64(uv[0]), 1-float64(uv[1]), 0)
				}
				return vx
			}
			// Polygon meshes show their own sides; the simplified interactive
			// triangles have no polygon edges, so they keep triangle wireframes.
			if lines && len(part.edges) > 0 && (!v.Interactive || part.preview == nil) {
				for i := 0; i+1 < len(part.edges); i += 2 {
					if i%1536 == 0 {
						if err := ctx.Err(); err != nil {
							return nil, err
						}
					}
					a, b := vertexAt(part.edges[i]), vertexAt(part.edges[i+1])
					if len(part.normals) == 0 {
						// Lines have no face normal; light them as if facing the camera.
						a.Normal, b.Normal = eye.Sub(a.Position).Normalize(), eye.Sub(b.Position).Normalize()
					}
					dc.DrawLine(fauxgl.NewLine(a, b))
				}
				continue
			}
			for i := 0; i < len(indices); i += 3 {
				if i%768 == 0 {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
				}
				vertices := [3]fauxgl.Vertex{vertexAt(indices[i]), vertexAt(indices[i+1]), vertexAt(indices[i+2])}
				normal := vertices[1].Position.Sub(vertices[0].Position).Cross(vertices[2].Position.Sub(vertices[0].Position))
				if normal.Length() < 1e-15 {
					continue
				}
				if len(part.normals) == 0 {
					n := normal.Normalize()
					for j := range vertices {
						vertices[j].Normal = n
					}
				}
				dc.DrawTriangle(&fauxgl.Triangle{V1: vertices[0], V2: vertices[1], V3: vertices[2]})
			}
		}
	}
	return dc.ColorBuffer, nil
}

// glTF multiplies base color, vertex color and the texture; PhongShader's
// optional texture replaces the color, so combine them before its lighting.
type materialShader struct {
	*fauxgl.PhongShader
	texture     fauxgl.Texture
	unlit       bool
	shading     Shading
	lines, wire bool
}

func (s materialShader) Fragment(v fauxgl.Vertex) fauxgl.Color {
	if s.lines {
		if s.wire {
			return fauxgl.Color{R: .22, G: .45, B: .9, A: 1}
		}
		return fauxgl.Color{R: .12, G: .15, B: .2, A: 1}
	}
	switch s.shading {
	case Clay:
		v.Color = fauxgl.Color{R: .95, G: .95, B: .95, A: 1}
		return s.PhongShader.Fragment(v)
	case Normals:
		normal := v.Normal.Normalize()
		return fauxgl.Color{R: .5 + .5*normal.X, G: .5 + .5*normal.Y, B: .5 + .5*normal.Z, A: 1}
	case UVChecker:
		tone := .3
		if int(math.Floor(12*v.Texture.X)+math.Floor(12*v.Texture.Y))&1 == 0 {
			tone = .85
		}
		return fauxgl.Color{R: tone, G: tone, B: tone, A: 1}
	}
	if s.texture != nil {
		v.Color = v.Color.Mul(s.texture.BilinearSample(v.Texture.X, v.Texture.Y))
	}
	if s.unlit || s.shading == Unlit {
		return v.Color
	}
	return s.PhongShader.Fragment(v)
}

func validateView(v View) error {
	if v.Width < 1 || v.Height < 1 || v.Width > 1600 || v.Height > 1600 || !finite(v.Yaw) || !finite(v.Pitch) || !finite(v.Distance) || !finite(v.PanX) || !finite(v.PanY) {
		return errors.New("invalid 3D viewport")
	}
	return nil
}

func (v View) orthoHalfHeight() float64 {
	return math.Max(1.25, math.Min(12, v.Distance)) * math.Tan(math.Pi/8)
}

func (m *Model) Camera(v View) ([3]float64, [3]float64) {
	eye, target := cameraVectors(v)
	eye = eye.MulScalar(m.radius).Add(m.center)
	target = target.MulScalar(m.radius).Add(m.center)
	return [3]float64{eye.X, eye.Y, eye.Z}, [3]float64{target.X, target.Y, target.Z}
}

func cameraVectors(v View) (eye, target fauxgl.Vector) {
	d := math.Max(1.25, math.Min(12, v.Distance))
	pitch := math.Max(-math.Pi/2+1e-5, math.Min(math.Pi/2-1e-5, v.Pitch))
	offset := fauxgl.V(math.Sin(v.Yaw)*math.Cos(pitch)*d, math.Sin(pitch)*d, math.Cos(v.Yaw)*math.Cos(pitch)*d)
	forward := offset.Negate().Normalize()
	right := forward.Cross(fauxgl.V(0, 1, 0)).Normalize()
	up := right.Cross(forward).Normalize()
	panX := math.Max(-4, math.Min(4, v.PanX))
	panY := math.Max(-4, math.Min(4, v.PanY))
	target = right.MulScalar(panX).Add(up.MulScalar(panY))
	eye = target.Add(offset)
	return eye, target
}

func nrgbaToRGBA(src *image.NRGBA, dst *image.RGBA) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if dst == nil || dst.Bounds().Dx() != w || dst.Bounds().Dy() != h {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	for i := 0; i < len(src.Pix); i += 4 {
		a := uint32(src.Pix[i+3])
		if a == 255 {
			dst.Pix[i] = src.Pix[i]
			dst.Pix[i+1] = src.Pix[i+1]
			dst.Pix[i+2] = src.Pix[i+2]
			dst.Pix[i+3] = 255
		} else if a == 0 {
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = 0, 0, 0, 0
		} else {
			dst.Pix[i] = uint8((uint32(src.Pix[i])*a + 127) / 255)
			dst.Pix[i+1] = uint8((uint32(src.Pix[i+1])*a + 127) / 255)
			dst.Pix[i+2] = uint8((uint32(src.Pix[i+2])*a + 127) / 255)
			dst.Pix[i+3] = uint8(a)
		}
	}
	return dst
}

func toNRGBA(src image.Image) *image.NRGBA {
	if nrgba, ok := src.(*image.NRGBA); ok && nrgba.Rect.Min.X == 0 && nrgba.Rect.Min.Y == 0 && nrgba.Stride == nrgba.Rect.Dx()*4 {
		return nrgba
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}
