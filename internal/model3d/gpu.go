//go:build windows || goffi_static

package model3d

import (
	"context"
	"encoding/binary"
	"errors"
	"image"
	"math"
	"runtime"
	"sync"
	"unsafe"

	"github.com/fogleman/fauxgl"
	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

// model3DWGSL implements a WebGPU forward shader matching glTF 2.0 base color
// multiplication (texture * vertex color * baseColorFactor) with three-point
// studio lighting, backface normal flipping for double-sided meshes, and an
// unlit mode for KHR_materials_unlit and wireframe overlays.
const model3DWGSL = `
struct CameraUniforms {
	mvp: mat4x4<f32>,
	eye: vec4<f32>,
	params: vec4<f32>,
};

struct MaterialUniforms {
	base_color: vec4<f32>,
	flags: vec4<f32>,
};

@group(0) @binding(0) var<uniform> cam: CameraUniforms;
@group(1) @binding(0) var<uniform> mat: MaterialUniforms;
@group(1) @binding(1) var base_tex: texture_2d<f32>;
@group(1) @binding(2) var base_samp: sampler;

struct VSIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
	@location(3) color: vec4<f32>,
};

struct VSOut {
	@builtin(position) clip_pos: vec4<f32>,
	@location(0) world_pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
	@location(3) color: vec4<f32>,
};

@vertex
fn vs_main(in: VSIn) -> VSOut {
	var out: VSOut;
	out.clip_pos = cam.mvp * vec4<f32>(in.pos, 1.0);
	out.world_pos = in.pos;
	out.normal = in.normal;
	out.uv = in.uv;
	out.color = in.color;
	return out;
}

@fragment
fn fs_main(in: VSOut, @builtin(front_facing) front: bool) -> @location(0) vec4<f32> {
	let texel = textureSample(base_tex, base_samp, in.uv);
	var albedo = texel * in.color * mat.base_color;
	if (cam.params.y == 1.0) { albedo = vec4<f32>(0.95, 0.95, 0.95, 1.0); }
	if (cam.params.y == 2.0) { return vec4<f32>(normalize(in.normal) * 0.5 + vec3<f32>(0.5), 1.0); }
	if (cam.params.y == 4.0) {
		let tile = floor(in.uv * 12.0);
		let shade_uv = select(0.30,0.85, (i32(tile.x + tile.y) & 1) == 0);
		return vec4<f32>(shade_uv,shade_uv,shade_uv,1.0);
	}
	if ((mat.flags.x > 0.5 && cam.params.y == 0.0) || cam.params.y == 3.0) {
		return vec4<f32>(albedo.rgb * albedo.a, albedo.a);
	}
	var n = normalize(in.normal);
	if (!front) {
		n = -n;
	}
	let key_dir = normalize(vec3<f32>(0.4, 0.7, 1.0));
	let fill_dir = normalize(vec3<f32>(-0.6, -0.3, -0.7));
	let view_dir = normalize(cam.eye.xyz - in.world_pos);
	let half_dir = normalize(key_dir + view_dir);
	let ndl = max(dot(n, key_dir), 0.0);
	let fill = max(dot(n, fill_dir), 0.0);
	let rim = pow(1.0 - max(dot(n, view_dir), 0.0), 3.0);
	let spec = pow(max(dot(n, half_dir), 0.0), 32.0) * 0.08;
	let shade = 0.38 + 0.58 * ndl + 0.14 * fill + 0.06 * rim;
	let rgb = min(albedo.rgb * shade + vec3<f32>(spec), vec3<f32>(1.0));
	return vec4<f32>(rgb * albedo.a, albedo.a);
}
@fragment
fn fs_edges(in: VSOut) -> @location(0) vec4<f32> {
	if (cam.params.x > 0.5) {return vec4<f32>(0.22, 0.45, 0.90, 1.0);}
	return vec4<f32>(0.12, 0.15, 0.20, 1.0);
}

@vertex
fn vs_edges(in: VSIn) -> VSOut {
	var out: VSOut;
	out.clip_pos = cam.mvp * vec4<f32>(in.pos,1.0);
	out.clip_pos.z -= 0.00002 * out.clip_pos.w;
	out.world_pos = in.pos;
	out.normal = in.normal;
	out.uv = in.uv;
	out.color = in.color;
	return out;
}
`

type gpuRuntime struct {
	mu          sync.Mutex
	instance    *wgpu.Instance
	adapter     *wgpu.Adapter
	device      *wgpu.Device
	backend     string
	camLayout   *wgpu.BindGroupLayout
	matLayout   *wgpu.BindGroupLayout
	pipeLayout  *wgpu.PipelineLayout
	solidPipe   *wgpu.RenderPipeline
	wirePipe    *wgpu.RenderPipeline
	sampler     *wgpu.Sampler
	whiteTex    *wgpu.Texture
	whiteView   *wgpu.TextureView
	sampleCount uint32
}

var (
	gpuOnce     sync.Once
	gpuInstance *gpuRuntime
)

func sharedGPU() *gpuRuntime {
	gpuOnce.Do(func() {
		gpuInstance = initSharedGPU()
	})
	return gpuInstance
}

// preferredBackends orders native hardware backends per OS so Windows never
// creates an unnecessary hidden OpenGL context when Vulkan or DX12 is present.
func preferredBackends() []gputypes.Backends {
	switch runtime.GOOS {
	case "windows":
		return []gputypes.Backends{wgpu.BackendsVulkan | wgpu.BackendsDX12, wgpu.BackendsGL}
	case "darwin":
		return []gputypes.Backends{wgpu.BackendsMetal}
	case "linux":
		return []gputypes.Backends{wgpu.BackendsVulkan, wgpu.BackendsGL}
	default:
		return []gputypes.Backends{wgpu.BackendsAll}
	}
}

func initSharedGPU() *gpuRuntime {
	for _, mask := range preferredBackends() {
		rt, err := createGPURuntime(mask)
		if err == nil {
			return rt
		}
	}
	return nil
}

func createGPURuntime(mask gputypes.Backends) (*gpuRuntime, error) {
	inst, err := wgpu.CreateInstance(&wgpu.InstanceDescriptor{Backends: mask})
	if err != nil {
		return nil, err
	}
	adapter, err := inst.RequestAdapter(&wgpu.RequestAdapterOptions{
		PowerPreference: gputypes.PowerPreferenceHighPerformance,
	})
	if err != nil {
		inst.Release()
		return nil, err
	}
	dev, err := adapter.RequestDevice(nil)
	if err != nil {
		adapter.Release()
		inst.Release()
		return nil, err
	}
	rt := &gpuRuntime{
		instance: inst,
		adapter:  adapter,
		device:   dev,
		backend:  adapter.Info().Backend.String(),
	}
	if err := rt.initPipelines(); err != nil {
		rt.release()
		return nil, err
	}
	return rt, nil
}

func (rt *gpuRuntime) release() {
	if rt.whiteView != nil {
		rt.whiteView.Release()
	}
	if rt.whiteTex != nil {
		rt.whiteTex.Release()
	}
	if rt.sampler != nil {
		rt.sampler.Release()
	}
	if rt.wirePipe != nil {
		rt.wirePipe.Release()
	}
	if rt.solidPipe != nil {
		rt.solidPipe.Release()
	}
	if rt.pipeLayout != nil {
		rt.pipeLayout.Release()
	}
	if rt.matLayout != nil {
		rt.matLayout.Release()
	}
	if rt.camLayout != nil {
		rt.camLayout.Release()
	}
	if rt.device != nil {
		rt.device.Release()
	}
	if rt.adapter != nil {
		rt.adapter.Release()
	}
	if rt.instance != nil {
		rt.instance.Release()
	}
}

func (rt *gpuRuntime) initPipelines() error {
	var err error
	rt.camLayout, err = rt.device.CreateBindGroupLayout(&wgpu.BindGroupLayoutDescriptor{
		Label: "model3d-cam-layout",
		Entries: []gputypes.BindGroupLayoutEntry{
			{
				Binding:    0,
				Visibility: gputypes.ShaderStageVertex | gputypes.ShaderStageFragment,
				Buffer:     &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeUniform},
			},
		},
	})
	if err != nil {
		return err
	}
	rt.matLayout, err = rt.device.CreateBindGroupLayout(&wgpu.BindGroupLayoutDescriptor{
		Label: "model3d-mat-layout",
		Entries: []gputypes.BindGroupLayoutEntry{
			{
				Binding:    0,
				Visibility: gputypes.ShaderStageFragment,
				Buffer:     &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeUniform},
			},
			{
				Binding:    1,
				Visibility: gputypes.ShaderStageFragment,
				Texture: &gputypes.TextureBindingLayout{
					SampleType:    gputypes.TextureSampleTypeFloat,
					ViewDimension: gputypes.TextureViewDimension2D,
				},
			},
			{
				Binding:    2,
				Visibility: gputypes.ShaderStageFragment,
				Sampler:    &gputypes.SamplerBindingLayout{Type: gputypes.SamplerBindingTypeFiltering},
			},
		},
	})
	if err != nil {
		return err
	}
	rt.pipeLayout, err = rt.device.CreatePipelineLayout(&wgpu.PipelineLayoutDescriptor{
		Label:            "model3d-pipe-layout",
		BindGroupLayouts: []*wgpu.BindGroupLayout{rt.camLayout, rt.matLayout},
	})
	if err != nil {
		return err
	}
	shaderMod, err := rt.device.CreateShaderModule(&wgpu.ShaderModuleDescriptor{
		Label: "model3d-shader",
		WGSL:  model3DWGSL,
	})
	if err != nil {
		return err
	}
	defer shaderMod.Release()

	vertexBuffers := []gputypes.VertexBufferLayout{{
		ArrayStride: 48,
		StepMode:    gputypes.VertexStepModeVertex,
		Attributes: []gputypes.VertexAttribute{
			{Format: gputypes.VertexFormatFloat32x3, Offset: 0, ShaderLocation: 0},
			{Format: gputypes.VertexFormatFloat32x3, Offset: 12, ShaderLocation: 1},
			{Format: gputypes.VertexFormatFloat32x2, Offset: 24, ShaderLocation: 2},
			{Format: gputypes.VertexFormatFloat32x4, Offset: 32, ShaderLocation: 3},
		},
	}}

	makePipeline := func(topology gputypes.PrimitiveTopology, samples uint32) (*wgpu.RenderPipeline, error) {
		vertex, fragment := "vs_main", "fs_main"
		if topology == gputypes.PrimitiveTopologyLineList {
			vertex, fragment = "vs_edges", "fs_edges"
		}
		return rt.device.CreateRenderPipeline(&wgpu.RenderPipelineDescriptor{
			Label:  "model3d-pipeline",
			Layout: rt.pipeLayout,
			Vertex: wgpu.VertexState{
				Module:     shaderMod,
				EntryPoint: vertex,
				Buffers:    vertexBuffers,
			},
			Primitive: gputypes.PrimitiveState{
				Topology: topology,
				CullMode: gputypes.CullModeNone,
			},
			DepthStencil: &wgpu.DepthStencilState{
				Format:            gputypes.TextureFormatDepth24Plus,
				DepthWriteEnabled: true,
				DepthCompare:      gputypes.CompareFunctionLess,
			},
			Multisample: gputypes.MultisampleState{
				Count: samples,
			},
			Fragment: &wgpu.FragmentState{
				Module:     shaderMod,
				EntryPoint: fragment,
				Targets: []gputypes.ColorTargetState{{
					Format:    gputypes.TextureFormatRGBA8Unorm,
					WriteMask: gputypes.ColorWriteMaskAll,
				}},
			},
		})
	}

	// Prefer 4x MSAA for clean silhouettes, falling back to 1x if a driver rejects MSAA.
	rt.sampleCount = 4
	rt.solidPipe, err = makePipeline(gputypes.PrimitiveTopologyTriangleList, 4)
	if err == nil {
		rt.wirePipe, err = makePipeline(gputypes.PrimitiveTopologyLineList, 4)
	}
	if err != nil {
		if rt.solidPipe != nil {
			rt.solidPipe.Release()
			rt.solidPipe = nil
		}
		rt.sampleCount = 1
		rt.solidPipe, err = makePipeline(gputypes.PrimitiveTopologyTriangleList, 1)
		if err != nil {
			return err
		}
		rt.wirePipe, err = makePipeline(gputypes.PrimitiveTopologyLineList, 1)
		if err != nil {
			return err
		}
	}

	rt.sampler, err = rt.device.CreateSampler(&wgpu.SamplerDescriptor{
		Label:        "model3d-sampler",
		MagFilter:    gputypes.FilterModeLinear,
		MinFilter:    gputypes.FilterModeLinear,
		AddressModeU: gputypes.AddressModeRepeat,
		AddressModeV: gputypes.AddressModeRepeat,
	})
	if err != nil {
		return err
	}
	rt.whiteTex, err = rt.device.CreateTexture(&wgpu.TextureDescriptor{
		Label:         "model3d-white-tex",
		Size:          wgpu.Extent3D{Width: 1, Height: 1, DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   1,
		Dimension:     gputypes.TextureDimension2D,
		Format:        gputypes.TextureFormatRGBA8Unorm,
		Usage:         gputypes.TextureUsageTextureBinding | gputypes.TextureUsageCopyDst,
	})
	if err != nil {
		return err
	}
	if err := rt.device.Queue().WriteTexture(
		&wgpu.ImageCopyTexture{Texture: rt.whiteTex},
		[]byte{255, 255, 255, 255},
		&wgpu.ImageDataLayout{BytesPerRow: 4, RowsPerImage: 1},
		&wgpu.Extent3D{Width: 1, Height: 1, DepthOrArrayLayers: 1},
	); err != nil {
		return err
	}
	rt.whiteView, err = rt.device.CreateTextureView(rt.whiteTex, nil)
	return err
}

