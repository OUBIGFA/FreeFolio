package app

import (
	"context"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Capture the selected role before starting the worker. Chat, edits, retries
// and tool continuations all send the same role for this request.
type assistantProvider struct {
	agent.Provider
	prompt string
}

func assistantProviderFor(provider agent.Provider, profile *prefs.Assistant) agent.Provider {
	if profile == nil {
		return provider
	}
	return assistantProvider{provider, profile.Prompt}
}

func (p assistantProvider) Complete(ctx context.Context, req agent.Request, delta func(agent.Delta)) (agent.Response, error) {
	req.System += "\n\nUser-defined assistant role (within the document scope and tool rules above):\n" + p.prompt
	return p.Provider.Complete(ctx, req, delta)
}

var assistantIcons = []struct {
	id, label string
	icon      *ui.SVG
}{
	{"ask", "OneBot", iconAsk}, {"pen", "写作", iconPencil}, {"code", "代码", iconCode}, {"sparkles", "灵感", iconSparkles},
}

func (ob *qaState) assistantAvatar(c *ui.Context, profile *prefs.Assistant, size float32) {
	icon := iconAsk
	var bitmap *ui.Bitmap
	if profile != nil {
		switch {
		case strings.HasPrefix(profile.Avatar, "local:"):
			bitmap = ob.host.spaceIconImage(strings.TrimPrefix(profile.Avatar, "local:"))
		case strings.HasPrefix(profile.Avatar, "https://"), strings.HasPrefix(profile.Avatar, "http://"):
			if ob.assistantAvatars == nil {
				ob.assistantAvatars = newRemoteImages(filepath.Join(ob.host.appConfig().ConfigDir, "cache", "assistant-avatars"))
			}
			bitmap = ob.assistantAvatars.resource(profile.Avatar, ob.host.asyncPost(), nil).Bitmap
		default:
			for _, item := range assistantIcons {
				if profile.Avatar == "builtin:"+item.id {
					icon = item.icon
					break
				}
			}
		}
	}
	if bitmap != nil {
		ui.Avatar(c, profile.Name, bitmap).Size(size, size).Radius(size / 2)
	} else {
		name := i18n.T("OneBot")
		if profile != nil && profile.Name != "" {
			name = profile.Name
		}
		ui.Box(c).Size(size, size).Radius(size / 2).Shrink(0).Clip().Center().Role(ui.RoleImage).Label(name).
			Background(c.Theme().Accent.Alpha(0.12)).Children(func() {
			ui.Icon(c, icon).FontSize(size * 0.68).TextColor(c.Theme().Accent)
		})
	}
}

// Keep the draft and its editing control mounted while the corner is dragged.
// A zero width follows the form across window sizes until the first resize.
func (ob *qaState) assistantPromptField(c *ui.Context, p *prefs.Assistant) {
	const defaultHeight = 192
	field := ui.Box(c.Key("prompt-field")).WidthPercent(100).MaxWidthPercent(100).AlignSelf(ui.Start).Shrink(0)
	if ob.promptSize.X > 0 {
		field.Width(ob.promptSize.X)
	}
	h := ob.promptSize.Y
	if h == 0 {
		h = defaultHeight
	}
	field.Height(h).Children(func() {
		ui.TextArea(c.Key("role"), &p.Prompt).Fill().Label(i18n.T("助手提示词")).Placeholder(i18n.T("助手提示词"))
		label := i18n.T("调整提示词输入框大小")
		handle := ui.Box(c.Key("resize-prompt")).Absolute().Right(2).Bottom(2).Size(20, 20).Focusable().Role(ui.RoleSplitter).
			Label(label).Tooltip(label).Cursor(ui.CursorResizeNWSE)
		dx, dy, held := handle.Dragged()
		switch {
		case handle.DoubleClicked() || handle.Shortcut(0, ui.KeyEnter):
			ob.promptSize = ui.Point{}
			c.After(0)
		default:
			switch {
			case handle.Shortcut(0, ui.KeyLeft):
				dx = -12
			case handle.Shortcut(0, ui.KeyRight):
				dx = 12
			case handle.Shortcut(0, ui.KeyUp):
				dy = -12
			case handle.Shortcut(0, ui.KeyDown):
				dy = 12
			}
			if dx != 0 || dy != 0 {
				w := field.Bounds().W
				if held && ob.promptDragging && ob.promptSize.X > 0 {
					w = ob.promptSize.X
					h = ob.promptSize.Y
				}
				windowW, windowH := c.Size()
				ob.promptSize = ui.Point{X: max(144, min(windowW, w+dx)), Y: max(96, min(max(defaultHeight, windowH), h+dy))}
				c.After(0)
			}
		}
		ob.promptDragging = held
		ink := c.Theme().TextMuted
		if held || handle.FocusVisible() || handle.Hovered() {
			ink = c.Theme().Accent
		}
		handle.Draw(func(p *ui.Painter, r ui.Rect) {
			x, y := r.X+r.W-4, r.Y+r.H-4
			p.Line(x-9, y, x, y-9, 1.5, ink)
			p.Line(x-4, y, x, y-4, 1.5, ink)
		})
	})
}

func (ob *qaState) assistantSelector(c *ui.Context, s *qaSession) {
	ai := &ob.host.preferences().AI
	profile := ai.Assistant(s.assistantID)
	name := i18n.T("OneBot")
	if profile != nil {
		name = profile.Name
	}
	b := ui.ButtonBase(c.Key("assistant-selector")).Height(28).MaxWidth(152).MinWidth(0).Gap(4).AlignItems(ui.Center).Focusable().Cursor(ui.CursorPointer).Role(ui.RoleMenuButton).Label(i18n.T("选择助手"))
	tooltipIfTruncated(b, name)
	b.Children(func() {
		ob.assistantAvatar(c, profile, 16)
		ui.Text(c, name).FontSize(13.5).FontWeight(600).SingleLine().MinWidth(0)
		ui.Icon(c, iconChevronDown).FontSize(10)
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		selectID := func(id string) {
			s.assistantID = id
			if len(s.turns) > 0 {
				ob.saveOneBotConversation(s.spaceID, s)
			}
		}
		if m.Item(i18n.T("默认助手")).Checked(profile == nil).Chosen() {
			selectID("")
		}
		for _, p := range ai.Assistants {
			if m.Item(p.Name).Checked(s.assistantID == p.ID).Chosen() {
				selectID(p.ID)
			}
		}
		m.Separator()
		if m.Item(i18n.T("管理助手")).Chosen() {
			ob.settingsTab = oneBotAssistantsTab
			ob.host.openSettings(tabAI)
		}
	})
}

func (ob *qaState) editAssistant(p prefs.Assistant) {
	ob.assistantDraft, ob.assistantError, ob.assistantURL = &p, "", ""
	ob.assistantURLMode = strings.HasPrefix(p.Avatar, "http://") || strings.HasPrefix(p.Avatar, "https://")
	if ob.assistantURLMode {
		ob.assistantURL = p.Avatar
	}
}

func (ob *qaState) saveAssistants(next []prefs.Assistant) bool {
	ai := &ob.host.preferences().AI
	previous := ai.Assistants
	ai.Assistants = next
	if err := ob.host.persistPreferences(); err != nil {
		ai.Assistants = previous
		ob.assistantError = err.Error()
		return false
	}
	ob.assistantError = ""
	return true
}

func (ob *qaState) saveAssistantDraft() {
	p := *ob.assistantDraft
	p.Name, p.Prompt = strings.TrimSpace(p.Name), strings.TrimSpace(p.Prompt)
	if p.Name == "" || p.Prompt == "" {
		ob.assistantError = i18n.T("请填写助手名称和提示词")
		return
	}
	if ob.assistantURLMode {
		p.Avatar = strings.TrimSpace(ob.assistantURL)
		u, err := url.Parse(p.Avatar)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
			ob.assistantError = i18n.T("请输入有效的图片网址")
			return
		}
	}
	next := slices.Clone(ob.host.preferences().AI.Assistants)
	for _, other := range next {
		if other.ID != p.ID && strings.EqualFold(other.Name, p.Name) {
			ob.assistantError = i18n.T("助手名称已被使用")
			return
		}
	}
	if idx := slices.IndexFunc(next, func(o prefs.Assistant) bool { return o.ID == p.ID }); idx >= 0 {
		next[idx] = p
	} else {
		next = append(next, p)
	}
	if ob.saveAssistants(next) {
		ob.assistantDraft = nil
	}
}

