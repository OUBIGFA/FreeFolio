package localresource

import (
	"archive/zip"
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

// RemeshRuntime is the official, unmodified AutoRemesher 1.2.0 release for
// this platform, pinned to the digests GitHub publishes for its assets. The
// macOS release is a disk image, which FreeFolio does not mount.
func RemeshRuntime() (Resource, bool) {
	const prefix = "https://github.com/huxingyi/autoremesher/releases/download/1.2.0/"
	item := Resource{ID: "autoremesher", Name: "AutoRemesher 1.2.0"}
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		item.File = "autoremesher-1.2.0-win32-x86_64.zip"
		item.SHA, item.Size, item.member = "f6184622cef84f0bcf032a0474df44e2076f4c10c159f1af0cb7230259af7476", 21529937, "autoremesher.exe"
	case "linux/amd64":
		item.File = "autoremesher-1.2.0.AppImage"
		item.SHA, item.Size, item.member = "7696394466412abef3eb06f1877bf28e7a670b99f241b384591ca04d2808e625", 28808384, "autoremesher.AppImage"
	default:
		return Resource{}, false
	}
	item.URL = prefix + item.File
	return item, true
}

// RemeshResult is a remeshed OBJ and its validated polygon counts.
type RemeshResult struct {
	Data  []byte
	Stats model3d.MeshStats
}

// One remesh at a time: the program already uses every CPU core.
var remeshRun = make(chan struct{}, 1)

// Remesh converts a welded triangle OBJ (see model3d.TriangleOBJ) into a quad
// mesh with AutoRemesher's command-line mode. progress receives the percent
// the program prints. Cancelling ctx stops the program.
func Remesh(ctx context.Context, root string, input []byte, options model3d.RemeshOptions, progress func(int)) (RemeshResult, error) {
	values, err := options.Values()
	if err != nil {
		return RemeshResult{}, err
	}
	if !model3d.IsOBJ(input) {
		return RemeshResult{}, errors.New("remesh input must be an OBJ mesh")
	}
	pkg, ok := RemeshRuntime()
	if !ok {
		return RemeshResult{}, errors.New("no local remesher for this platform")
	}
	select {
	case remeshRun <- struct{}{}:
		defer func() { <-remeshRun }()
	case <-ctx.Done():
		return RemeshResult{}, ctx.Err()
	}
	pkg = ActiveResource(root, pkg)
	archive, err := verified(root, pkg)
	if err != nil {
		return RemeshResult{}, err
	}
	defer archive.Close()
	scratch, err := os.MkdirTemp("", "freefolio-remesh-*")
	if err != nil {
		return RemeshResult{}, err
	}
	defer os.RemoveAll(scratch)
	exe := filepath.Join(scratch, pkg.member)
	if strings.HasSuffix(pkg.File, ".zip") {
		err = extractRemesher(archive, pkg.Size, scratch)
	} else {
		err = copyExecutable(archive, exe)
	}
	if err != nil {
		return RemeshResult{}, err
	}
	if err := os.WriteFile(filepath.Join(scratch, "input.obj"), input, 0o600); err != nil {
		return RemeshResult{}, err
	}
	// Relative paths: the program opens its input with a narrow-character
	// stream, which cannot open non-ASCII paths such as a localized user folder.
	cmd := exec.CommandContext(ctx, exe, remeshArgs(values)...)
	cmd.Dir = scratch
	cmd.Env = append(os.Environ(), remeshEnv(scratch)...)
	hideConsole(cmd)
	r, w, err := os.Pipe()
	if err != nil {
		return RemeshResult{}, err
	}
	cmd.Stdout, cmd.Stderr = w, w
	if err := cmd.Start(); err != nil {
		r.Close()
		w.Close()
		return RemeshResult{}, err
	}
	w.Close()
	failure, tail := scanRemeshOutput(r, progress, func() { _ = cmd.Process.Kill() })
	r.Close()
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return RemeshResult{}, ctx.Err()
	}
	if failure != "" {
		return RemeshResult{}, fmt.Errorf("AutoRemesher: %s", failure)
	}
	if waitErr != nil {
		return RemeshResult{}, fmt.Errorf("AutoRemesher: %w: %s", waitErr, tail)
	}
	out, err := readLimited(filepath.Join(scratch, "output.obj"), model3d.MaxBytes)
	if errors.Is(err, os.ErrNotExist) {
		return RemeshResult{}, errors.New("AutoRemesher produced no result")
	}
	if err != nil {
		return RemeshResult{}, err
	}
	stats, err := model3d.StatsOBJ(ctx, out)
	if err != nil {
		return RemeshResult{}, fmt.Errorf("AutoRemesher result: %w", err)
	}
	return RemeshResult{Data: out, Stats: stats}, nil
}

func remeshArgs(v model3d.RemeshValues) []string {
	f := func(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }
	return []string{"--input", "input.obj", "--output", "output.obj",
		"--target-quads", strconv.Itoa(v.TargetQuads), "--edge-scaling", f(v.EdgeScaling),
		"--sharp-edge", f(v.SharpEdge), "--smooth-normal", f(v.SmoothNormal),
		"--adaptivity", f(v.Adaptivity), "--anisotropy", f(v.Anisotropy)}
}

// remeshEnv runs the Qt program without a window. The Windows build ships
// the offscreen platform plugin; the Linux AppImage only ships xcb, so it uses
// the desktop session's display, and extracts itself into the scratch folder
// instead of requiring FUSE.
func remeshEnv(scratch string) []string {
	if runtime.GOOS == "windows" {
		return []string{"QT_QPA_PLATFORM=offscreen"}
	}
	return []string{"APPIMAGE_EXTRACT_AND_RUN=1", "TMPDIR=" + scratch}
}

var remeshProgress = regexp.MustCompile(`^(\d{1,3})% done\.`)

// scanRemeshOutput reports progress and stops at the first "Error:" line:
// when its input fails to load the program asks Qt to quit before the event
// loop starts, which Qt ignores, so it would otherwise never exit.
func scanRemeshOutput(r io.Reader, progress func(int), kill func()) (failure, tail string) {
	var last []string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if m := remeshProgress.FindStringSubmatch(line); m != nil {
			if p, err := strconv.Atoi(m[1]); err == nil && progress != nil {
				progress(min(p, 100))
			}
			continue
		}
		if msg, ok := strings.CutPrefix(line, "Error:"); ok && failure == "" {
			failure = strings.TrimSpace(msg)
			kill()
		}
		last = append(last, line)
		if len(last) > 8 {
			last = last[1:]
		}
	}
	return failure, strings.Join(last, "\n")
}

// extractRemesher unpacks the release's program, Qt plugins and runtime
// libraries. Entry names are checked so none can leave the scratch folder.
func extractRemesher(archive *os.File, size int64, dir string) error {
	zr, err := zip.NewReader(archive, size)
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		name := filepath.FromSlash(f.Name)
		if f.FileInfo().IsDir() {
			continue
		}
		if !filepath.IsLocal(name) || strings.Contains(f.Name, "\\") || !f.Mode().IsRegular() {
			return fmt.Errorf("unexpected archive entry: %s", f.Name)
		}
		dst := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		if err := extractZipEntry(f, dst, 0o700); err != nil {
			return err
		}
	}
	return nil
}

func copyExecutable(src *os.File, dst string) error {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, src)
	if err := out.Close(); copyErr == nil {
		copyErr = err
	}
	return copyErr
}

func readLimited(name string, limit int64) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("AutoRemesher result exceeds 256 MiB")
	}
	return data, err
}