// gpuPart owns the uploaded GPU vertex/index/material resources for one mesh part.
type gpuPart struct {
	vertexBuf   *wgpu.Buffer
	indexBuf    *wgpu.Buffer
	indexCount  uint32
	wireBuf     *wgpu.Buffer
	wireCount   uint32
	wireIndices []uint32
	// wireEdges are polygon sides that replace triangle sides when set.
	wireEdges []uint32
	matBuf    *wgpu.Buffer
	tex       *wgpu.Texture
	texView   *wgpu.TextureView
	bindGroup *wgpu.BindGroup
}

func (gp *gpuPart) release() {
	if gp.bindGroup != nil {
		gp.bindGroup.Release()
	}
	if gp.texView != nil {
		gp.texView.Release()
	}
	if gp.tex != nil {
		gp.tex.Release()
	}
	if gp.matBuf != nil {
		gp.matBuf.Release()
	}
	if gp.wireBuf != nil {
		gp.wireBuf.Release()
	}
	if gp.indexBuf != nil {
		gp.indexBuf.Release()
	}
	if gp.vertexBuf != nil {
		gp.vertexBuf.Release()
	}
}

// Session keeps uploaded GPU buffers and reusable offscreen render targets for
// one Model so interactive orbit, pan, and zoom render in sub-millisecond frames.
// When no hardware GPU is available, Session transparently falls back to CPU rendering.
type Session struct {
	model      *Model
	rt         *gpuRuntime
	mu         sync.Mutex
	closed     bool
	parts      []gpuPart
	camBuf     *wgpu.Buffer
	camGroup   *wgpu.BindGroup
	targetW    uint32
	targetH    uint32
	bpr        uint32
	colorTex   *wgpu.Texture
	colorView  *wgpu.TextureView
	msaaTex    *wgpu.Texture
	msaaView   *wgpu.TextureView
	depthTex   *wgpu.Texture
	depthView  *wgpu.TextureView
	stagingBuf *wgpu.Buffer
}

