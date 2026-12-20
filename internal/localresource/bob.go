package localresource

import (
	"bytes"
	"context"
	"encoding/json"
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
	"sync"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

const (
	BobVersionTag = "0.1.10"
	bobBinarySHA  = "9eb178a38ede664475ca8f418aff7edff4cf656fd2012c720fd19670e1b212fb"
	bobBinarySize = 1109488
	bobMaxOutput  = 4 << 20
)

// BobRuntime is the official, unmodified Bob static Linux x86-64 release,
// pinned to the SHA-256 digest published with the GitHub release. Linux x64
// runs it natively; Windows runs it through WSL (or Docker); macOS runs it
// through Docker (using QEMU on Apple Silicon to avoid Rosetta issue #34).
func BobRuntime() (Resource, bool) {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64", "windows/amd64", "darwin/amd64", "darwin/arm64":
	default:
		return Resource{}, false
	}
	return Resource{
		ID:   "bob",
		Name: "Bob " + BobVersionTag,
		File: "bob-" + BobVersionTag + "-linux-x86_64",
		URL:  "https://github.com/Bndrwe/bob/releases/download/v" + BobVersionTag + "/bob-linux-x86_64",
		SHA:  bobBinarySHA,
		Size: bobBinarySize,
	}, true
}

// BobEvalRequest configures one `bob eval` invocation.
type BobEvalRequest struct {
	Script       string
	Scene        bool
	Full         bool
	Preview      bool
	ModelFormat  string
	RenderFormat string
	Width        int
	Height       int
	SPP          int
	Frames       int
	FPS          int
}

// BobEvalResult holds Bob's parsed JSON report and any generated files.
type BobEvalResult struct {
	Report      model3d.BobEvalReport
	RawJSON     string
	ModelBytes  []byte
	ModelExt    string
	RenderBytes []byte
	RenderExt   string
}

// Limit concurrent Bob processes to avoid saturating all CPU cores across
// multiple whiteboard nodes.
var bobRun = make(chan struct{}, 2)

var (
	bobSpecMu    sync.Mutex
	bobSpecCache = map[string]string{}
)

var bobAllowedTopics = map[string]bool{
	"":          true,
	"core":      true,
	"materials": true,
	"scene":     true,
	"anim":      true,
	"sculta":    true,
	"cli":       true,
	"all":       true,
}

// BobVersion runs `bob version` and returns the trimmed version string.
func BobVersion(ctx context.Context, root string) (string, error) {
	stdout, stderr, err := runBob(ctx, root, "", nil, []string{"version"})
	if err != nil {
		return "", bobExecError(err, stderr, stdout)
	}
	return strings.TrimSpace(string(stdout)), nil
}

// BobSpec returns Bob's built-in language specification for topic (empty for core,
// or materials, scene, anim, sculta, cli, all). Verified results are cached in memory.
func BobSpec(ctx context.Context, root, topic string) (string, error) {
	topic = strings.ToLower(strings.TrimSpace(topic))
	if !bobAllowedTopics[topic] {
		return "", fmt.Errorf("unsupported bob spec topic: %q", topic)
	}
	override := strings.TrimSpace(os.Getenv("FREEFOLIO_BOB_BIN"))
	runtimeFile, _ := BobRuntime()
	cacheKey := override + "\x00" + root + "\x00" + ActiveResource(root, runtimeFile).SHA + "\x00" + topic
	bobSpecMu.Lock()
	if cached, ok := bobSpecCache[cacheKey]; ok {
		bobSpecMu.Unlock()
		return cached, nil
	}
	bobSpecMu.Unlock()

	args := []string{"spec"}
	if topic != "" && topic != "core" {
		args = append(args, topic)
	}
	stdout, stderr, err := runBob(ctx, root, "", nil, args)
	if err != nil {
		return "", bobExecError(err, stderr, stdout)
	}
	text := strings.TrimSpace(string(stdout))
	bobSpecMu.Lock()
	bobSpecCache[cacheKey] = text
	bobSpecMu.Unlock()
	return text, nil
}

