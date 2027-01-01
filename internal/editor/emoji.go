package editor

import (
	"runtime"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

// emojiFamily is the system's color emoji font.
func emojiFamily() string {
	switch runtime.GOOS {
	case "windows":
		return "Segoe UI Emoji"
	case "darwin":
		return "Apple Color Emoji"
	}
	return "Noto Color Emoji"
}

func colorKeycaps(spans []ui.Span) []ui.Span { return ui.ColorKeycaps(spans) }
