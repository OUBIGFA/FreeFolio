package app

import (
	"bytes"
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func TestMinimalistSpinnerGeometry(t *testing.T) {
	t.Run("RingResize", func(t *testing.T) {
		early := ringResizeArc(0.05)
		mid := ringResizeArc(0.7125) // 47.5% of 1.5s cycle: peak sweep
		late := ringResizeArc(1.45)  // 96.6%: contracted back near cap
		if mid.sweepAngle <= early.sweepAngle || mid.sweepAngle <= late.sweepAngle {
			t.Fatalf("ring resize arc did not expand and contract: early=%+v mid=%+v late=%+v", early, mid, late)
		}
		if mid.sweepAngle < 3.5 || mid.sweepAngle > 5.0 {
			t.Fatalf("peak ring sweep out of expected range: %v", mid.sweepAngle)
		}
	})

	t.Run("BarsScaleFade", func(t *testing.T) {
		const size = 16.0
		bars := barsScaleFadeBars(size, 0.1)
		for i, b := range bars {
			if b.x < 0 || b.x+b.w > size || b.y < 0 || b.y+b.h > size {
				t.Fatalf("bar[%d] out of bounds: %+v", i, b)
			}
			if b.alpha < 0.2 || b.alpha > 1.0 {
				t.Fatalf("bar[%d] alpha out of range: %v", i, b.alpha)
			}
		}
		// Staggered phase keeps adjacent bars distinct.
		if math.Abs(bars[0].h-bars[1].h) < 0.1 && math.Abs(bars[1].h-bars[2].h) < 0.1 {
			t.Fatalf("bars collapsed to identical heights: %+v", bars)
		}
	})

	t.Run("ThreeDotsFade", func(t *testing.T) {
		const size = 16.0
		dots := threeDotsFadeDots(size, 0.1)
		for i, d := range dots {
			if math.Abs(d.cy-size/2) > 1e-6 {
				t.Fatalf("dot[%d].cy shifted vertically: %v", i, d.cy)
			}
			if d.alpha < 0.2 || d.alpha > 1.0 {
				t.Fatalf("dot[%d] alpha out of range: %v", i, d.alpha)
			}
		}
		if math.Abs(dots[0].alpha-dots[1].alpha) < 0.05 && math.Abs(dots[1].alpha-dots[2].alpha) < 0.05 {
			t.Fatalf("dots collapsed to identical opacity: %+v", dots)
		}
	})
}

func TestQALoaderClickCycleCrossfadeAndReducedMotion(t *testing.T) {
	var s qaLoaderState
	hidden, clipped := false, false
	builds := 0
	desired := loaderRingResize
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		c.Root().Background(white)
		ui.Column(c).Fill().Clip().Padding(40).Children(func() {
			if clipped {
				ui.Box(c).Height(400).Shrink(0)
			}
			qaLoader(c, &s, desired).Hidden(hidden)
		})
	}, 200, 200)

	label := "切换思考动效"
	r, ok := tt.Find(label)
	if !ok || r.W != qaLoaderBoxW || r.H != qaLoaderBoxH {
		t.Fatalf("loader box must be %d×%d: %+v", qaLoaderBoxW, qaLoaderBoxH, r)
	}
	if s.style != loaderRingResize {
		t.Fatalf("initial style = %v, want loaderRingResize", s.style)
	}

	// Clicking cycles to Bars Scale Fade and starts a smooth crossfade.
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if s.style != loaderBarsFade || !s.morphing || s.prevStyle != loaderRingResize {
		t.Fatalf("click did not crossfade to Bars Scale Fade: %+v", s)
	}
	tt.Advance(qaLoaderMorphDur + 20*time.Millisecond)
	if s.morphing {
		t.Fatal("crossfade did not finish")
	}

	// Keyboard activation cycles to 3 Dots Fade.
	tt.Key(0, ui.KeyEnter)
	if s.style != loaderDotsFade {
		t.Fatalf("Enter did not advance style to 3 Dots Fade: %v", s.style)
	}

	// Reduced motion rests on a deterministic frame without scheduling animation.
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	before := bytes.Clone(tt.Image().Pix)
	built := builds
	for range 10 {
		tt.Advance(time.Second / 60)
	}
	if !bytes.Equal(before, tt.Image().Pix) || tt.FramePending() || builds != built {
		t.Fatal("reduced-motion loader did not rest")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if s.style != loaderRingResize || tt.FramePending() {
		t.Fatalf("reduced-motion click failed: style=%v pending=%v", s.style, tt.FramePending())
	}

	// Live animation repaints without rebuilding the UI tree.
	tt.SetPreferences(ui.Preferences{})
	tt.Advance(time.Second / 60)
	built = builds
	for range 10 {
		tt.Advance(time.Second / 60)
	}
	if builds != built || !tt.FramePending() {
		t.Fatal("animation must repaint without rebuilding the view")
	}

	// Hidden or clipped offscreen stops requesting frames.
	for _, kind := range []string{"hidden", "clipped"} {
		hidden, clipped = kind == "hidden", kind == "clipped"
		tt.Frame()
		if tt.FramePending() {
			t.Fatalf("%s loader kept requesting frames", kind)
		}
	}
}