// NewSession prepares a reusable rendering session for m. Hardware GPU upload
// runs once; callers must call Close when the viewer closes to release VRAM.
func (m *Model) NewSession() (*Session, error) {
	if m == nil {
		return nil, errors.New("nil 3D model")
	}
	s := &Session{model: m}
	if rt := sharedGPU(); rt != nil {
		if err := s.uploadGPU(rt, false); err == nil {
			s.rt = rt
			return s, nil
		}
		s.releaseGPU()
	}
	return s, nil
}

// GPU reports whether this session renders on hardware GPU.
func (s *Session) GPU() bool { return s != nil && s.rt != nil }

// Backend names the active rendering backend ("Vulkan", "DX12", "Metal", "GL", or "CPU").
func (s *Session) Backend() string {
	if s != nil && s.rt != nil {
		return s.rt.backend
	}
	return "CPU"
}

// Close releases all GPU resources held by the session.
func (s *Session) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	if s.rt != nil {
		s.rt.mu.Lock()
		s.releaseGPU()
		s.rt.mu.Unlock()
		s.rt = nil
	}
}

func (s *Session) releaseTargets() {
	if s.stagingBuf != nil {
		s.stagingBuf.Release()
		s.stagingBuf = nil
	}
	if s.depthView != nil {
		s.depthView.Release()
		s.depthView = nil
	}
	if s.depthTex != nil {
		s.depthTex.Release()
		s.depthTex = nil
	}
	if s.msaaView != nil {
		s.msaaView.Release()
		s.msaaView = nil
	}
	if s.msaaTex != nil {
		s.msaaTex.Release()
		s.msaaTex = nil
	}
	if s.colorView != nil {
		s.colorView.Release()
		s.colorView = nil
	}
	if s.colorTex != nil {
		s.colorTex.Release()
		s.colorTex = nil
	}
	s.targetW, s.targetH, s.bpr = 0, 0, 0
}

