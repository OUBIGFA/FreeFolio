package localresource

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

const openClareVersion = "0.46.2"

func OpenClarePack() (ResourcePack, bool) {
	var library PackFile
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64":
		library = PackFile{RelPath: "openclare-capi-0.46.2-linux-x64.tar.gz", Size: 2343894, SHA: "6de753c547cb3ad4810934298e04d17b196240dfd5378d04367794fd044be8e8"}
	case "darwin/arm64":
		library = PackFile{RelPath: "openclare-capi-0.46.2-macos-arm64.tar.gz", Size: 1804822, SHA: "1cd0d05ca5ba47ffbb3cfcb653472fd625e619d171fc8ec4e5eea4c7ff5b29aa"}
	case "darwin/amd64":
		library = PackFile{RelPath: "openclare-capi-0.46.2-macos-x64.tar.gz", Size: 2227288, SHA: "3d1bcc5779c50f80b629ca79dd9c156dfee36941fc51b33bf701a54ea3db04ba"}
	case "windows/amd64":
		library = PackFile{RelPath: "openclare-capi-0.46.2-windows-x64.tar.gz", Size: 2376111, SHA: "229c34951611d724eb0af6914c1434004f437664d1fb28c5f07f047c27cc15b7"}
	default:
		return ResourcePack{}, false
	}
	library.URL = "https://github.com/marcgardent/openclare/releases/download/v" + openClareVersion + "/" + library.RelPath
	runner, _ := denoRuntime()
	return ResourcePack{ID: "openclare", Name: "openclare " + openClareVersion, Kind: "openclare", License: "GPL-3.0-or-later", LicenseURL: "https://github.com/marcgardent/openclare/blob/v" + openClareVersion + "/LICENSE", Files: []PackFile{library, runner}}, true
}

func extractOpenClare(root, dir string, library PackFile) (string, error) {
	archive, err := os.Open(filepath.Join(root, library.RelPath))
	if err != nil {
		return "", err
	}
	defer archive.Close()
	compressed, err := gzip.NewReader(archive)
	if err != nil {
		return "", err
	}
	defer compressed.Close()
	name := map[string]string{"windows": "openclare_capi.dll", "darwin": "libopenclare_capi.dylib", "linux": "libopenclare_capi.so"}[runtime.GOOS]
	reader := tar.NewReader(io.LimitReader(compressed, 64<<20))
	for {
		entry, err := reader.Next()
		if err != nil {
			return "", fmt.Errorf("openclare: missing library: %w", err)
		}
		if entry.Typeflag != tar.TypeReg || entry.Name != strings.TrimSuffix(library.RelPath, ".tar.gz")+"/lib/"+name {
			continue
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			return "", err
		}
		return name, os.WriteFile(filepath.Join(dir, name), data, 0700)
	}
}

