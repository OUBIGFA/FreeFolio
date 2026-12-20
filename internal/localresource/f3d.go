package localresource

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

func F3DRuntime() (Resource, bool) {
	item := Resource{ID: "f3d", Name: "F3D 4.0.1"}
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64":
		item.File, item.Size, item.SHA = "F3D-4.0.1-Linux-x86_64-raytracing.tar.gz", 183989914, "c25b3ad6a4b9527fadeb0a1aec66baf608a40dbf6bf5666ea85fc6f1b2bfbf95"
	case "windows/amd64":
		item.File, item.Size, item.SHA = "F3D-4.0.1-Windows-x86_64-raytracing.zip", 110967948, "8df790b42a67904d887f728f974b10fb1a9329967f9467019000c06172e99daf"
	default:
		return Resource{}, false
	}
	item.URL = "https://github.com/f3d-app/f3d/releases/download/v4.0.1/" + item.File
	return item, true
}

type F3DSession struct {
	dir, exe, input, digest string
}

func (session *F3DSession) Close() {
	if session.dir != "" {
		_ = os.RemoveAll(session.dir)
	}
	*session = F3DSession{}
}

func (session *F3DSession) prepare(ctx context.Context, root string, data []byte) (err error) {
	item, ok := F3DRuntime()
	if !ok {
		return errors.New("F3D: unsupported platform")
	}
	item = ActiveResource(root, item)
	if session.digest == item.SHA {
		return nil
	}
	session.Close()
	file, err := verified(root, item)
	if err != nil {
		return err
	}
	defer file.Close()
	dir, err := os.MkdirTemp("", "freefolio-f3d-*")
	if err != nil {
		return err
	}
	session.dir = dir
	defer func() {
		if err != nil {
			session.Close()
		}
	}()
	if err = extractF3D(ctx, file, item, dir); err != nil {
		return err
	}
	session.exe = filepath.Join(dir, "bin", "f3d")
	if runtime.GOOS == "windows" {
		session.exe += ".exe"
	}
	session.input = "model.glb"
	switch {
	case model3d.IsOBJ(data):
		session.input = "model.obj"
		var geometry bytes.Buffer
		for line := range bytes.SplitSeq(data, []byte("\n")) {
			line = bytes.TrimSpace(line)
			word := bytes.Fields(line)
			if len(word) == 0 {
				continue
			}
			switch string(word[0]) {
			case "v", "vn", "vt", "f", "s":
				geometry.Write(line)
				geometry.WriteByte('\n')
			}
		}
		data = geometry.Bytes()
	case model3d.IsSTL(data):
		session.input = "model.stl"
	default:
		if err = model3d.Validate(data); err != nil {
			return err
		}
	}
	if err = os.WriteFile(filepath.Join(dir, session.input), data, 0600); err != nil {
		return err
	}
	session.digest = item.SHA
	return nil
}

func extractF3D(ctx context.Context, file *os.File, item Resource, dir string) error {
	prefix := strings.TrimSuffix(strings.TrimSuffix(item.File, ".zip"), ".tar.gz") + "/"
	var total int64
	target := func(member string, size int64) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		name, ok := strings.CutPrefix(member, prefix)
		if !ok || !filepath.IsLocal(name) || strings.Contains(name, "\\") || size < 0 || size > 2<<30-total {
			return "", errors.New("invalid F3D archive")
		}
		total += size
		path := filepath.Join(dir, filepath.FromSlash(name))
		return path, os.MkdirAll(filepath.Dir(path), 0700)
	}
	if strings.HasSuffix(item.File, ".zip") {
		archive, err := zip.NewReader(file, item.Size)
		if err != nil {
			return err
		}
		for _, entry := range archive.File {
			if !entry.Mode().IsRegular() {
				continue
			}
			path, err := target(entry.Name, int64(entry.UncompressedSize64))
			if err != nil {
				return err
			}
			if err = extractZipEntry(entry, path, 0700); err != nil {
				return err
			}
		}
		return nil
	}
	compressed, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer compressed.Close()
	archive := tar.NewReader(compressed)
	links := map[string]string{}
	for {
		entry, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if entry.Typeflag == tar.TypeDir {
			continue
		}
		path, err := target(entry.Name, entry.Size)
		if err != nil {
			return err
		}
		if entry.Typeflag == tar.TypeSymlink && filepath.IsLocal(entry.Linkname) && filepath.Base(entry.Linkname) == entry.Linkname {
			links[path] = entry.Linkname
			continue
		}
		if entry.Typeflag != tar.TypeReg {
			return errors.New("unsupported F3D archive entry")
		}
		output, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0700)
		if err != nil {
			return err
		}
		_, err = io.Copy(output, archive)
		if err = errors.Join(err, output.Close()); err != nil {
			return err
		}
	}
	for path, link := range links {
		if err = os.Symlink(link, path); err != nil {
			return err
		}
	}
	return nil
}