func TestQALoaderFollowsWaitingTurnAndVariesByPhase(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	tt.Key(ui.Cmd, ui.KeyJ)
	tt.Advance(slide)
	s := a.qa.qaSession(a.state.ActiveSpace().ID)
	turn := &qaTurn{question: "查找空间里的任务", running: true}
	s.turns = append(s.turns, turn)
	stopped := false
	s.cancel = func() { stopped = true }
	tt.Frame()
	if !turn.loader.initialized || !tt.HasText("正在查找") || !tt.HasText("停止") {
		t.Fatal("waiting loader missing")
	}
	if turn.loader.style != loaderRingResize {
		t.Fatalf("initial waiting style = %v, want loaderRingResize", turn.loader.style)
	}

	// Auto-cycles across the 3 svg-spinners styles during a long wait.
	tt.Advance(qaLoaderCyclePeriod + 50*time.Millisecond)
	tt.Frame()
	if turn.loader.style != loaderBarsFade {
		t.Fatalf("auto-cycle after period = %v, want loaderBarsFade", turn.loader.style)
	}

	// Thinking phase shifts to 3 Dots Fade.
	turn.apply(agent.Event{Kind: agent.ReasoningDelta, Text: "reasoning"})
	tt.Frame()
	if !tt.HasText("思考中") || turn.loader.style != loaderDotsFade {
		t.Fatalf("reasoning status/loader unexpected: style=%v", turn.loader.style)
	}

	// Streaming answer replaces waiting status card.
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: "正在整理结果"})
	tt.Frame()
	qaAdvance(tt, 700*time.Millisecond)
	if tt.HasText("思考中") || !tt.HasText("正在整理结果") {
		t.Fatal("streaming did not replace status")
	}

	// Tool call round restores waiting status with phase-matched loader.
	turn.apply(agent.Event{Kind: agent.StepDone, Message: agent.Message{Calls: []agent.ToolCall{{Name: agent.ToolRead}}}})
	turn.apply(agent.Event{Kind: agent.ToolStart, Call: agent.ToolCall{ID: "r1", Name: agent.ToolRead, Args: `{"path":"Welcome.md"}`}})
	tt.Frame()
	if !tt.HasText("正在阅读 Welcome") || turn.loader.style != loaderBarsFade {
		t.Fatalf("tool round loader unexpected: style=%v texts=%q", turn.loader.style, tt.Texts())
	}

	if err := tt.Click("停止"); err != nil || !stopped {
		t.Fatal("stop did not cancel")
	}
	a.qa.finishQA(s, turn, nil, context.Canceled)
	tt.Frame()
	if tt.HasText("正在查找") || !tt.HasText("已停止") {
		t.Fatal("stopped turn retained its loader")
	}
}

func TestQALoaderStylesSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect svg-spinners styles")
	styles := []struct {
		name  string
		style qaLoaderStyle
	}{
		{"Ring Resize", loaderRingResize},
		{"Bars Scale Fade", loaderBarsFade},
		{"3 Dots Fade", loaderDotsFade},
	}
	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		t.Run(mode, func(t *testing.T) {
			tt := ui.NewTester(func(c *ui.Context) {
				th := c.Theme()
				c.Root().Background(th.Background)
				ui.Column(c).Padding(16).Gap(12).Children(func() {
					for i, item := range styles {
						ui.Row(c.Key(i)).Gap(12).Padding(8, 12).Radius(8).AlignItems(ui.Center).
							Background(th.Surface).Border(1, th.Border).Children(func() {
							var st qaLoaderState
							qaLoader(c, &st, item.style)
							ui.Text(c, item.name+" · 正在查找…").FontSize(12.5).FontWeight(500).TextColor(th.Text.Alpha(0.85))
						})
					}
				})
			}, 340, 210)
			tt.SetDark(dark)
			tt.SetScale(2)
			tt.Frame()
			savePNG(t, filepath.Join(dir, "qa-loaders-"+mode+".png"), tt)
		})
	}
}