const openClareRunner = `
const [library, preset, settings, layer] = Deno.args
const engine = Deno.dlopen('./' + library, {
    openclare_remesh: { parameters: [
    'buffer','usize','buffer','usize','pointer','usize','buffer','buffer','buffer','usize',
    'buffer','buffer','buffer','usize','buffer','buffer','usize','buffer','buffer','function','pointer'
    ], result: 'pointer' },
    openclare_result_ok: {parameters:['pointer'],result:'i32'},
    openclare_result_error: {parameters:['pointer'],result:'pointer'},
    openclare_result_vertex_count: {parameters:['pointer'],result:'usize'},
    openclare_result_face_count: {parameters:['pointer'],result:'usize'},
    openclare_result_corner_count: {parameters:['pointer'],result:'usize'},
    openclare_result_copy_face_groups: {parameters:['pointer','buffer'],result:'i32'},
    openclare_result_report: {parameters:['pointer'],result:'pointer'},
    openclare_result_copy_positions: {parameters:['pointer','buffer'],result:'void'},
    openclare_result_copy_faces: {parameters:['pointer','buffer','buffer'],result:'void'},
    openclare_result_copy_uv: {parameters:['pointer','u32','buffer'],result:'i32'},
    openclare_result_free: {parameters:['pointer'],result:'void'}
})
const api = engine.symbols
const encoder = new TextEncoder()
const asText = pointer => new Deno.UnsafePointerView(pointer).getCString()
const stage = new Deno.UnsafeCallback({parameters:['pointer','pointer'],result:'i32'}, pointer => {
    console.error('stage: ' + asText(pointer))
    return 0
})
const payload = await new Response(Deno.stdin.readable).arrayBuffer()
const [guideSize] = new Uint32Array(payload,0,1)
const input = payload.slice(4,payload.byteLength-guideSize)
const guides = guideSize ? JSON.parse(new TextDecoder().decode(payload.slice(-guideSize))) : {}
const [vertices, triangles] = new Uint32Array(input,0,2)
if (input.byteLength !== 8 + (vertices + triangles) * 12) throw Error('Invalid triangle buffers')
const positions = new Float32Array(input, 8, vertices * 3)
const indices = new Uint32Array(input, 8 + vertices * 12)
function array(values, count, valid, Type) {
    if (values == null) return null
    if (!Array.isArray(values) || values.length !== count || !values.every(valid)) throw Error('Invalid openclare guide data')
    return new Type(values)
}
const vertex = value => Number.isInteger(value) && value >= 0 && value < vertices
const coord = value => Number.isFinite(value) && Math.abs(value) < 1e30
const density = array(guides.density, vertices, value => value >= 0 && value <= 1 && coord(value), Float32Array)
const groups = array(guides.groups, triangles, value => Number.isInteger(value) && value >= 0 && value <= 4294967295, Uint32Array)
const edges = array(guides.edges, guides.edges?.length, vertex, Uint32Array)
if (edges && edges.length % 2) throw Error('Expected hard edge vertex pairs')
const curves = guides.curves ?? [], poles = guides.poles ?? []
if (!Array.isArray(curves) || !Array.isArray(poles)) throw Error('Expected arrays for curves and poles')
const sizesIn = [], flags = [], linePoints = [], polePoints = [], valences = []
for (const curve of curves) {
    if (!Array.isArray(curve.points) || curve.points.length < 2) throw Error('Expected two or more points per curve')
    sizesIn.push(curve.points.length)
    flags.push((curve.closed ? 1 : 0) | (curve.sharp ? 2 : 0) | (curve.free ? 4 : 0))
    for (const point of curve.points) {
        if (!Array.isArray(point) || point.length !== 3 || !point.every(coord)) throw Error('Invalid curve point')
        linePoints.push(...point)
    }
}
for (const pole of poles) {
    if (!Array.isArray(pole.point) || pole.point.length !== 3 || !pole.point.every(coord) || ![3,5].includes(pole.valence)) throw Error('Invalid pole')
    polePoints.push(...pole.point)
    valences.push(pole.valence)
}
const result = api.openclare_remesh(positions,BigInt(vertices),indices,BigInt(triangles),null,0n,density,groups,edges,BigInt((edges?.length??0)/2),
    curves.length ? new Float32Array(linePoints) : null, curves.length ? new Uint32Array(sizesIn) : null,
    curves.length ? new Uint8Array(flags) : null, BigInt(curves.length), poles.length ? new Float32Array(polePoints) : null,
    poles.length ? new Uint8Array(valences) : null, BigInt(poles.length),encoder.encode(preset+'\0'),encoder.encode(settings+'\0'),stage.pointer,null)
try {
    if (!api.openclare_result_ok(result)) throw Error(asText(api.openclare_result_error(result)))
    const points = new Float32Array(Number(api.openclare_result_vertex_count(result))*3)
    const sizes = new Uint32Array(Number(api.openclare_result_face_count(result)))
    const corners = new Uint32Array(Number(api.openclare_result_corner_count(result)))
    api.openclare_result_copy_positions(result,points)
    api.openclare_result_copy_faces(result,sizes,corners)
    let chunk = ''
    function emit(line) {
        chunk += line+'\n'
        if (chunk.length >= 65536) flush()
    }
    function flush() {
        const bytes = encoder.encode(chunk)
        for (let offset=0; offset<bytes.length;) offset += Deno.stdout.writeSync(bytes.subarray(offset))
        chunk = ''
    }
    for (let index=0; index<points.length; index+=3) emit('v '+points[index]+' '+points[index+1]+' '+points[index+2])
    if (layer !== 'none') {
        const uv = new Float32Array(corners.length*2)
        if (!api.openclare_result_copy_uv(result,layer === 'grid' ? 0 : 1,uv)) throw Error('Missing UV layer')
        for(let index=0; index<uv.length; index+=2) emit('vt '+uv[index]+' '+uv[index+1])
    }
    const faceGroups = groups ? new Uint32Array(sizes.length) : null
    if (groups && !api.openclare_result_copy_face_groups(result,faceGroups)) throw Error('Missing face groups')
    let faceIndex = 0, lastGroup = -1
    for(const line of asText(api.openclare_result_report(result)).split('\n')) if(line) emit('# openclare '+line)
    let offset=0
    for (const size of sizes) {
        if (faceGroups && faceGroups[faceIndex] !== lastGroup) {
            lastGroup = faceGroups[faceIndex]
            emit('g group_'+lastGroup)
        }
        faceIndex++
        let face = 'f'
        for(let count=0; count<size; count++) {
            face += ' '+(corners[offset]+1)
            offset++
            if(layer !== 'none') face += '/'+offset
        }
        emit(face)
    }
    flush()
} finally {
    api.openclare_result_free(result)
    stage.close()
}
Deno.exit(0)
`