func (session *F3DSession) Render(ctx context.Context, root string, model *model3d.Model, data []byte, view model3d.View) (image.Image, error) {
	if err := session.prepare(ctx, root, data); err != nil {
		return nil, err
	}
	eye, target := model.Camera(view)
	args := []string{"--no-config", "--no-cache", "--no-background", "--verbose=error", "--output=frame.png", "--camera-view-up=+Y", "--camera-view-angle=45", "--anti-aliasing=fxaa", fmt.Sprintf("--resolution=%d,%d", view.Width, view.Height), fmt.Sprintf("--camera-position=%g,%g,%g", eye[0], eye[1], eye[2]), fmt.Sprintf("--camera-focal-point=%g,%g,%g", target[0], target[1], target[2])}
	if view.Orthographic {
		args = append(args, "--camera-orthographic")
	}
	if view.Edges {
		args = append(args, "--edges")
	}
	switch view.Shading {
	case model3d.Clay:
		args = append(args, "--color=#f0f0f0", "--roughness=0.85", "--metallic=0")
	case model3d.Unlit:
		args = append(args, "--unlit")
	case model3d.UVChecker:
		args = append(args, "--checkerboard")
	}
	options := view.Studio
	for _, flag := range []struct {
		set  bool
		name string
	}{{options.Grid, "grid"}, {options.Axis, "axis"}, {options.AO, "ambient-occlusion"}, {options.Tone, "tone-mapping"}, {options.Environment, "hdri-ambient"}, {options.Bones, "armature"}, {options.Glyphs, "normal-glyphs"}, {options.Points, "point-sprites"}, {options.Depth, "display-depth"}, {options.Raytrace, "raytracing"}, {options.Denoise && options.Raytrace, "raytracing-denoise"}} {
		if flag.set {
			args = append(args, "--"+flag.name)
		}
	}
	if options.Raytrace {
		args = append(args, fmt.Sprintf("--raytracing-samples=%d", max(1, options.Samples)))
	}
	if options.Light > 0 {
		args = append(args, fmt.Sprintf("--light-intensity=%g", options.Light))
	}
	if options.Time > 0 {
		args = append(args, fmt.Sprintf("--animation-time=%g", options.Time))
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, session.exe, append(args, session.input)...)
	cmd.Dir = session.dir
	hideConsole(cmd)
	message := limitedBuffer{limit: 2048}
	cmd.Stderr = &message
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("F3D: %w: %s", err, strings.TrimSpace(message.buf.String()))
	}
	path := filepath.Join(session.dir, "frame.png")
	defer os.Remove(path)
	frame, err := readLimited(path, 32<<20)
	if err != nil {
		return nil, err
	}
	config, err := png.DecodeConfig(bytes.NewReader(frame))
	if err != nil || config.Width != view.Width || config.Height != view.Height {
		return nil, errors.New("F3D: invalid image size")
	}
	return png.Decode(bytes.NewReader(frame))
}