// BobEval executes a Bob `.pipe` script in an isolated scratch directory,
// parses its structured JSON geometry report, and reads back any exported 3D
// model and path-traced render. Script errors returned as JSON (`ok: false`)
// are populated in result.Report with a nil Go error so callers and AI agents
// can inspect exact line/column diagnostics.
func BobEval(ctx context.Context, root string, req BobEvalRequest) (BobEvalResult, error) {
	if strings.TrimSpace(req.Script) == "" {
		return BobEvalResult{}, errors.New("bob script is empty")
	}
	modelFmt := strings.ToLower(strings.TrimSpace(req.ModelFormat))
	switch modelFmt {
	case "", "glb", "stl", "obj":
	default:
		return BobEvalResult{}, fmt.Errorf("unsupported bob model format: %q", req.ModelFormat)
	}
	renderFmt := strings.ToLower(strings.TrimSpace(req.RenderFormat))
	switch renderFmt {
	case "", "png", "gif", "y4m":
	default:
		return BobEvalResult{}, fmt.Errorf("unsupported bob render format: %q", req.RenderFormat)
	}

	args := []string{"eval", "--json"}
	if req.Full {
		args = append(args, "--full")
	}
	if req.Scene {
		args = append(args, "--scene")
	}
	if req.Preview {
		args = append(args, "--preview")
	}
	if req.Width > 0 && req.Height > 0 {
		args = append(args, "--size", fmt.Sprintf("%dx%d", req.Width, req.Height))
	}
	if req.SPP > 0 {
		args = append(args, "--spp", strconv.Itoa(req.SPP))
	}
	if renderFmt == "png" {
		args = append(args, "--frames", "1")
	} else if req.Frames > 0 && renderFmt != "" {
		args = append(args, "--frames", strconv.Itoa(req.Frames))
	}
	if req.FPS > 0 && renderFmt != "png" && renderFmt != "" {
		args = append(args, "--fps", strconv.Itoa(req.FPS))
	}
	var modelName, renderName string
	if modelFmt != "" {
		modelName = "output." + modelFmt
		args = append(args, "--out", modelName)
	}
	if renderFmt != "" {
		renderName = "render." + renderFmt
		args = append(args, "--render", renderName)
	}
	var scratch string
	if modelName != "" || renderName != "" {
		var err error
		scratch, err = os.MkdirTemp("", "freefolio-bob-*")
		if err != nil {
			return BobEvalResult{}, err
		}
		defer os.RemoveAll(scratch)
	}
	stdout, stderr, runErr := runBob(ctx, root, scratch, strings.NewReader(req.Script), args)
	if ctx.Err() != nil {
		return BobEvalResult{}, ctx.Err()
	}

	rawJSON := extractBobJSON(stdout)
	var report model3d.BobEvalReport
	if rawJSON != "" && json.Unmarshal([]byte(rawJSON), &report) == nil {
		if !report.OK {
			return BobEvalResult{Report: report, RawJSON: rawJSON}, nil
		}
	} else if runErr != nil {
		return BobEvalResult{}, bobExecError(runErr, stderr, stdout)
	} else {
		return BobEvalResult{}, fmt.Errorf("bob eval returned unexpected output: %s", strings.TrimSpace(string(stdout)))
	}
	if runErr != nil {
		return BobEvalResult{}, bobExecError(runErr, stderr, stdout)
	}

	result := BobEvalResult{
		Report:  report,
		RawJSON: rawJSON,
	}
	if modelName != "" {
		data, err := readLimitedNamed(filepath.Join(scratch, modelName), model3d.MaxBytes, "Bob model")
		if err != nil {
			return BobEvalResult{}, err
		}
		result.ModelBytes = data
		result.ModelExt = "." + modelFmt
	}
	if renderName != "" {
		renderPath := filepath.Join(scratch, renderName)
		if _, statErr := os.Stat(renderPath); errors.Is(statErr, os.ErrNotExist) && renderFmt == "png" {
			numbered := filepath.Join(scratch, "render_0000.png")
			if _, err2 := os.Stat(numbered); err2 == nil {
				renderPath = numbered
			}
		}
		data, err := readLimitedNamed(renderPath, model3d.MaxBytes, "Bob render")
		if err != nil {
			return BobEvalResult{}, err
		}
		result.RenderBytes = data
		result.RenderExt = "." + renderFmt
	}
	return result, nil
}