func OpenClare(ctx context.Context, root string, model []byte, options model3d.OpenClareOptions, progress func(string)) (RemeshResult, error) {
	values, err := options.Values()
	if err != nil {
		return RemeshResult{}, err
	}
	pack, supported := OpenClarePack()
	if !supported {
		return RemeshResult{}, errors.New("openclare: unsupported platform")
	}
	select {
	case remeshRun <- struct{}{}:
		defer func() { <-remeshRun }()
	case <-ctx.Done():
		return RemeshResult{}, ctx.Err()
	}
	input, err := model3d.TriangleBuffers(ctx, model)
	if err != nil {
		return RemeshResult{}, err
	}
	pack = ActivePack(root, pack)
	for _, file := range pack.Files {
		if _, err := verifyExactFile(root, file); err != nil {
			return RemeshResult{}, err
		}
	}
	dir, err := os.MkdirTemp("", "freefolio-openclare-*")
	if err != nil {
		return RemeshResult{}, err
	}
	defer os.RemoveAll(dir)
	library, err := extractOpenClare(root, dir, pack.Files[0])
	if err != nil {
		return RemeshResult{}, err
	}
	executable, err := extractDeno(root, dir, pack.Files[1])
	if err != nil {
		return RemeshResult{}, err
	}
	if err = os.WriteFile(filepath.Join(dir, "remesh.mjs"), []byte(openClareRunner), 0600); err != nil {
		return RemeshResult{}, err
	}
	layer := values.UV
	if layer == "" {
		layer = "none"
	}
	cmd := denoCommand(ctx, executable, dir, "--allow-ffi", "remesh.mjs", library, values.Preset, values.Config(), layer)
	size := binary.LittleEndian.AppendUint32(nil, uint32(len(values.Guides)))
	cmd.Stdin = io.MultiReader(bytes.NewReader(size), bytes.NewReader(input), strings.NewReader(values.Guides))
	stdout := limitedBuffer{limit: model3d.MaxBytes + 1}
	cmd.Stdout = &stdout
	messages, err := cmd.StderrPipe()
	if err != nil {
		return RemeshResult{}, err
	}
	if err = cmd.Start(); err != nil {
		return RemeshResult{}, err
	}
	var detail strings.Builder
	scanner := bufio.NewScanner(messages)
	for scanner.Scan() {
		if stage, ok := strings.CutPrefix(scanner.Text(), "stage: "); ok {
			if progress != nil {
				progress("openclare · " + stage)
			}
		} else if detail.Len() < 2048 {
			detail.WriteString(scanner.Text() + "\n")
		}
	}
	messages.Close()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return RemeshResult{}, ctx.Err()
	}
	if err != nil {
		return RemeshResult{}, fmt.Errorf("openclare: %w: %s", err, strings.TrimSpace(detail.String()))
	}
	if err = scanner.Err(); err != nil {
		return RemeshResult{}, err
	}
	output := stdout.buf.Bytes()
	stats, err := model3d.StatsOBJ(ctx, output)
	if err != nil {
		return RemeshResult{}, err
	}
	return RemeshResult{Data: output, Stats: stats}, nil
}
