package localresource

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

func denoRuntime() (PackFile, bool) {
	var runner PackFile
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "darwin/arm64":
		runner = PackFile{RelPath: "deno-aarch64-apple-darwin.zip", Size: 39730351, SHA: "09a92f9c78ae8f6215631156dd5585f038aa81f9e20d185d6f8a7dcfe925e17f"}
	case "windows/arm64":
		runner = PackFile{RelPath: "deno-aarch64-pc-windows-msvc.zip", Size: 42111634, SHA: "ff26a561821d20dde72a982a69d5db2dfc70cec75abdfdf620666f4f076d9d41"}
	case "linux/arm64":
		runner = PackFile{RelPath: "deno-aarch64-unknown-linux-gnu.zip", Size: 40977444, SHA: "038787cef2029b4c8260abfea17bbfd7b7af2d62e023d4d629d0006848c36df1"}
	case "darwin/amd64":
		runner = PackFile{RelPath: "deno-x86_64-apple-darwin.zip", Size: 44261942, SHA: "a9b39ef1fb1839eb3a5c37573f3967ce43be4ea0cc0592cacec7a924b2f9e6cb"}
	case "windows/amd64":
		runner = PackFile{RelPath: "deno-x86_64-pc-windows-msvc.zip", Size: 44360302, SHA: "efdeb5d780faba02b4af2dddaaae6b360c188f97f0e43774df56e0240b7aeade"}
	case "linux/amd64":
		runner = PackFile{RelPath: "deno-x86_64-unknown-linux-gnu.zip", Size: 43134427, SHA: "96d071a7efe3104f3aab665ea4cfd7be8268a9b0e1ecdb4648b0108da91dd909"}
	default:
		return PackFile{}, false
	}
	runner.URL = "https://github.com/denoland/deno/releases/download/v2.9.9/" + runner.RelPath
	return runner, true
}

func ThreePack() (ResourcePack, bool) {
	runner, supported := denoRuntime()
	if !supported {
		return ResourcePack{}, false
	}
	library := PackFile{RelPath: "three-0.188.0.tgz", URL: "https://registry.npmjs.org/three/-/three-0.188.0.tgz", Size: 4490394, SHA: "6a831e501974e52888e996ef7f02dd6e4d964e469717f3171249a14049d8b8d9"}
	return ResourcePack{ID: "threejs", Name: "Three.js", Kind: "threejs", License: "MIT", Files: []PackFile{library, runner}}, true
}

func threeModules(ctx context.Context, archive *os.File, dir string) error {
	compressed, err := gzip.NewReader(archive)
	if err != nil {
		return err
	}
	defer compressed.Close()
	reader := tar.NewReader(compressed)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry, err := reader.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name, ok := strings.CutPrefix(entry.Name, "package/")
		if !ok || entry.Typeflag != tar.TypeReg || !(strings.HasPrefix(name, "build/") || strings.HasPrefix(name, "examples/jsm/") || strings.HasPrefix(name, "examples/fonts/")) {
			continue
		}
		total += entry.Size
		if total > 64<<20 || !filepath.IsLocal(name) || strings.Contains(name, "\\") {
			return errors.New("invalid Three.js module archive")
		}
		target := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0600); err != nil {
			return err
		}
	}
}

func prepareThree(ctx context.Context, root, dir string) (string, error) {
	pack, supported := ThreePack()
	if !supported {
		return "", errors.New("Three.js is unavailable on this platform")
	}
	pack = ActivePack(root, pack)
	library, runner := pack.Files[0], pack.Files[1]
	for _, file := range pack.Files {
		if _, err := verifyExactFile(root, file); err != nil {
			return "", err
		}
	}
	archive, err := os.Open(filepath.Join(root, library.RelPath))
	if err != nil {
		return "", err
	}
	defer archive.Close()
	if err = threeModules(ctx, archive, filepath.Join(dir, "modules")); err != nil {
		return "", err
	}
	return extractDeno(root, dir, runner)
}

func extractDeno(root, dir string, runner PackFile) (string, error) {
	binary, err := zip.OpenReader(filepath.Join(root, runner.RelPath))
	if err != nil {
		return "", err
	}
	defer binary.Close()
	name := "deno"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, file := range binary.File {
		if file.Name == name && file.Mode().IsRegular() {
			executable := filepath.Join(dir, name)
			return executable, extractZipEntry(file, executable, 0700)
		}
	}
	return "", errors.New("missing Deno executable")
}