func (s *Session) releaseGPU() {
	s.releaseTargets()
	if s.camGroup != nil {
		s.camGroup.Release()
		s.camGroup = nil
	}
	if s.camBuf != nil {
		s.camBuf.Release()
		s.camBuf = nil
	}
	for i := range s.parts {
		s.parts[i].release()
	}
	s.parts = nil
}

func (s *Session) uploadGPU(rt *gpuRuntime, usePreview bool) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	dev := rt.device
	var err error
	s.camBuf, err = dev.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "model3d-cam",
		Size:  96,
		Usage: wgpu.BufferUsageUniform | wgpu.BufferUsageCopyDst,
	})
	if err != nil {
		return err
	}
	s.camGroup, err = dev.CreateBindGroup(&wgpu.BindGroupDescriptor{
		Label:  "model3d-cam-bg",
		Layout: rt.camLayout,
		Entries: []wgpu.BindGroupEntry{{
			Binding: 0,
			Buffer:  s.camBuf,
			Size:    96,
		}},
	})
	if err != nil {
		return err
	}

	normalize := fauxgl.Scale(fauxgl.V(1/s.model.radius, 1/s.model.radius, 1/s.model.radius)).Mul(fauxgl.Translate(s.model.center.Negate()))
	s.parts = make([]gpuPart, 0, len(s.model.parts))

	for i := range s.model.parts {
		p := &s.model.parts[i]
		indices := p.indices
		if usePreview && p.preview != nil {
			indices = p.preview
		}
		if len(indices) < 3 || len(p.positions) == 0 {
			continue
		}
		transform := normalize.Mul(p.transform)
		normalMat := transform.Inverse().Transpose()
		verts := packPartVertices(p, indices, transform, normalMat)

		vbBytes := unsafe.Slice((*byte)(unsafe.Pointer(&verts[0])), len(verts)*4)
		ibBytes := unsafe.Slice((*byte)(unsafe.Pointer(&indices[0])), len(indices)*4)

		var gp gpuPart
		gp.vertexBuf, err = dev.CreateBuffer(&wgpu.BufferDescriptor{
			Label: "model3d-vb",
			Size:  uint64(len(vbBytes)),
			Usage: wgpu.BufferUsageVertex | wgpu.BufferUsageCopyDst,
		})
		if err != nil {
			gp.release()
			return err
		}
		if err = dev.Queue().WriteBuffer(gp.vertexBuf, 0, vbBytes); err != nil {
			gp.release()
			return err
		}
		gp.indexBuf, err = dev.CreateBuffer(&wgpu.BufferDescriptor{
			Label: "model3d-ib",
			Size:  uint64(len(ibBytes)),
			Usage: wgpu.BufferUsageIndex | wgpu.BufferUsageCopyDst,
		})
		if err != nil {
			gp.release()
			return err
		}
		if err = dev.Queue().WriteBuffer(gp.indexBuf, 0, ibBytes); err != nil {
			gp.release()
			return err
		}
		gp.indexCount = uint32(len(indices))
		gp.wireIndices = indices
		if !(usePreview && p.preview != nil) {
			gp.wireEdges = p.edges
		}

		var matData [32]byte
		putFloat32(matData[0:], float32(p.color.R))
		putFloat32(matData[4:], float32(p.color.G))
		putFloat32(matData[8:], float32(p.color.B))
		putFloat32(matData[12:], float32(p.color.A))
		if p.unlit {
			putFloat32(matData[16:], 1)
		}
		gp.matBuf, err = dev.CreateBuffer(&wgpu.BufferDescriptor{
			Label: "model3d-mat",
			Size:  32,
			Usage: wgpu.BufferUsageUniform | wgpu.BufferUsageCopyDst,
		})
		if err != nil {
			gp.release()
			return err
		}
		if err = dev.Queue().WriteBuffer(gp.matBuf, 0, matData[:]); err != nil {
			gp.release()
			return err
		}

		texView := rt.whiteView
		if img := partTextureImage(p); img != nil {
			gp.tex, gp.texView, err = uploadTexture(dev, img)
			if err != nil {
				gp.release()
				return err
			}
			texView = gp.texView
		}

		gp.bindGroup, err = dev.CreateBindGroup(&wgpu.BindGroupDescriptor{
			Label:  "model3d-mat-bg",
			Layout: rt.matLayout,
			Entries: []wgpu.BindGroupEntry{
				{Binding: 0, Buffer: gp.matBuf, Size: 32},
				{Binding: 1, TextureView: texView},
				{Binding: 2, Sampler: rt.sampler},
			},
		})
		if err != nil {
			gp.release()
			return err
		}
		s.parts = append(s.parts, gp)
	}
	return nil
}