// BobInspect inspects an STL, OBJ, or GLB mesh using `bob inspect`. GLB inputs
// are converted to a welded triangle OBJ via model3d.TriangleOBJ first.
func BobInspect(ctx context.Context, root string, data []byte, format string) (model3d.BobInspectReport, error) {
	if len(data) == 0 {
		return model3d.BobInspectReport{}, errors.New("mesh data is empty")
	}
	ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(format), "."))
	meshBytes := data
	switch ext {
	case "obj", "stl":
	default:
		objData, err := model3d.TriangleOBJ(ctx, data)
		if err != nil {
			return model3d.BobInspectReport{}, fmt.Errorf("convert mesh for bob inspect: %w", err)
		}
		meshBytes = objData
		ext = "obj"
	}

	scratch, err := os.MkdirTemp("", "freefolio-bob-inspect-*")
	if err != nil {
		return model3d.BobInspectReport{}, err
	}
	defer os.RemoveAll(scratch)

	meshName := "input." + ext
	if err := os.WriteFile(filepath.Join(scratch, meshName), meshBytes, 0o600); err != nil {
		return model3d.BobInspectReport{}, err
	}
	stdout, stderr, err := runBob(ctx, root, scratch, nil, []string{"inspect", meshName})
	if err != nil {
		return model3d.BobInspectReport{}, bobExecError(err, stderr, stdout)
	}
	return ParseBobInspect(string(stdout)), nil
}

var (
	bobInspectVerts = regexp.MustCompile(`\bV=(\d+)`)
	bobInspectFaces = regexp.MustCompile(`\bF=(\d+)`)
	bobInspectWT    = regexp.MustCompile(`\bWT=(\S+)`)
	bobInspectNM    = regexp.MustCompile(`\bNM=(\d+)`)
	bobInspectB     = regexp.MustCompile(`\bB=(\d+)`)
	bobInspectGenus = regexp.MustCompile(`\bg=(-?\d+)`)
	bobInspectVol   = regexp.MustCompile(`\bvol=([0-9eE.+-]+)`)
	bobInspectBBox  = regexp.MustCompile(`\bbbox=(\[[^\s]+\]\.\.\[[^\s]+\])`)
)

// ParseBobInspect extracts structured fields from `bob inspect` text output.
func ParseBobInspect(raw string) model3d.BobInspectReport {
	trimmed := strings.TrimSpace(raw)
	report := model3d.BobInspectReport{Raw: trimmed}
	if m := bobInspectVerts.FindStringSubmatch(trimmed); m != nil {
		report.Verts, _ = strconv.Atoi(m[1])
	}
	if m := bobInspectFaces.FindStringSubmatch(trimmed); m != nil {
		report.Faces, _ = strconv.Atoi(m[1])
	}
	if m := bobInspectWT.FindStringSubmatch(trimmed); m != nil {
		report.Watertight = strings.EqualFold(m[1], "ok")
	}
	if m := bobInspectNM.FindStringSubmatch(trimmed); m != nil {
		report.NonManifoldEdges, _ = strconv.Atoi(m[1])
	}
	if m := bobInspectB.FindStringSubmatch(trimmed); m != nil {
		report.BoundaryEdges, _ = strconv.Atoi(m[1])
	}
	if m := bobInspectGenus.FindStringSubmatch(trimmed); m != nil {
		report.Genus, _ = strconv.Atoi(m[1])
	}
	if m := bobInspectVol.FindStringSubmatch(trimmed); m != nil {
		report.Volume, _ = strconv.ParseFloat(m[1], 64)
	}
	if m := bobInspectBBox.FindStringSubmatch(trimmed); m != nil {
		report.BBox = m[1]
	}
	return report
}

func extractBobJSON(stdout []byte) string {
	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) == 0 {
		return ""
	}
	if trimmed[0] == '{' {
		return string(trimmed)
	}
	lines := bytes.Split(trimmed, []byte{'\n'})
	for idx := len(lines) - 1; idx >= 0; idx-- {
		line := bytes.TrimSpace(lines[idx])
		if len(line) > 0 && line[0] == '{' {
			return string(line)
		}
	}
	return ""
}

