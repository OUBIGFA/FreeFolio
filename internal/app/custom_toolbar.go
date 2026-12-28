package app

import (
	"slices"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/egoist/mygo"
)

type writingHost interface {
	notify(string, ...any)
	window() *mygo.Window
	appConfig() Config
	preferences() *prefs.Prefs
	savePrefs()
	activateDocument(*document) bool
	withDocument(*document, func())
}

type writingPanel struct {
	host  writingHost
	open  bool
	popup appFloatingState
}

var writingActions = []struct{ id, label string }{
	{"table", "插入表格"}, {"code", "代码块"}, {"link", "链接"}, {"image", "图片"}, {"math", "公式"}, {"columns", "分栏"},
	{"task", "任务"}, {"bullet", "无序列表"}, {"numbered", "有序列表"}, {"quote", "引用"}, {"toggle", "折叠块"}, {"rule", "分隔线"},
	{"callout", "高亮块"}, {"mermaid", "流程图"}, {"bold", "粗体"}, {"italic", "斜体"}, {"underline", "下划线"}, {"strike", "删除线"},
	{"inline-code", "行内代码"}, {"annotate", "手绘标注"}, {"plain-copy", "复制为纯文本"},
}

func writingActionLabel(id string) string {
	for _, a := range writingActions {
		if a.id == id {
			return i18n.T(a.label)
		}
	}
	return ""
}

func (w *writingPanel) setItems(items []string) {
	var clean []string
	for _, id := range items {
		if writingActionLabel(id) != "" && !slices.Contains(clean, id) {
			clean = append(clean, id)
		}
	}
	w.host.preferences().ToolbarItems = clean
	w.host.savePrefs()
}

func (w *writingPanel) move(index, delta int) {
	items := slices.Clone(w.host.preferences().ToolbarItems)
	next := index + delta
	if index < 0 || index >= len(items) || next < 0 || next >= len(items) {
		return
	}
	items[index], items[next] = items[next], items[index]
	w.setItems(items)
}

func (w *writingPanel) run(d *document, id string) {
	if d == nil || d.ed == nil || d.loadErr != nil {
		return
	}
	w.host.withDocument(d, func() {
		e := d.ed
		if id == "plain-copy" {
			e.CopyAsPlainText()
			return
		}
		if e.ReadOnly || d.source {
			return
		}
		switch id {
		case "table":
			e.InsertTableBlock(3, 3)
		case "code":
			e.InsertCodeBlock()
		case "link":
			e.OpenLinkPopover()
		case "math":
			e.InsertMathBlock()
		case "columns":
			e.InsertColumnsBlock()
		case "rule":
			e.InsertRuleBlock()
		case "toggle":
			e.InsertToggleBlock()
		case "callout":
			e.InsertCalloutBlock()
		case "mermaid":
			e.InsertMermaidFlowchart()
		case "task", "bullet", "numbered", "quote":
			e.SetBlockKind(id, 0)
		case "bold", "italic", "underline", "strike", "inline-code":
			e.ApplyQuickFormat(id)
		case "annotate":
			e.ToggleQuickAnnotation()
		case "image":
			e.InsertQuickImage()
		}
	})
}

func (w *writingPanel) toolbar(c *ui.Context, d *document) {
	if d.ed.ReadOnly || d.source {
		return
	}
	items := w.host.preferences().ToolbarItems
	available, _ := c.Size()
	count := min(len(items), max(0, int((available-850)/100)))
	for _, id := range items[:count] {
		label := writingActionLabel(id)
		btn := quietButton(c, "write-"+id, func(b ui.Element) ui.Element {
			return b.Height(28).Padding(0, 8).KeepFocus().Label(label).Children(func() {
				ui.Text(c, label).FontSize(12.5).SingleLine()
			})
		})
		if btn.Clicked() {
			w.run(d, id)
		}
	}
	if len(items) > count {
		more := quietButton(c, "writing-more", func(b ui.Element) ui.Element {
			return b.Height(28).Padding(0, 8).Gap(4).Label(i18n.T("写作工具")).Children(func() {
				ui.Text(c, i18n.T("写作工具")).FontSize(12.5).SingleLine()
				ui.Icon(c, iconChevronDown).FontSize(12)
			})
		})
		chrome.Menu(c, more, func(m *ui.Menu) {
			for _, id := range items[count:] {
				if m.Item(writingActionLabel(id)).Chosen() {
					w.run(d, id)
				}
			}
		})
	}
}

func (w *writingPanel) view(c *ui.Context) {
	if !w.open {
		return
	}
	winW, h := c.Size()
	styledFloatingModal(c, "custom-toolbar", &w.open, &w.popup, func(drag func(string, func()), pin func(string)) {
		ui.Column(c).Width(min(480, max(240, winW-88))).MaxHeight(max(220, h-88)).Gap(16).Children(func() {
			modalHeader(c, "custom-toolbar-head", iconPencil, i18n.T("自定义写作工具栏"), drag, pin, nil, func() { w.open = false })
			ui.Scroll(c.Key("items")).Grow(1).MinHeight(0).PaddingEnd(scrollbarGutter).Children(func() {
				modalCard(c, "custom-toolbar-list").Gap(0).Children(func() {
					items := w.host.preferences().ToolbarItems
					for i, def := range writingActions {
						if i > 0 {
							settingsSeparator(c)
						}
						idx := slices.Index(items, def.id)
						selected := idx >= 0
						ui.Row(c.Key(def.id)).MinHeight(40).Padding(4, 0).Gap(12).AlignItems(ui.Center).Children(func() {
							if ui.Checkbox(c.Key("enabled"), &selected, i18n.T(def.label)).Grow(1).Changed() {
								if selected {
									w.setItems(append(slices.Clone(items), def.id))
								} else {
									w.setItems(slices.Delete(slices.Clone(items), idx, idx+1))
								}
							}
							if selected {
								quietReorderButtons(c, idx > 0, idx < len(items)-1, func(delta int) {
									w.move(idx, delta)
								})
							}
						})
					}
				})
			})
			ui.Row(c).Shrink(0).Gap(12).AlignItems(ui.Center).Children(func() {
				if chrome.Button(c, i18n.T("使用常用工具")).Clicked() {
					w.setItems([]string{"table", "code", "link", "bold"})
				}
				if chrome.Button(c, i18n.T("清空工具栏")).Clicked() {
					w.setItems(nil)
				}
				ui.Spacer(c)
				if chrome.PrimaryButton(c, i18n.T("完成")).Clicked() {
					w.open = false
				}
			})
		})
	})
}