func partTextureImage(p *part) *image.NRGBA {
	if p.textureImg != nil {
		return p.textureImg
	}
	if imgTex, ok := p.texture.(*fauxgl.ImageTexture); ok && imgTex != nil && imgTex.Image != nil {
		return toNRGBA(imgTex.Image)
	}
	return nil
}

func uploadTexture(dev *wgpu.Device, img *image.NRGBA) (*wgpu.Texture, *wgpu.TextureView, error) {
	w, h := uint32(img.Bounds().Dx()), uint32(img.Bounds().Dy())
	tex, err := dev.CreateTexture(&wgpu.TextureDescriptor{
		Label:         "model3d-tex",
		Size:          wgpu.Extent3D{Width: w, Height: h, DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   1,
		Dimension:     gputypes.TextureDimension2D,
		Format:        gputypes.TextureFormatRGBA8Unorm,
		Usage:         gputypes.TextureUsageTextureBinding | gputypes.TextureUsageCopyDst,
	})
	if err != nil {
		return nil, nil, err
	}
	if err := dev.Queue().WriteTexture(
		&wgpu.ImageCopyTexture{Texture: tex},
		img.Pix,
		&wgpu.ImageDataLayout{BytesPerRow: uint32(img.Stride), RowsPerImage: h},
		&wgpu.Extent3D{Width: w, Height: h, DepthOrArrayLayers: 1},
	); err != nil {
		tex.Release()
		return nil, nil, err
	}
	view, err := dev.CreateTextureView(tex, nil)
	if err != nil {
		tex.Release()
		return nil, nil, err
	}
	return tex, view, nil
}

// packPartVertices pre-transforms positions and normals into normalized model
// space once on upload, computing area-weighted vertex normals if absent.
func packPartVertices(p *part, indices []uint32, transform, normalMat fauxgl.Matrix) []float32 {
	count := len(p.positions)
	verts := make([]float32, count*12)
	positions := make([][3]float64, count)
	for i, pos := range p.positions {
		wp := transform.MulPosition(vector(pos))
		positions[i] = [3]float64{wp.X, wp.Y, wp.Z}
		base := i * 12
		verts[base+0] = float32(wp.X)
		verts[base+1] = float32(wp.Y)
		verts[base+2] = float32(wp.Z)
		if len(p.uv) > i {
			verts[base+6] = p.uv[i][0]
			verts[base+7] = p.uv[i][1]
		}
		if len(p.colors) > i {
			col := p.colors[i]
			verts[base+8] = float32(col[0]) / 65535
			verts[base+9] = float32(col[1]) / 65535
			verts[base+10] = float32(col[2]) / 65535
			verts[base+11] = float32(col[3]) / 65535
		} else {
			verts[base+8] = 1
			verts[base+9] = 1
			verts[base+10] = 1
			verts[base+11] = 1
		}
	}
	if len(p.normals) == count {
		for i, nrm := range p.normals {
			wn := normalMat.MulDirection(vector(nrm)).Normalize()
			base := i * 12
			verts[base+3] = float32(wn.X)
			verts[base+4] = float32(wn.Y)
			verts[base+5] = float32(wn.Z)
		}
		return verts
	}
	accum := make([][3]float64, count)
	for i := 0; i+2 < len(indices); i += 3 {
		i0, i1, i2 := indices[i], indices[i+1], indices[i+2]
		a, b, c := positions[i0], positions[i1], positions[i2]
		ux, uy, uz := b[0]-a[0], b[1]-a[1], b[2]-a[2]
		vx, vy, vz := c[0]-a[0], c[1]-a[1], c[2]-a[2]
		nx := uy*vz - uz*vy
		ny := uz*vx - ux*vz
		nz := ux*vy - uy*vx
		for _, idx := range [3]uint32{i0, i1, i2} {
			accum[idx][0] += nx
			accum[idx][1] += ny
			accum[idx][2] += nz
		}
	}
	for i, n := range accum {
		length := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])
		base := i * 12
		if length > 1e-12 {
			verts[base+3] = float32(n[0] / length)
			verts[base+4] = float32(n[1] / length)
			verts[base+5] = float32(n[2] / length)
		} else {
			verts[base+3], verts[base+4], verts[base+5] = 0, 0, 1
		}
	}
	return verts
}

