package ui

import "time"

// Reduced motion settles every spatial and selection change immediately.
// Only a short fade may continue. Durations exclude hover and reading delays.
const (
	MotionFeedbackDuration = 120 * time.Millisecond
	MotionFadeDuration     = 150 * time.Millisecond
	MotionControlDuration  = 180 * time.Millisecond
	MotionLayoutDuration   = 220 * time.Millisecond
	MotionSidebarDuration  = 240 * time.Millisecond
	MotionJumpDuration     = 320 * time.Millisecond
)

var (
	MotionFeedback = Animation{Duration: MotionFeedbackDuration, Ease: EaseOut}
	MotionFade     = Animation{Duration: MotionFadeDuration, Ease: EaseOut, NonMotion: true}
	MotionControl  = Animation{Duration: MotionControlDuration, Ease: EaseOut}
	MotionLayout   = Animation{Duration: MotionLayoutDuration, Ease: CubicBezier(0.20, 0.90, 0.25, 1.00)}
	MotionSidebar  = Animation{Duration: MotionSidebarDuration, Ease: CubicBezier(0.32, 0.72, 0.00, 1.00)}
	MotionEnter    = Animation{Duration: MotionLayoutDuration, Ease: CubicBezier(0.16, 1.00, 0.30, 1.00)}
	MotionExit     = Animation{Duration: MotionFadeDuration, Ease: CubicBezier(0.40, 0.00, 1.00, 1.00)}
)