func runBob(ctx context.Context, root, workdir string, stdin io.Reader, args []string) ([]byte, []byte, error) {
	select {
	case bobRun <- struct{}{}:
		defer func() { <-bobRun }()
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}

	if override := strings.TrimSpace(os.Getenv("FREEFOLIO_BOB_BIN")); override != "" {
		cmd := exec.CommandContext(ctx, override, args...)
		if workdir != "" {
			cmd.Dir = workdir
		}
		return execBobCommand(cmd, stdin)
	}

	pkg, ok := BobRuntime()
	if !ok {
		return nil, nil, errors.New("bob is not supported on this platform")
	}
	pkg = ActiveResource(root, pkg)
	binFile, err := verified(root, pkg)
	if err != nil {
		return nil, nil, err
	}
	binPath := filepath.Join(root, pkg.File)

	switch runtime.GOOS {
	case "linux":
		defer binFile.Close()
		exeDir, err := os.MkdirTemp("", "freefolio-bob-bin-*")
		if err != nil {
			return nil, nil, err
		}
		defer os.RemoveAll(exeDir)
		exePath := filepath.Join(exeDir, "bob")
		if err := copyExecutable(binFile, exePath); err != nil {
			return nil, nil, err
		}
		cmd := exec.CommandContext(ctx, exePath, args...)
		if workdir != "" {
			cmd.Dir = workdir
		}
		return execBobCommand(cmd, stdin)

	case "windows":
		binFile.Close()
		return runBobWindows(ctx, binPath, workdir, pkg.SHA, stdin, args)

	case "darwin":
		binFile.Close()
		return runBobDocker(ctx, binPath, workdir, stdin, args)

	default:
		binFile.Close()
		return nil, nil, errors.New("bob is not supported on this platform")
	}
}

func runBobWindows(ctx context.Context, binPath, workdir, digest string, stdin io.Reader, args []string) ([]byte, []byte, error) {
	if wslPath, err := exec.LookPath("wsl.exe"); err == nil {
		// Copy the verified ELF binary once into WSL's Linux /tmp keyed by its
		// digest so repeated eval calls execute in milliseconds without DrvFs
		// permission or performance penalties.
		wslScript := "set -e\n" +
			"src=$(wslpath -u -- \"$1\")\n" +
			"wd=\"$2\"\n" +
			"shift 2\n" +
			"dst=\"/tmp/freefolio-bob-" + digest + "\"\n" +
			"if [ ! -x \"$dst\" ]; then\n" +
			"  tmp=\"$dst.$$\"\n" +
			"  cp \"$src\" \"$tmp\"\n" +
			"  chmod 0700 \"$tmp\"\n" +
			"  mv -n \"$tmp\" \"$dst\" 2>/dev/null || rm -f \"$tmp\"\n" +
			"fi\n" +
			"if [ -n \"$wd\" ]; then\n" +
			"  cd \"$(wslpath -u -- \"$wd\")\"\n" +
			"fi\n" +
			"exec \"$dst\" \"$@\""
		cmdArgs := make([]string, 0, len(args)+6)
		cmdArgs = append(cmdArgs, "-e", "sh", "-c", wslScript, "bob", binPath, workdir)
		cmdArgs = append(cmdArgs, args...)
		cmd := exec.CommandContext(ctx, wslPath, cmdArgs...)
		stdout, stderr, runErr := execBobCommand(cmd, stdin)
		if runErr == nil || ctx.Err() != nil {
			return stdout, stderr, runErr
		}
		if extractBobJSON(stdout) != "" {
			return stdout, stderr, runErr
		}
		if dockerPath := findDockerBinary(); dockerPath != "" {
			if script, ok := stdin.(*strings.Reader); ok {
				if _, err := script.Seek(0, io.SeekStart); err != nil {
					return nil, nil, err
				}
			}
			return runBobDockerAt(ctx, dockerPath, binPath, workdir, stdin, args)
		}
		return stdout, stderr, fmt.Errorf("WSL 运行 Bob 失败（请确认已安装 Linux 发行版，如 wsl --install -d Ubuntu，或安装 Docker）：%w", bobExecError(runErr, stderr, stdout))
	}
	if dockerPath := findDockerBinary(); dockerPath != "" {
		return runBobDockerAt(ctx, dockerPath, binPath, workdir, stdin, args)
	}
	return nil, nil, errors.New("Windows 运行 Bob 需要 WSL（wsl --install -d Ubuntu）或 Docker Desktop")
}