func (s *Session) ensureWireframeLocked() error {
	dev := s.rt.device
	for i := range s.parts {
		gp := &s.parts[i]
		if gp.wireBuf != nil || len(gp.wireIndices) < 3 {
			continue
		}
		lines := gp.wireEdges
		if len(lines) == 0 {
			tris := len(gp.wireIndices) / 3
			lines = make([]uint32, tris*6)
			for t := range tris {
				a, b, c := gp.wireIndices[t*3], gp.wireIndices[t*3+1], gp.wireIndices[t*3+2]
				o := t * 6
				lines[o], lines[o+1] = a, b
				lines[o+2], lines[o+3] = b, c
				lines[o+4], lines[o+5] = c, a
			}
		}
		raw := unsafe.Slice((*byte)(unsafe.Pointer(&lines[0])), len(lines)*4)
		buf, err := dev.CreateBuffer(&wgpu.BufferDescriptor{
			Label: "model3d-wire-ib",
			Size:  uint64(len(raw)),
			Usage: wgpu.BufferUsageIndex | wgpu.BufferUsageCopyDst,
		})
		if err != nil {
			return err
		}
		if err := dev.Queue().WriteBuffer(buf, 0, raw); err != nil {
			buf.Release()
			return err
		}
		gp.wireBuf = buf
		gp.wireCount = uint32(len(lines))
	}
	return nil
}

func (s *Session) ensureTargetsLocked(width, height uint32) error {
	if s.targetW == width && s.targetH == height && s.colorTex != nil {
		return nil
	}
	s.releaseTargets()
	dev := s.rt.device
	bpr := (width*4 + 255) / 256 * 256
	var err error
	s.colorTex, err = dev.CreateTexture(&wgpu.TextureDescriptor{
		Label:         "model3d-color",
		Size:          wgpu.Extent3D{Width: width, Height: height, DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   1,
		Dimension:     gputypes.TextureDimension2D,
		Format:        gputypes.TextureFormatRGBA8Unorm,
		Usage:         gputypes.TextureUsageRenderAttachment | gputypes.TextureUsageCopySrc,
	})
	if err != nil {
		s.releaseTargets()
		return err
	}
	s.colorView, err = dev.CreateTextureView(s.colorTex, nil)
	if err != nil {
		s.releaseTargets()
		return err
	}
	if s.rt.sampleCount > 1 {
		s.msaaTex, err = dev.CreateTexture(&wgpu.TextureDescriptor{
			Label:         "model3d-msaa",
			Size:          wgpu.Extent3D{Width: width, Height: height, DepthOrArrayLayers: 1},
			MipLevelCount: 1,
			SampleCount:   s.rt.sampleCount,
			Dimension:     gputypes.TextureDimension2D,
			Format:        gputypes.TextureFormatRGBA8Unorm,
			Usage:         gputypes.TextureUsageRenderAttachment,
		})
		if err != nil {
			s.releaseTargets()
			return err
		}
		s.msaaView, err = dev.CreateTextureView(s.msaaTex, nil)
		if err != nil {
			s.releaseTargets()
			return err
		}
	}
	s.depthTex, err = dev.CreateTexture(&wgpu.TextureDescriptor{
		Label:         "model3d-depth",
		Size:          wgpu.Extent3D{Width: width, Height: height, DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   s.rt.sampleCount,
		Dimension:     gputypes.TextureDimension2D,
		Format:        gputypes.TextureFormatDepth24Plus,
		Usage:         gputypes.TextureUsageRenderAttachment,
	})
	if err != nil {
		s.releaseTargets()
		return err
	}
	s.depthView, err = dev.CreateTextureView(s.depthTex, nil)
	if err != nil {
		s.releaseTargets()
		return err
	}
	s.stagingBuf, err = dev.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "model3d-readback",
		Size:  uint64(bpr) * uint64(height),
		Usage: wgpu.BufferUsageCopyDst | wgpu.BufferUsageMapRead,
	})
	if err != nil {
		s.releaseTargets()
		return err
	}
	s.targetW, s.targetH, s.bpr = width, height, bpr
	return nil
}