const threeImports = `{"imports":{"three":"./modules/build/three.module.js","three/addons/":"./modules/examples/jsm/","three/examples/":"./modules/examples/","three/webgpu":"./modules/build/three.webgpu.js","three/tsl":"./modules/build/three.tsl.js"}}`

const threeRunner = `
import * as THREE from 'three'
import { GLTFExporter } from 'three/addons/exporters/GLTFExporter.js'
import { OBJExporter } from 'three/addons/exporters/OBJExporter.js'
import { STLExporter } from 'three/addons/exporters/STLExporter.js'
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js'
import { OBJLoader } from 'three/addons/loaders/OBJLoader.js'
import { STLLoader } from 'three/addons/loaders/STLLoader.js'

async function texture(source) {
    if (typeof source === 'string' && !source.startsWith('data:image/')) throw Error('Expected an embedded texture')
    const blob = source instanceof Blob ? source : await (await fetch(source)).blob()
    if (!['image/png','image/jpeg','image/webp'].includes(blob.type)) throw Error('Expected PNG, JPEG or WebP')
    const map = new THREE.Texture(blob)
    map.flipY = false
    map.colorSpace = THREE.SRGBColorSpace
    map.userData.mimeType = blob.type
    return map
}

function embeddedTextures(parser) {
    return { name: 'FreeFolioTextures', async loadTexture(index) {
        const spec = parser.json.textures[index]
        const image = parser.json.images[spec.source]
        if (!image) throw Error('Missing embedded GLB texture')
        const map = await texture(image.uri ?? new Blob([await parser.getDependency('bufferView',image.bufferView)],{type:image.mimeType}))
        const sampler = parser.json.samplers?.[spec.sampler]
        const wrapping = value => value === 33071 ? THREE.ClampToEdgeWrapping : value === 33648 ? THREE.MirroredRepeatWrapping : THREE.RepeatWrapping
        map.wrapS = wrapping(sampler?.wrapS)
        map.wrapT = wrapping(sampler?.wrapT)
        return map
    }}
}

function writeTextures(writer) {
    const images = new Map()
    return { name:'FreeFolioTextures', beforeParse() {
        const processImage = writer.processImage.bind(writer)
        writer.processImage = (image, ...args) => {
            if (!(image instanceof Blob)) return processImage(image,...args)
            if (images.has(image)) return images.get(image)
            const entry = {mimeType:image.type}
            const index = (writer.json.images ??= []).push(entry)-1
            images.set(image,index)
            writer.pending.push(writer.processBufferViewImage(image).then(bufferView => {entry.bufferView=bufferView}))
            return index
        }
    }}
}

async function loadReference(encoded, format) {
    if (!encoded) return null
    const bytes = Uint8Array.fromBase64(encoded)
    if (format === 'obj') return new OBJLoader().parse(new TextDecoder().decode(bytes))
    if (format === 'stl') return new THREE.Mesh(new STLLoader().parse(bytes.buffer), new THREE.MeshStandardMaterial())
    if (format === 'glb') {
        const asset = await new GLTFLoader().register(embeddedTextures).parseAsync(bytes.buffer, '')
        asset.scene.animations = asset.animations
        return asset.scene
    }
    throw new Error('Expected GLB, OBJ or STL input')
}

const request = await new Response(Deno.stdin.readable).json()
const scene = new THREE.Scene()
const input = await loadReference(request.reference, request.inputFormat)
const AsyncFunction = (async function() {}).constructor
console.log = console.info = console.debug = console.error
try {
const build = new AsyncFunction('THREE', 'scene', 'input', 'text', 'images', 'texture', '"use strict";\n' + request.script)
const output = await build(THREE, scene, input, request.text, request.images ?? [], texture)
if (output && output !== scene && output.isObject3D && !output.parent) scene.add(output)
if (request.scale !== 1) {
    const group = new THREE.Group()
    group.add(...scene.children.slice())
    group.scale.setScalar(request.scale)
    scene.add(group)
}
scene.updateMatrixWorld(true)
let meshes = 0
scene.traverseVisible(object => {
    if (!object.isMesh) return
    const position = object.geometry.getAttribute('position')
    if (!position || position.count < 3) throw new Error('Mesh needs at least three vertices')
    if (!object.geometry.getAttribute('normal')) object.geometry.computeVertexNormals()
    meshes++
})
if (!meshes) throw new Error('Add at least one visible mesh to scene')
let bytes
if (request.format === 'glb') {
    const animations = []
    scene.traverse(object => animations.push(...object.animations))
    const data = await new GLTFExporter().register(writeTextures).parseAsync(scene, {binary: true, animations})
    bytes = new Uint8Array(data)
} else if (request.format === 'stl') {
    bytes = new Uint8Array(new STLExporter().parse(scene, {binary: true}).buffer)
} else {
    bytes = new TextEncoder().encode(new OBJExporter().parse(scene))
}
let offset = 0
while (offset < bytes.length) offset += await Deno.stdout.write(bytes.subarray(offset))
Deno.exit(0)
} catch (failure) {
    console.error('Three.js modeling error: ' + String(failure).split('\n')[0].slice(0, 512))
    Deno.exit(1)
}
`

