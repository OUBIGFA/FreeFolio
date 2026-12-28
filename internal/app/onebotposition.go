package app

import "github.com/OUBIGFA/FreeFolio/internal/i18n"

const oneBotClosed = -1

const (
	oneBotLeft = iota
	oneBotRight
	oneBotTop
	oneBotBottom
)

func oneBotPositionLabels() []string {
	return []string{i18n.T("左侧"), i18n.T("右侧"), i18n.T("上"), i18n.T("下")}
}

func (ob *qaState) oneBotPosition() int {
	switch ob.host.preferences().OneBotPosition {
	case "left":
		return oneBotLeft
	case "top":
		return oneBotTop
	case "bottom":
		return oneBotBottom
	case "right":
		return oneBotRight
	default:
		if ob.host.preferences().OneBotLeft {
			return oneBotLeft
		}
		return oneBotRight
	}
}

func (ob *qaState) oneBotHorizontal() bool {
	position := ob.oneBotPosition()
	return position == oneBotTop || position == oneBotBottom
}

func (ob *qaState) setOneBotPosition(position int) {
	if position < oneBotLeft || position > oneBotBottom {
		return
	}
	p := ob.host.preferences()
	value := []string{"left", "right", "top", "bottom"}[position]
	if p.OneBotPosition == value && p.OneBotLeft == (position == oneBotLeft) {
		return
	}
	p.OneBotPosition = value
	// Keep the legacy field synchronized for older code and preference files.
	p.OneBotLeft = position == oneBotLeft
	ob.host.savePrefs()
}

func (ob *qaState) setOneBotLeft(left bool) {
	position := oneBotRight
	if left {
		position = oneBotLeft
	}
	ob.setOneBotPosition(position)
}