// RenderInto draws v into dst (reusing dst if dimensions match) as premultiplied
// RGBA ready for direct zero-copy upload via ui.Bitmap.Update.
func (s *Session) RenderInto(ctx context.Context, v View, dst *image.RGBA) (*image.RGBA, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateView(v); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("3D session closed")
	}
	if s.rt == nil {
		im, err := s.model.renderCPU(ctx, v)
		if err != nil {
			return nil, err
		}
		return nrgbaToRGBA(im, dst), nil
	}
	return s.renderGPU(ctx, v, dst)
}

func (s *Session) renderGPU(ctx context.Context, v View, dst *image.RGBA) (*image.RGBA, error) {
	s.rt.mu.Lock()
	defer s.rt.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w, h := uint32(v.Width), uint32(v.Height)
	if err := s.ensureTargetsLocked(w, h); err != nil {
		return nil, err
	}
	if v.Wireframe || v.Edges {
		if err := s.ensureWireframeLocked(); err != nil {
			return nil, err
		}
	}

	mvp, eye := cameraMatrix(v)
	var camData [96]byte
	for i, val := range mvp {
		putFloat32(camData[i*4:], val)
	}
	putFloat32(camData[64:], float32(eye.X))
	putFloat32(camData[68:], float32(eye.Y))
	putFloat32(camData[72:], float32(eye.Z))
	putFloat32(camData[76:], 1)
	putFloat32(camData[84:], float32(v.Shading))
	if v.Wireframe {
		putFloat32(camData[80:], 1)
	}
	dev := s.rt.device
	if err := dev.Queue().WriteBuffer(s.camBuf, 0, camData[:]); err != nil {
		return nil, err
	}

	enc, err := dev.CreateCommandEncoder(&wgpu.CommandEncoderDescriptor{Label: "model3d-enc"})
	if err != nil {
		return nil, err
	}
	colorAttachment := wgpu.RenderPassColorAttachment{
		View:       s.colorView,
		LoadOp:     gputypes.LoadOpClear,
		StoreOp:    gputypes.StoreOpStore,
		ClearValue: gputypes.Color{R: 0, G: 0, B: 0, A: 0},
	}
	if s.msaaView != nil {
		colorAttachment.View = s.msaaView
		colorAttachment.ResolveTarget = s.colorView
		colorAttachment.StoreOp = gputypes.StoreOpDiscard
	}
	pass, err := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{
		ColorAttachments: []wgpu.RenderPassColorAttachment{colorAttachment},
		DepthStencilAttachment: &wgpu.RenderPassDepthStencilAttachment{
			View:            s.depthView,
			DepthLoadOp:     gputypes.LoadOpClear,
			DepthStoreOp:    gputypes.StoreOpDiscard,
			DepthClearValue: 1.0,
		},
	})
	if err != nil {
		return nil, err
	}
	for passIndex := 0; passIndex < 2; passIndex++ {
		lines := passIndex == 1
		if !lines && v.Wireframe || lines && !v.Edges && !v.Wireframe {
			continue
		}
		pipe := s.rt.solidPipe
		if lines {
			pipe = s.rt.wirePipe
		}
		pass.SetPipeline(pipe)
		pass.SetBindGroup(0, s.camGroup, nil)
		for i := range s.parts {
			gp := &s.parts[i]
			pass.SetBindGroup(1, gp.bindGroup, nil)
			pass.SetVertexBuffer(0, gp.vertexBuf, 0)
			if lines {
				pass.SetIndexBuffer(gp.wireBuf, gputypes.IndexFormatUint32, 0)
				pass.DrawIndexed(gputypes.DrawIndexedArgs{IndexCount: gp.wireCount, InstanceCount: 1})
			} else {
				pass.SetIndexBuffer(gp.indexBuf, gputypes.IndexFormatUint32, 0)
				pass.DrawIndexed(gputypes.DrawIndexedArgs{IndexCount: gp.indexCount, InstanceCount: 1})
			}
		}
	}
	if err := pass.End(); err != nil {
		return nil, err
	}
	enc.CopyTextureToBuffer(s.colorTex, s.stagingBuf, []wgpu.BufferTextureCopy{{
		BufferLayout: wgpu.ImageDataLayout{BytesPerRow: s.bpr, RowsPerImage: h},
		TextureBase:  wgpu.ImageCopyTexture{Texture: s.colorTex},
		Size:         wgpu.Extent3D{Width: w, Height: h, DepthOrArrayLayers: 1},
	}})
	cmd, err := enc.Finish()
	if err != nil {
		return nil, err
	}
	if _, err := dev.Queue().Submit(cmd); err != nil {
		return nil, err
	}
	bufSize := uint64(s.bpr) * uint64(h)
	if err := s.stagingBuf.Map(ctx, wgpu.MapModeRead, 0, bufSize); err != nil {
		return nil, err
	}
	rng, err := s.stagingBuf.MappedRange(0, bufSize)
	if err != nil {
		_ = s.stagingBuf.Unmap()
		return nil, err
	}
	if dst == nil || dst.Bounds().Dx() != v.Width || dst.Bounds().Dy() != v.Height {
		dst = image.NewRGBA(image.Rect(0, 0, v.Width, v.Height))
	}
	srcBytes := rng.Bytes()
	rowBytes := v.Width * 4
	if int(s.bpr) == rowBytes {
		copy(dst.Pix, srcBytes[:rowBytes*v.Height])
	} else {
		for row := range v.Height {
			srcOff := row * int(s.bpr)
			dstOff := row * dst.Stride
			copy(dst.Pix[dstOff:dstOff+rowBytes], srcBytes[srcOff:srcOff+rowBytes])
		}
	}
	if err := s.stagingBuf.Unmap(); err != nil {
		return nil, err
	}
	return dst, nil
}