func runBobDocker(ctx context.Context, binPath, workdir string, stdin io.Reader, args []string) ([]byte, []byte, error) {
	dockerPath := findDockerBinary()
	if dockerPath == "" {
		return nil, nil, errors.New("当前系统运行 Bob 需要 Docker（Docker Desktop、OrbStack 或 Colima）")
	}
	return runBobDockerAt(ctx, dockerPath, binPath, workdir, stdin, args)
}

func runBobDockerAt(ctx context.Context, dockerPath, binPath, workdir string, stdin io.Reader, args []string) ([]byte, []byte, error) {
	dockerArgs := []string{"run", "--rm", "-i", "--init"}
	if runtime.GOOS != "windows" {
		dockerArgs = append(dockerArgs, "-u", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()))
	}
	dockerArgs = append(dockerArgs, "-v", binPath+":/usr/local/bin/bob:ro")
	if workdir != "" {
		dockerArgs = append(dockerArgs, "-v", workdir+":/work", "-w", "/work")
	}
	if runtime.GOARCH == "arm64" {
		if err := ensureBobQEMUImage(ctx, dockerPath); err != nil {
			return nil, nil, err
		}
		dockerArgs = append(dockerArgs, "freefolio-bob-qemu", "qemu-x86_64", "/usr/local/bin/bob")
	} else {
		dockerArgs = append(dockerArgs, "--platform", "linux/amd64", "alpine:3", "/usr/local/bin/bob")
	}
	dockerArgs = append(dockerArgs, args...)
	cmd := exec.CommandContext(ctx, dockerPath, dockerArgs...)
	return execBobCommand(cmd, stdin)
}

func ensureBobQEMUImage(ctx context.Context, dockerPath string) error {
	inspect := exec.CommandContext(ctx, dockerPath, "image", "inspect", "freefolio-bob-qemu")
	hideConsole(inspect)
	if inspect.Run() == nil {
		return nil
	}
	build := exec.CommandContext(ctx, dockerPath, "build", "-q", "-t", "freefolio-bob-qemu", "-")
	hideConsole(build)
	build.Stdin = strings.NewReader("FROM alpine:3\nRUN apk add --no-cache qemu-x86_64\n")
	var stderr bytes.Buffer
	build.Stderr = &stderr
	if err := build.Run(); err != nil {
		return fmt.Errorf("准备 Bob QEMU 容器失败：%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func findDockerBinary() string {
	if p, err := exec.LookPath("docker"); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		return ""
	}
	home, _ := os.UserHomeDir()
	for _, dir := range []string{
		"/usr/local/bin",
		"/opt/homebrew/bin",
		filepath.Join(home, ".orbstack", "bin"),
		filepath.Join(home, ".docker", "bin"),
		"/Applications/Docker.app/Contents/Resources/bin",
	} {
		candidate := filepath.Join(dir, "docker")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func execBobCommand(cmd *exec.Cmd, stdin io.Reader) ([]byte, []byte, error) {
	hideConsole(cmd)
	cmd.Stdin = stdin
	var stdout, stderr limitedBuffer
	stdout.limit = bobMaxOutput
	stderr.limit = bobMaxOutput
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.buf.Bytes(), stderr.buf.Bytes(), err
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (lb *limitedBuffer) Write(p []byte) (int, error) {
	remain := lb.limit - lb.buf.Len()
	if remain > 0 {
		if len(p) > remain {
			lb.buf.Write(p[:remain])
		} else {
			lb.buf.Write(p)
		}
	}
	return len(p), nil
}

func bobExecError(err error, stderr, stdout []byte) error {
	msg := strings.TrimSpace(string(stderr))
	if msg == "" {
		msg = strings.TrimSpace(string(stdout))
	}
	if len(msg) > 600 {
		msg = msg[:600] + "…"
	}
	if msg != "" {
		return fmt.Errorf("Bob: %s", msg)
	}
	return fmt.Errorf("Bob: %w", err)
}

func readLimitedNamed(name string, limit int64, label string) ([]byte, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = fmt.Errorf("%s exceeds %d MiB", label, limit>>20)
	}
	return data, err
}
