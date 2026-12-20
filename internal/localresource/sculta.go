package localresource

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/svgasset"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	ScultaVersion = "0.4.7"
)

// ScultaPack describes the official, unmodified GPL-3.0-or-later native release.
func ScultaPack() (ResourcePack, bool) {
	var file, digest string
	var size int64
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		file, digest, size = "sculta-windows-x86_64.zip", "e3219806d314595138a8cba5ab9cbee6c8dc3f2d212ceaa5bbff75808eb30eea", 4034554
	case "linux/amd64":
		file, digest, size = "sculta-linux-x86_64-musl.tar.gz", "6372c368ff2fd2c5525d400ef1746ea8765617c0c0f701809933027d6d107f29", 3865786
	case "linux/arm64":
		file, digest, size = "sculta-linux-aarch64-musl.tar.gz", "214a9b47ebfdcca1d7e2f16b012c8f73300663c81f85b783384d12f1ae4e532d", 3349907
	case "darwin/amd64":
		file, digest, size = "sculta-macos-x86_64.tar.gz", "df10df3d161469af1540b35d14dcd3450871097845d17a4dda5904c4a93af9cc", 3597185
	case "darwin/arm64":
		file, digest, size = "sculta-macos-aarch64.tar.gz", "5dad2c36edd2341759995ee164d1462e0f54d67aeedbf73d1cc2a4467e7ae554", 3163296
	default:
		return ResourcePack{}, false
	}
	return ResourcePack{ID: "sculta", Name: "Sculta " + ScultaVersion, Kind: "sculta", License: "GPL-3.0-or-later", LicenseURL: "https://www.gnu.org/licenses/gpl-3.0.html", Files: []PackFile{{RelPath: file, URL: "https://github.com/wrong-nebula/sculta/releases/download/v" + ScultaVersion + "/" + file, Size: size, SHA: digest}}}, true
}

func scultaExecutable(ctx context.Context, root string) (string, string, error) {
	pack, ok := ScultaPack()
	if !ok {
		return "", "", errors.New("Sculta is unavailable on this platform")
	}
	pack = ActivePack(root, pack)
	if _, err := verifyExactFile(root, pack.Files[0]); err != nil {
		return "", "", err
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	dir, err := os.MkdirTemp("", "freefolio-sculta-")
	if err != nil {
		return "", "", err
	}
	if runtime.GOOS == "windows" {
		archive, err := zip.OpenReader(filepath.Join(root, pack.Files[0].RelPath))
		if err != nil {
			os.RemoveAll(dir)
			return "", "", err
		}
		defer archive.Close()
		for _, entry := range archive.File {
			name := filepath.ToSlash(entry.Name)
			if name != "sculta.exe" && name != "sculta-mcp.exe" || entry.Mode().IsDir() || !filepath.IsLocal(name) {
				continue
			}
			target := filepath.Join(dir, filepath.FromSlash(name))
			if err := extractZipEntry(entry, target, 0700); err != nil {
				os.RemoveAll(dir)
				return "", "", err
			}
			if name == "sculta.exe" {
				return target, dir, nil
			}
		}
	} else {
		archive, err := os.Open(filepath.Join(root, pack.Files[0].RelPath))
		if err != nil {
			os.RemoveAll(dir)
			return "", "", err
		}
		defer archive.Close()
		if err := extractScultaTar(ctx, archive, dir); err != nil {
			os.RemoveAll(dir)
			return "", "", err
		}
		return filepath.Join(dir, "sculta"), dir, nil
	}
	os.RemoveAll(dir)
	return "", "", errors.New("missing Sculta executable")
}

func extractScultaTar(ctx context.Context, source io.Reader, dir string) error {
	gzipReader, err := gzip.NewReader(source)
	if err != nil {
		return err
	}
	defer gzipReader.Close()
	tarReader := tar.NewReader(gzipReader)
	found := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if entry.Name != "sculta" && entry.Name != "sculta-mcp" {
			continue
		}
		if entry.Typeflag != tar.TypeReg || entry.Size < 0 || entry.Size > 64<<20 {
			return errors.New("invalid Sculta archive entry")
		}
		name := filepath.Base(entry.Name)
		target := filepath.Join(dir, name)
		file, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
		if err != nil {
			return err
		}
		_, copyErr := io.CopyN(file, tarReader, entry.Size)
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if name == "sculta" {
			found = true
		}
	}
	if !found {
		return errors.New("missing Sculta executable")
	}
	return nil
}

