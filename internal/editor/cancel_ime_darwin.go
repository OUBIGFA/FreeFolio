//go:build darwin && !ios

package editor

import "github.com/ebitengine/purego/objc"

// The focused text client stays active when the editor cancels preedit, so
// MyGo's client-change path does not dismiss the macOS candidate panel.
func dismissCanceledIME() {
	thread := objc.GetClass("NSThread")
	input := objc.GetClass("NSTextInputContext")
	if thread == 0 || input == 0 || objc.ID(thread).Send(objc.RegisterName("isMainThread")) == 0 {
		return
	}
	ctx := objc.ID(input).Send(objc.RegisterName("currentInputContext"))
	if ctx != 0 {
		ctx.Send(objc.RegisterName("discardMarkedText"))
		ctx.Send(objc.RegisterName("deactivate"))
		ctx.Send(objc.RegisterName("activate"))
	}
}
