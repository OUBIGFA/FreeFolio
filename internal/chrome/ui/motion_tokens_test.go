package ui

import (
	"testing"
	"time"
)

func TestReducedMotionOnlyKeepsFade(t *testing.T) {
	target := float32(0)
	var feedback, fade float32
	tt := NewTesterWith(func(c *Context) {
		feedback = Box(c.Key("feedback")).AnimateTo("level", target, MotionFeedback)
		fade = Box(c.Key("fade")).AnimateTo("level", target, MotionFade)
	}, 80, 40, TesterOptions{ReduceMotion: true})
	defer tt.Close()
	tt.Frame()
	target = 1
	tt.Frame()
	if feedback != 1 {
		t.Fatalf("state feedback kept moving under reduced motion: %g", feedback)
	}
	tt.Advance(50 * time.Millisecond)
	if fade <= 0 || fade >= 1 {
		t.Fatalf("fade did not retain a short opacity transition: %g", fade)
	}
	tt.Advance(MotionFadeDuration)
	if fade != 1 {
		t.Fatalf("fade did not settle: %g", fade)
	}
}