type ScultaRequest struct {
	Script, Format, CAD, Drawing, View, Unit, Dialect, Profile, Pivot string
	Strict, Scene, Render, Draw                                       bool
	Critique                                                          bool
	Size, Smooth                                                      int
	Tolerance                                                         float64
	Disjoint, RawBox                                                  bool
	Reference                                                         []byte
	ReferenceFormat                                                   string
}
type ScultaAsset struct {
	Data   []byte
	Format string
}
type ScultaResult struct {
	Data         []byte
	Format       string
	CAD          []ScultaAsset
	Render, Draw []byte
	Report       string
}

func ScultaSpec(ctx context.Context, root, dialect string) (string, error) {
	executable, dir, err := scultaExecutable(ctx, root)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, executable, "spec", "--dialect", dialect)
	hideConsole(cmd)
	cmd.Env = []string{"NO_COLOR=1"}
	var stdout, stderr limitedBuffer
	stdout.limit, stderr.limit = 2<<20, 8<<10
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("Sculta specification: %s", strings.TrimSpace(stderr.buf.String()))
	}
	return strings.TrimSpace(stdout.buf.String()), nil
}

// ScultaInspect returns the official CLI's geometric report for a connected mesh.
func ScultaInspect(ctx context.Context, root string, data []byte, format string) (string, error) {
	if len(data) == 0 || len(data) > model3d.MaxBytes {
		return "", errors.New("Sculta: reference mesh is empty or too large")
	}
	if format != "glb" && format != "obj" && format != "stl" {
		return "", fmt.Errorf("Sculta: unsupported reference format %q", format)
	}
	executable, binDir, err := scultaExecutable(ctx, root)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(binDir)
	scratch, err := os.MkdirTemp("", "freefolio-sculta-inspect-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(scratch)
	name := "input." + format
	if err := os.WriteFile(filepath.Join(scratch, name), data, 0600); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, executable, "inspect", "--json", name)
	hideConsole(cmd)
	cmd.Dir = scratch
	cmd.Env = []string{"NO_COLOR=1", "TEMP=" + scratch, "TMP=" + scratch}
	var stdout, stderr limitedBuffer
	stdout.limit, stderr.limit = 256<<10, 8<<10
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("Sculta inspect: %s", strings.TrimSpace(stderr.buf.String()))
	}
	return strings.TrimSpace(stdout.buf.String()), nil
}

