package editor

import (
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// The card footer stays compact; this reader preserves the complete server
// response and supports selection, keyboard copying and a one-click copy.
func (b *Board) aiErrorDialog(c *ui.Context, o BoardOptions) {
	s := b.aiState()
	if !s.errorOpen {
		return
	}
	floatingDialog(c, "ai-error-dialog", &s.errorOpen, &s.errorPopup, o.Theme.Background.Alpha(.65), func(backdrop, panel ui.Element, drag func(string, func())) {
		w, h := c.Size()
		panel.Width(min(760, max(240, w-48))).MaxHeight(max(160, h-48)).Padding(24).Gap(20).Radius(16).
			Background(o.Theme.Surface).Border(1, o.Theme.Border).Label(i18n.T("完整错误"))
		ui.Row(c.Key("ai-error-header")).Gap(12).AlignItems(ui.Center).Children(func() {
			drag("ai-error-drag", func() {
				ui.Text(c, s.errorTitle).FontSize(16).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
			})
			if floatingPinButton(c, "ai-error-pin", s.errorPopup.pinned).Clicked() {
				s.errorPopup.pinned = !s.errorPopup.pinned
			}
			if floatingCloseButton(c, "ai-error-x").Clicked() {
				s.errorOpen = false
			}
		})
		text := ui.TextArea(c.Key("ai-error-text"), &s.errorText).ReadOnly(true).WidthPercent(100).Height(min(460, max(80, h-180))).Label(i18n.T("完整错误内容"))
		if s.errorFocus {
			text.Focus().SetTextSelection(0, 0)
			s.errorFocus = false
		}
		ui.Row(c).Gap(12).Children(func() {
			if s.errorNodeID != "" && !b.ReadOnly {
				if e := b.Scene.ElementByID(s.errorNodeID); e != nil {
					if n := b.aiNode(e); n != nil && n.Checkpoint.HasProgress() {
						if chrome.PrimaryButton(c.Key("resume-error-node"), i18n.T("继续生成")).Disabled(b.AINodeRunning(s.errorNodeID)).Clicked() {
							id := s.errorNodeID
							s.errorOpen = false
							b.ResumeAI(id, o)
						}
					}
				}
				if chrome.Button(c.Key("retry-error-node"), i18n.T("重试节点")).Disabled(b.AINodeRunning(s.errorNodeID)).Clicked() {
					id := s.errorNodeID
					s.errorOpen = false
					b.RunAI([]string{id}, false, true, o)
				}
			}
			if chrome.Button(c.Key("copy-error"), i18n.T("复制完整错误")).Clicked() {
				b.services.WriteClipboard(s.errorText)
			}
			if chrome.Button(c.Key("close-error"), i18n.T("关闭")).Clicked() {
				s.errorOpen = false
			}
		})
	})
}