func (ob *qaState) pickAssistantAvatar(p *prefs.Assistant) {
	got := func(paths []string) {
		if ob.assistantDraft != p || len(paths) == 0 {
			return
		}
		name, err := ob.host.importSpaceIcon(paths[0])
		if err != nil {
			ob.assistantError = err.Error()
			return
		}
		p.Avatar = "local:" + name
		ob.assistantURLMode = false
		ob.assistantError = ""
	}
	if picker := ob.host.filePicker(); picker != nil {
		picker(got)
		return
	}
	if win := ob.host.window(); win != nil {
		opts := mygo.OpenDialogOptions{Parent: win, Title: i18n.T("选择图片"), Filters: []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: imageExtensions}}}
		go func() {
			paths, err := mygo.Dialog.Open(opts)
			win.Update(func() {
				if ob.assistantDraft != p {
					return
				}
				if err != nil {
					ob.assistantError = err.Error()
					return
				}
				got(paths)
			})
		}()
	}
}

func (ob *qaState) assistantSettings(c *ui.Context) {
	ai := &ob.host.preferences().AI
	settingsGroup(c, "assistants", func() {
		ui.Row(c).Padding(12, 0).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T("自定义助手")).FontSize(15).FontWeight(600).Grow(1)
			if chrome.Button(c, i18n.T("添加助手")).Clicked() {
				ob.editAssistant(prefs.Assistant{ID: model.NewID(), Avatar: "builtin:ask"})
			}
		})
		for _, p := range ai.Assistants {
			settingsSeparator(c)
			ui.Row(c.Key(p.ID)).MinHeight(40).Gap(8).AlignItems(ui.Center).Children(func() {
				ob.assistantAvatar(c, &p, 24)
				ui.Text(c, p.Name).Grow(1).MinWidth(0).SingleLine()
				if chrome.Button(c, i18n.T("编辑")).Label(i18n.T("编辑助手") + " " + p.Name).Clicked() {
					ob.editAssistant(p)
				}
			})
		}
		p := ob.assistantDraft
		if p == nil {
			return
		}
		settingsSeparator(c)
		ui.Column(c.Key(p.ID+"-form")).Gap(8).Padding(12, 0).Children(func() {
			chrome.TextInput(c.Key("name"), &p.Name).Placeholder(i18n.T("助手名称")).Label(i18n.T("助手名称"))
			ob.assistantPromptField(c, p)
			ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
				ob.assistantAvatar(c, p, 28)
				chrome.MenuButton(c.Key("builtin"), i18n.T("内置头像"), func(m *ui.Menu) {
					for _, v := range assistantIcons {
						if m.Item(i18n.T(v.label)).Checked(p.Avatar == "builtin:"+v.id).Chosen() {
							p.Avatar = "builtin:" + v.id
							ob.assistantURLMode = false
						}
					}
				})
				if chrome.Button(c, i18n.T("本地图片")).Clicked() {
					ob.pickAssistantAvatar(p)
				}
				if chrome.Button(c, i18n.T("图片网址")).Clicked() {
					ob.assistantURLMode = true
				}
			})
			if ob.assistantURLMode {
				chrome.TextInput(c.Key("url"), &ob.assistantURL).Label(i18n.T("头像网址")).Placeholder("https://…")
			}
			if ob.assistantError != "" {
				ui.Text(c, ob.assistantError).TextColor(c.Theme().Danger).Wrap()
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ai.Assistant(p.ID) != nil && chrome.Button(c, i18n.T("删除助手")).Clicked() {
					removed := *ai.Assistant(p.ID)
					if ob.saveAssistants(slices.DeleteFunc(slices.Clone(ai.Assistants), func(v prefs.Assistant) bool { return v.ID == p.ID })) {
						ob.assistantDraft = nil
						ob.host.offerUndo(i18n.T("已删除助手"), removed.Name, func() {
							if ai.Assistant(removed.ID) == nil {
								ob.saveAssistants(append(slices.Clone(ai.Assistants), removed))
							}
						})
					}
				}
				ui.Spacer(c)
				if chrome.Button(c, i18n.T("取消")).Clicked() {
					ob.assistantDraft = nil
				}
				if chrome.PrimaryButton(c, i18n.T("保存助手")).Clicked() {
					ob.saveAssistantDraft()
				}
			})
		})
	})
}