func ScultaModel(ctx context.Context, root string, req ScultaRequest) (ScultaResult, error) {
	if strings.TrimSpace(req.Script) == "" || len(req.Script) > 1<<20 {
		return ScultaResult{}, errors.New("Sculta: expected a script up to 1 MiB")
	}
	if req.Format == "" {
		req.Format = "glb"
	}
	switch req.Format {
	case "glb", "obj", "stl", "3mf", "step":
	default:
		return ScultaResult{}, fmt.Errorf("Sculta: unsupported format %q", req.Format)
	}
	if req.Unit == "" {
		req.Unit = "m"
	}
	if req.Dialect == "" {
		req.Dialect = "pipe"
	}
	if req.Profile == "" {
		req.Profile = "general"
	}
	if req.Pivot == "" {
		req.Pivot = "origin"
	}
	if req.View == "" {
		req.View = "quad"
	}
	if req.Size == 0 {
		req.Size = 512
	}
	executable, binDir, err := scultaExecutable(ctx, root)
	if err != nil {
		return ScultaResult{}, err
	}
	defer os.RemoveAll(binDir)
	scratch, err := os.MkdirTemp("", "freefolio-sculta-run-")
	if err != nil {
		return ScultaResult{}, err
	}
	defer os.RemoveAll(scratch)
	if len(req.Reference) > 0 {
		ext := req.ReferenceFormat
		if ext != "glb" && ext != "obj" && ext != "stl" {
			return ScultaResult{}, fmt.Errorf("Sculta: unsupported reference format %q", ext)
		}
		if err := os.WriteFile(filepath.Join(scratch, "input."+ext), req.Reference, 0600); err != nil {
			return ScultaResult{}, err
		}
	}
	outName := "output." + req.Format
	args := []string{"eval", "--json", "--fs-root", scratch, "--unit", req.Unit, "--dialect", req.Dialect, "--profile", req.Profile, "--pivot", req.Pivot, "--smooth", fmt.Sprint(req.Smooth), "--size", fmt.Sprint(req.Size), "--out", outName}
	if req.Tolerance > 0 {
		args = append(args, "--contact-tolerance", fmt.Sprint(req.Tolerance))
	}
	if req.Critique {
		args = append(args, "--critique")
	}
	if req.CAD == "step" || req.CAD == "both" {
		args = append(args, "--out", "output.step")
	}
	if req.CAD == "3mf" || req.CAD == "both" {
		args = append(args, "--out", "output.3mf")
	}
	if req.Strict {
		args = append(args, "--strict")
	} else {
		args = append(args, "--no-strict")
	}
	if req.Scene {
		args = append(args, "--scene")
	}
	if req.Disjoint {
		args = append(args, "--report-disjoint")
	}
	if req.RawBox {
		args = append(args, "--raw-box")
	}
	if req.Render {
		args = append(args, "--render", "render.png", "--view", req.View)
	}
	if req.Draw {
		args = append(args, "--draw", "drawing.svg")
	}
	runCtx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, executable, args...)
	hideConsole(cmd)
	cmd.Dir = scratch
	cmd.Env = []string{"NO_COLOR=1", "TEMP=" + scratch, "TMP=" + scratch}
	cmd.Stdin = bytes.NewReader([]byte(req.Script))
	var stdout, stderr limitedBuffer
	stdout.limit, stderr.limit = 2<<20, 16<<10
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if runCtx.Err() != nil {
			return ScultaResult{}, runCtx.Err()
		}
		msg := strings.TrimSpace(stderr.buf.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.buf.String())
		}
		if len(msg) > 600 {
			msg = msg[:600] + "…"
		}
		return ScultaResult{}, fmt.Errorf("Sculta: %s", msg)
	}
	data, err := readLimitedNamed(filepath.Join(scratch, outName), model3d.MaxBytes, "Sculta model")
	if err != nil {
		return ScultaResult{}, err
	}
	if err := model3d.ValidateAsset(req.Format, data); err != nil {
		return ScultaResult{}, err
	}
	result := ScultaResult{Data: data, Format: req.Format, Report: strings.TrimSpace(stdout.buf.String())}
	if req.CAD == "step" || req.CAD == "both" {
		data, readErr := readLimitedNamed(filepath.Join(scratch, "output.step"), model3d.MaxBytes, "Sculta STEP")
		err = readErr
		if err != nil {
			return ScultaResult{}, err
		}
		if err := model3d.ValidateAsset("step", data); err != nil {
			return ScultaResult{}, err
		}
		result.CAD = append(result.CAD, ScultaAsset{Data: data, Format: "step"})
	}
	if req.CAD == "3mf" || req.CAD == "both" {
		data, readErr := readLimitedNamed(filepath.Join(scratch, "output.3mf"), model3d.MaxBytes, "Sculta 3MF")
		err = readErr
		if err != nil {
			return ScultaResult{}, err
		}
		if err := model3d.ValidateAsset("3mf", data); err != nil {
			return ScultaResult{}, err
		}
		result.CAD = append(result.CAD, ScultaAsset{Data: data, Format: "3mf"})
	}
	if req.Render {
		result.Render, err = readLimitedNamed(filepath.Join(scratch, "render.png"), 16<<20, "Sculta render")
		if err != nil {
			return ScultaResult{}, err
		}
		if _, err = png.DecodeConfig(bytes.NewReader(result.Render)); err != nil {
			return ScultaResult{}, fmt.Errorf("Sculta render: %w", err)
		}
	}
	if req.Draw {
		result.Draw, err = readLimitedNamed(filepath.Join(scratch, "drawing.svg"), 16<<20, "Sculta drawing")
		if err != nil {
			return ScultaResult{}, err
		}
		if err = svgasset.Validate(result.Draw); err != nil {
			return ScultaResult{}, err
		}
	}
	return result, nil
}