type ThreeRequest struct {
	Script      string   `json:"script"`
	Format      string   `json:"format"`
	Scale       float64  `json:"scale"`
	Reference   []byte   `json:"reference,omitempty"`
	InputFormat string   `json:"inputFormat,omitempty"`
	Text        string   `json:"text"`
	Images      []string `json:"images,omitempty"`
}

type ThreeScriptError string

func (failure ThreeScriptError) Error() string { return "Three.js: " + string(failure) }

var threeRuns = make(chan struct{}, 2)

func denoCommand(ctx context.Context, executable, dir string, options ...string) *exec.Cmd {
	args := []string{"run", "--quiet", "--no-config", "--no-lock", "--no-prompt", "--no-npm", "--no-remote", "--cached-only", "--deny-net", "--deny-write", "--deny-env", "--deny-run", "--deny-sys", "--v8-flags=--max-old-space-size=512"}
	cmd := exec.CommandContext(ctx, executable, append(args, options...)...)
	hideConsole(cmd)
	cmd.Dir = dir
	cmd.Env = []string{"DENO_DIR=" + filepath.Join(dir, "cache"), "DENO_NO_UPDATE_CHECK=1", "NO_COLOR=1", "TMPDIR=" + dir, "TEMP=" + dir, "TMP=" + dir}
	return cmd
}

func ThreeModel(ctx context.Context, root string, req ThreeRequest) ([]byte, error) {
	if strings.TrimSpace(req.Script) == "" || len(req.Script) > 1<<20 {
		return nil, errors.New("Three.js: expected a script up to 1 MiB")
	}
	options, err := (model3d.ThreeOptions{Format: req.Format, Scale: req.Scale}).Values()
	if err != nil {
		return nil, err
	}
	req.Format, req.Scale = options.Format, options.Scale
	if len(req.Reference) > 0 {
		if err = model3d.ValidateAsset(req.InputFormat, req.Reference); err != nil {
			return nil, err
		}
	}
	select {
	case threeRuns <- struct{}{}:
		defer func() { <-threeRuns }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	dir, err := os.MkdirTemp("", "freefolio-three-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	executable, err := prepareThree(ctx, root, dir)
	if err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(dir, "imports.json"), []byte(threeImports), 0600); err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(dir, "model.mjs"), []byte(threeRunner), 0600); err != nil {
		return nil, err
	}
	request, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := denoCommand(ctx, executable, dir, "--allow-read=./modules", "--deny-ffi", "--import-map=imports.json", "model.mjs")
	cmd.Stdin = bytes.NewReader(request)
	stdout, stderr := limitedBuffer{limit: model3d.MaxBytes + 1}, limitedBuffer{limit: 4096}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		message := strings.TrimSpace(stderr.buf.String())
		if _, diagnostic, ok := strings.Cut(message, "Three.js modeling error: "); ok && !strings.ContainsAny(diagnostic, "/\\\n\r") {
			return nil, ThreeScriptError(diagnostic)
		}
		return nil, fmt.Errorf("Three.js: %w: %s", err, message)
	}
	data := stdout.buf.Bytes()
	if err := model3d.ValidateAsset(req.Format, data); err != nil {
		return nil, err
	}
	return data, nil
}
