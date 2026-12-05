package model3d

import (
	"context"
	_ "embed"
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// The official meshoptimizer 1.3 binary is unchanged; its checksum, MIT notice
// and reproducible extraction procedure are in third_party/meshoptimizer.
//
//go:embed meshopt_simplifier.wasm
var meshoptWASM []byte

const previewFaces = 12000

// Preview prepares an immutable interactive version while the caller can still
// render the original model. Small models share the existing geometry directly.
func (m *Model) Preview(ctx context.Context) (*Model, error) {
	if m.Faces <= previewFaces {
		return m, ctx.Err()
	}
	preview := *m
	preview.parts = slices.Clone(m.parts)
	if err := preview.preparePreview(ctx); err != nil {
		return nil, err
	}
	return &preview, nil
}

// preparePreview retains only an additional index buffer. The original vertices,
// UV seams, materials and full-detail indices remain available for the final
// frame. A private runtime is released after preparation, including its heap.
func (m *Model) preparePreview(ctx context.Context) error {
	if m.Faces <= previewFaces {
		return ctx.Err()
	}
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithMemoryLimitPages(8192).WithCloseOnContextDone(true))
	defer rt.Close(context.Background())
	mod, err := rt.Instantiate(ctx, meshoptWASM)
	if err != nil {
		return fmt.Errorf("prepare 3D preview: %w", err)
	}
	if _, err = mod.ExportedFunction("__wasm_call_ctors").Call(ctx); err != nil {
		return fmt.Errorf("prepare 3D preview: %w", err)
	}
	for i := range m.parts {
		p := &m.parts[i]
		target := max(1, previewFaces*(len(p.indices)/3)/m.Faces)
		if len(p.indices)/3 <= target {
			continue
		}
		p.preview, err = simplifyPreview(ctx, mod, p, target*3)
		if err != nil {
			return fmt.Errorf("simplify 3D preview: %w", err)
		}
	}
	return nil
}

// Follow the official JS wrapper's linear-memory ABI. meshopt_simplify preserves
// index-defined attribute seams and returns indices into the original vertices;
// its 1% relative error limit takes priority over the target triangle count.
func simplifyPreview(ctx context.Context, mod api.Module, p *part, target int) ([]uint32, error) {
	n, vertices := len(p.indices), len(p.positions)
	size := 4 + n*8 + vertices*12
	sbrk := mod.ExportedFunction("sbrk")
	result, err := sbrk.Call(ctx, uint64(size))
	if err != nil {
		return nil, err
	}
	base := uint32(result[0])
	mem := mod.Memory()
	heap, ok := mem.Read(base, uint32(size))
	if !ok {
		return nil, fmt.Errorf("meshoptimizer memory limit exceeded")
	}
	output := base + 4
	positions := output + uint32(n*4)
	indices := positions + uint32(vertices*12)
	posBytes := heap[positions-base:]
	for i, pos := range p.positions {
		for j, value := range pos {
			binary.LittleEndian.PutUint32(posBytes[i*12+j*4:], math.Float32bits(value))
		}
	}
	idxBytes := heap[indices-base:]
	for i, index := range p.indices {
		binary.LittleEndian.PutUint32(idxBytes[i*4:], index)
	}
	result, err = mod.ExportedFunction("meshopt_simplify").Call(ctx, uint64(output), uint64(indices), uint64(n), uint64(positions), uint64(vertices), 12, uint64(target), api.EncodeF32(.01), 0, uint64(base))
	if err != nil {
		return nil, err
	}
	count := int(result[0])
	if count <= 0 || count > n || count%3 != 0 {
		return nil, fmt.Errorf("meshoptimizer returned invalid triangle count %d", count)
	}
	// Simplification can grow WASM memory; reacquire the view before reading.
	data, ok := mem.Read(output, uint32(count*4))
	if !ok {
		return nil, fmt.Errorf("meshoptimizer returned an invalid buffer")
	}
	preview := make([]uint32, count)
	for i := range preview {
		index := binary.LittleEndian.Uint32(data[i*4:])
		if int(index) >= vertices {
			return nil, fmt.Errorf("meshoptimizer returned an invalid vertex")
		}
		preview[i] = index
	}
	// Restore the bump allocator, just as the upstream wrapper does, so parts do
	// not accumulate temporary allocations in a multi-material model.
	end, err := sbrk.Call(ctx, 0)
	if err == nil {
		_, err = sbrk.Call(ctx, uint64(base-uint32(end[0])))
	}
	return preview, err
}