func renderOneShotGPU(ctx context.Context, m *Model, v View) (*image.NRGBA, error) {
	rt := sharedGPU()
	if rt == nil {
		return nil, errors.New("no hardware GPU available")
	}
	s := &Session{model: m}
	if err := s.uploadGPU(rt, v.Interactive); err != nil {
		rt.mu.Lock()
		s.releaseGPU()
		rt.mu.Unlock()
		return nil, err
	}
	s.rt = rt
	defer s.Close()
	rgba, err := s.RenderInto(ctx, v, nil)
	if err != nil {
		return nil, err
	}
	return rgbaToNRGBA(rgba), nil
}

// cameraMatrix returns the column-major WebGPU (RH, Z in [0, 1]) view-projection matrix.
func cameraMatrix(v View) ([16]float32, fauxgl.Vector) {
	eye, target := cameraVectors(v)
	aspect := float64(v.Width) / float64(v.Height)
	proj := perspectiveRHZO(45*math.Pi/180, aspect, 0.01, 40)
	if v.Orthographic {
		half := v.orthoHalfHeight()
		proj = [16]float32{0: float32(1 / (aspect * half)), 5: float32(1 / half), 10: 1 / (.01 - 40), 14: .01 / (.01 - 40), 15: 1}
	}
	view := lookAtRH(eye, target, fauxgl.V(0, 1, 0))
	return mulMat4(proj, view), eye
}

func perspectiveRHZO(fovY, aspect, near, far float64) [16]float32 {
	f := 1.0 / math.Tan(fovY/2)
	return [16]float32{
		float32(f / aspect), 0, 0, 0,
		0, float32(f), 0, 0,
		0, 0, float32(far / (near - far)), -1,
		0, 0, float32((far * near) / (near - far)), 0,
	}
}

func lookAtRH(eye, target, up fauxgl.Vector) [16]float32 {
	z := eye.Sub(target).Normalize()
	x := up.Cross(z).Normalize()
	y := z.Cross(x)
	return [16]float32{
		float32(x.X), float32(y.X), float32(z.X), 0,
		float32(x.Y), float32(y.Y), float32(z.Y), 0,
		float32(x.Z), float32(y.Z), float32(z.Z), 0,
		float32(-x.Dot(eye)), float32(-y.Dot(eye)), float32(-z.Dot(eye)), 1,
	}
}

func mulMat4(a, b [16]float32) [16]float32 {
	var out [16]float32
	for col := range 4 {
		for row := range 4 {
			var sum float32
			for k := range 4 {
				sum += a[k*4+row] * b[col*4+k]
			}
			out[col*4+row] = sum
		}
	}
	return out
}

func putFloat32(dst []byte, v float32) {
	binary.LittleEndian.PutUint32(dst, math.Float32bits(v))
}

func rgbaToNRGBA(src *image.RGBA) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(src.Pix); i += 4 {
		a := src.Pix[i+3]
		if a == 255 || a == 0 {
			dst.Pix[i] = src.Pix[i]
			dst.Pix[i+1] = src.Pix[i+1]
			dst.Pix[i+2] = src.Pix[i+2]
			dst.Pix[i+3] = a
		} else {
			dst.Pix[i] = uint8(min(255, int(src.Pix[i])*255/int(a)))
			dst.Pix[i+1] = uint8(min(255, int(src.Pix[i+1])*255/int(a)))
			dst.Pix[i+2] = uint8(min(255, int(src.Pix[i+2])*255/int(a)))
			dst.Pix[i+3] = a
		}
	}
	return dst
}
