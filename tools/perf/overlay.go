package main

import (
	"encoding/json"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/FreeFolio/tools/internal/toolutil"
)

func overlayCommand(destination string) error {
	root, err := toolutil.Root()
	if err != nil {
		return err
	}
	dir, err := prepareOverlay(root, destination)
	if err != nil {
		return err
	}
	fmt.Println(filepath.Join(dir, "overlay.json"))
	fmt.Println(filepath.Join(dir, "bench.mod"))
	return nil
}
func prepareOverlay(root, destination string) (string, error) {
	out, err := filepath.Abs(destination)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return "", err
	}
	raw, err := toolutil.Output(root, nil, "go", "list", "-m", "-json", "github.com/egoist/mygo")
	if err != nil {
		return "", err
	}
	var module struct{ Version, Dir string }
	if err := json.Unmarshal([]byte(raw), &module); err != nil {
		return "", err
	}
	if module.Version != "v1.0.0-beta.20.0.20270101032317-3892a0ef1175" {
		return "", fmt.Errorf("review the timing adapter for MyGo %s", module.Version)
	}
	moduleCopy := filepath.Join(out, "mygo")
	if _, err := os.Stat(moduleCopy); os.IsNotExist(err) {
		if err := toolutil.CopyTree(module.Dir, moduleCopy); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	modfile := filepath.Join(out, "bench.mod")
	if err := toolutil.CopyFile(filepath.Join(root, "go.mod"), modfile); err != nil {
		return "", err
	}
	if err := toolutil.CopyFile(filepath.Join(root, "go.sum"), filepath.Join(out, "bench.sum")); err != nil {
		return "", err
	}
	if _, err := toolutil.Output(root, nil, "go", "mod", "edit", "-modfile", modfile, "-replace", "github.com/egoist/mygo="+moduleCopy); err != nil {
		return "", err
	}
	source := filepath.Join(moduleCopy, "ui/tester.go")
	data, err := os.ReadFile(source)
	if err != nil {
		return "", err
	}
	patched, err := patchHeadless(string(data))
	if err != nil {
		return "", err
	}
	target := filepath.Join(out, "tester.go")
	if err := os.WriteFile(target, patched, 0o644); err != nil {
		return "", err
	}
	err = toolutil.WriteJSON(filepath.Join(out, "overlay.json"), map[string]any{"Replace": map[string]string{source: target}})
	return out, err
}
func patchHeadless(source string) ([]byte, error) {
	// Tester in MyGo 1.x records a scene and rasterizes only on Image.
	for _, anchor := range []string{"func (t *Tester) frameAt(", "func (t *Tester) Image(", "func (t *Tester) SetScale("} {
		if strings.Count(source, anchor) != 1 {
			return nil, fmt.Errorf("unexpected MyGo tester anchor %q", anchor)
		}
	}
	return format.Source([]byte(source + "\n" + timingMethods))
}

// The adapter exists only in a temporary module copy, never in production builds.
const timingMethods = `// PerfPrepare fixes the scale for repeatable measurements.
func (t *Tester) PerfPrepare() {t.SetScale(2)}
// PerfOperation dispatches one event and constructs exactly one CPU scene.
// GPU submission, rasterization and display latency are outside both timers.
func (t *Tester) PerfOperation(action string) (step, frame time.Duration) {
    t.now = t.now.Add(10 * time.Millisecond)
    t.h.clock = t.now
    event := platform.SurfaceEvent{}
    switch action {
    case "type":
        event = platform.SurfaceEvent{Kind: platform.TextInput, Text: "x"}
    case "backspace":
        event = platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.Key(KeyBackspace)}
    case "scroll":
        event = platform.SurfaceEvent{Kind: platform.PointerScroll, X: 900, Y: 500, DY: 40, Precise: true}
    default:
        panic("unknown performance operation")
    }
    start := time.Now()
    t.e.event(event)
    step = time.Since(start)
    frame = t.PerfFrame()
    return
}

// PerfPointer measures one split-divider event and one CPU scene.
func (t *Tester) PerfPointer(action string, x,y float32) (step,frame time.Duration) {
    t.now=t.now.Add(16*time.Millisecond)
    t.h.clock = t.now
    ev:=platform.SurfaceEvent{X:float64(x),Y:float64(y)}
    switch action {
    case "press": ev.Kind=platform.PointerDown;ev.Clicks=1
    case "move": ev.Kind=platform.PointerMove
    case "release": ev.Kind=platform.PointerUp
    default: panic("unknown pointer operation")
    }
    start:=time.Now()
    t.pev(ev)
    step=time.Since(start)
    frame=t.PerfFrame()
    return
}

// PerfFrame constructs one frame without the Tester's multi-frame settling.
func (t *Tester) PerfFrame() time.Duration {
    start := time.Now()
    t.frameAt(t.now)
    return time.Since(start)
}

// PerfSnapshot rasterizes the last scene outside the timing region.
func (t *Tester) PerfSnapshot() *image.RGBA { return t.Image() }
`
