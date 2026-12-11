package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/egoist/mygo/ui"
)

var errRenameModelUnavailable = errors.New("rename model unavailable")

type oneBotRenameJob struct {
	epoch  uint64
	cancel context.CancelFunc
}

func (ob *qaState) isRenamingConversation(convID string) bool {
	return convID != "" && ob.renameJobs != nil && ob.renameJobs[convID] != nil
}

func (ob *qaState) cancelConversationRename(convID string) {
	if convID == "" || ob.renameJobs == nil {
		return
	}
	if job := ob.renameJobs[convID]; job != nil {
		if job.cancel != nil {
			job.cancel()
		}
		delete(ob.renameJobs, convID)
	}
	if ob.renameEditID == convID {
		ob.renameEditID = ""
		ob.renameEditText = ""
		ob.renameEditFocused = false
		ob.renameActive = false
	}
}

// settingsForModel resolves agent.Settings for any configured connection and
// enabled text model, independent of which provider is currently active.
func (ob *qaState) settingsForModel(connID, modelID string) (agent.Settings, error) {
	if ob.host.preferences() == nil {
		return agent.Settings{}, errors.New(i18n.T("无法读取设置"))
	}
	conn := ob.host.preferences().AI.Find(connID)
	if conn == nil || conn.Protocol == agent.Media || conn.Protocol == agent.Hunyuan3D {
		return agent.Settings{}, errRenameModelUnavailable
	}
	if conn.Protocol == agent.ChatGPT {
		s := ob.host.chatGPT().chatGPTSettingsFor(conn, modelID)
		if s.Model == "" {
			return agent.Settings{}, errRenameModelUnavailable
		}
		if err := s.Check(); err != nil {
			return agent.Settings{}, errors.New(i18n.T("请先登录 ChatGPT"))
		}
		return s, nil
	}
	var matched *agent.ModelInfo
	for i := range conn.Models {
		if conn.Models[i].ID == modelID && conn.Models[i].Enabled {
			matched = &conn.Models[i]
			break
		}
	}
	if matched == nil || len(matched.Capabilities.Output) > 0 && !slices.Contains(matched.Capabilities.Output, "text") {
		return agent.Settings{}, errRenameModelUnavailable
	}
	keys, err := ob.readAIKeys()
	if err != nil {
		return agent.Settings{}, errors.New(i18n.T("无法读取 API Key：") + err.Error())
	}
	connKeys := slices.Clone(keys.Keys[conn.ID])
	s := agent.Settings{
		ConnectionID: conn.ID,
		BaseURL:      strings.TrimSpace(conn.BaseURL),
		Model:        modelID,
		APIKeys:      connKeys,
		KeyStrategy:  conn.KeyStrategy,
		Protocol:     conn.Protocol,
		Vendor:       conn.Vendor,
		Capabilities: matched.Capabilities,
	}
	if len(connKeys) > 0 {
		s.APIKey = connKeys[0]
	}
	switch err := s.Check(); {
	case err == nil:
		return s, nil
	case errors.Is(err, agent.ErrBadAddress):
		return agent.Settings{}, errors.New(i18n.T("服务地址须以 https:// 开头（本机服务可用 http://）"))
	case errors.Is(err, agent.ErrNoModel):
		return agent.Settings{}, errors.New(i18n.T("还没有设置模型"))
	default:
		return agent.Settings{}, errors.New(i18n.T("还没有设置 API Key"))
	}
}

// parseConversationSource extracts the connection ID and model ID recorded in
// Settings.Signature() ("connID|protocol|baseURL|modelID").
func parseConversationSource(source string) (connID, modelID string) {
	first := strings.IndexByte(source, '|')
	last := strings.LastIndexByte(source, '|')
	if first <= 0 || last <= first || last+1 >= len(source) {
		return "", ""
	}
	return source[:first], source[last+1:]
}

// renameSettings picks the provider and model for task renaming:
//  1. User-configured AI.RenameModel when set.
//  2. Otherwise, the conversation's own model (turn settings snapshot, then the
//     conversation's saved source signature, then the currently active model).
//
// When allowFallback is true (automatic background naming), an unavailable
// custom model falls back to the conversation's model instead of failing.
func (ob *qaState) renameSettings(convSettings agent.Settings, source string, allowFallback bool) (agent.Settings, error) {
	if ob.host.preferences() == nil {
		return agent.Settings{}, errors.New(i18n.T("无法读取设置"))
	}
	if ref := ob.host.preferences().AI.RenameModel; ref != nil && ref.Connection != "" && ref.Model != "" {
		s, err := ob.settingsForModel(ref.Connection, ref.Model)
		if err == nil {
			return agent.TitleSettings(s), nil
		}
		if !allowFallback && !errors.Is(err, errRenameModelUnavailable) {
			return agent.Settings{}, err
		}
	}
	if convSettings.Model != "" && convSettings.Check() == nil {
		return agent.TitleSettings(convSettings), nil
	}
	if connID, modelID := parseConversationSource(source); connID != "" && modelID != "" {
		if s, err := ob.settingsForModel(connID, modelID); err == nil {
			return agent.TitleSettings(s), nil
		}
	}
	if err := ob.qaReady(); err != nil {
		return agent.Settings{}, err
	}
	return agent.TitleSettings(ob.qaSettings()), nil
}

func oneBotTitleTurnsFromSession(s *qaSession) []agent.TitleTurn {
	if s == nil || len(s.turns) == 0 {
		return nil
	}
	out := make([]agent.TitleTurn, 0, len(s.turns))
	for _, t := range s.turns {
		ans := strings.TrimSpace(t.answer)
		if ans == "" && t.edit != nil && t.edit.Selected >= 0 && t.edit.Selected < len(t.edit.Candidates) {
			ans = strings.TrimSpace(t.edit.Candidates[t.edit.Selected].Text)
		}
		q := strings.TrimSpace(t.question)
		if q == "" && len(t.attachments) > 0 {
			names := make([]string, 0, len(t.attachments))
			for _, att := range t.attachments {
				if att.Name != "" {
					names = append(names, att.Name)
				}
			}
			q = strings.Join(names, ", ")
		}
		if q != "" || ans != "" {
			out = append(out, agent.TitleTurn{Question: q, Answer: ans})
		}
	}
	return out
}

func oneBotTitleTurnsFromSaved(turns []oneBotSavedTurn) []agent.TitleTurn {
	if len(turns) == 0 {
		return nil
	}
	out := make([]agent.TitleTurn, 0, len(turns))
	for _, t := range turns {
		q := strings.TrimSpace(t.Question)
		if q == "" && len(t.Attachments) > 0 {
			names := make([]string, 0, len(t.Attachments))
			for _, att := range t.Attachments {
				if att.Name != "" {
					names = append(names, att.Name)
				}
			}
			q = strings.Join(names, ", ")
		}
		ans := strings.TrimSpace(t.Answer)
		if q != "" || ans != "" {
			out = append(out, agent.TitleTurn{Question: q, Answer: ans})
		}
	}
	return out
}

// maybeAutoRenameConversation triggers background AI naming once after the
// first completed turn of an untitled conversation when AutoRename is enabled.
func (ob *qaState) maybeAutoRenameConversation(spaceID string, s *qaSession, convSettings agent.Settings) {
	if ob.host.preferences() == nil || !ob.host.preferences().AI.AutoRename() {
		return
	}
	if s == nil || s.deleted || s.id == "" || len(s.turns) == 0 || s.titleSource != "" {
		return
	}
	if ob.isRenamingConversation(s.id) {
		return
	}
	ob.renameOneBotConversationWithAI(spaceID, s.id, false, convSettings)
}

// renameOneBotConversationWithAI generates a concise title for convID using
// either the configured RenameModel or the conversation's own model.
func (ob *qaState) renameOneBotConversationWithAI(spaceID, convID string, manual bool, convSettings agent.Settings) {
	if !isSafeOneBotID(convID) || spaceID == "" {
		return
	}
	var turns []agent.TitleTurn
	var source string
	if cur := ob.sessions[spaceID]; cur != nil && cur.id == convID && !cur.deleted && len(cur.turns) > 0 {
		turns = oneBotTitleTurnsFromSession(cur)
		source = cur.source
	} else if dir := ob.oneBotConversationDir(); dir != "" {
		data, err := os.ReadFile(filepath.Join(dir, convID+".json"))
		if err != nil {
			if manual {
				ob.host.notify("%s", i18n.T("无法重命名任务：")+err.Error())
			}
			return
		}
		var conv oneBotConversation
		if err := json.Unmarshal(data, &conv); err != nil || conv.Version != oneBotConversationVersion || len(conv.Turns) == 0 {
			if manual {
				ob.host.notify("%s", i18n.T("无法重命名任务：")+i18n.T("记录格式无效"))
			}
			return
		}
		turns = oneBotTitleTurnsFromSaved(conv.Turns)
		source = conv.Source
	}
	if len(turns) == 0 {
		if manual {
			ob.host.notify("%s", i18n.T("当前任务没有可命名的内容"))
		}
		return
	}
	settings, err := ob.renameSettings(convSettings, source, !manual)
	if err != nil {
		if manual {
			ob.host.notify("%s", i18n.T("无法重命名任务：")+err.Error())
		}
		return
	}
	var provider agent.Provider = settings.NewProvider()
	if ob.provider != nil {
		provider = ob.provider(settings)
	}
	if ob.renameJobs == nil {
		ob.renameJobs = map[string]*oneBotRenameJob{}
	}
	if prev := ob.renameJobs[convID]; prev != nil && prev.cancel != nil {
		prev.cancel()
	}
	ob.renameEpoch++
	epoch := ob.renameEpoch
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	ob.renameJobs[convID] = &oneBotRenameJob{epoch: epoch, cancel: cancel}

	finish := func(title string, genErr error) {
		defer cancel()
		job := ob.renameJobs[convID]
		if job == nil || job.epoch != epoch {
			return
		}
		delete(ob.renameJobs, convID)
		if genErr != nil {
			if manual && !errors.Is(genErr, context.Canceled) {
				ob.host.notify("%s", i18n.T("无法重命名任务：")+genErr.Error())
			}
			return
		}
		ob.applyConversationTitle(spaceID, convID, title, "auto", !manual)
	}
	if ob.sync || ob.host.window() == nil {
		title, genErr := agent.GenerateTitle(ctx, provider, turns)
		finish(title, genErr)
		return
	}
	win := ob.host.window()
	go func() {
		title, genErr := agent.GenerateTitle(ctx, provider, turns)
		win.Update(func() { finish(title, genErr) })
	}()
}

// applyManualConversationTitle sets a user-typed title and locks it against
// later automatic renames. An empty input clears the custom title back to the
// default first-message summary.
func (ob *qaState) applyManualConversationTitle(spaceID, convID, rawTitle string) {
	if !isSafeOneBotID(convID) || spaceID == "" {
		return
	}
	ob.cancelConversationRename(convID)
	title := collapseSingleLine(rawTitle, 120)
	source := "manual"
	if title == "" {
		source = ""
	}
	ob.applyConversationTitle(spaceID, convID, title, source, false)
}

func (ob *qaState) applyConversationTitle(spaceID, convID, title, titleSource string, respectManual bool) {
	if cur := ob.sessions[spaceID]; cur != nil && cur.id == convID && !cur.deleted {
		if respectManual && cur.titleSource == "manual" {
			return
		}
		cur.title = title
		cur.titleSource = titleSource
		ob.saveOneBotConversation(spaceID, cur)
		return
	}
	dir := ob.oneBotConversationDir()
	if dir == "" {
		return
	}
	p := filepath.Join(dir, convID+".json")
	data, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var conv oneBotConversation
	if json.Unmarshal(data, &conv) != nil || conv.Version != oneBotConversationVersion || len(conv.Turns) == 0 {
		return
	}
	if respectManual && conv.TitleSource == "manual" {
		return
	}
	if title == "" {
		title = savedConversationFallbackTitle(conv.Turns)
	}
	conv.Title = title
	conv.TitleSource = titleSource
	encoded, err := json.MarshalIndent(conv, "", "  ")
	if err != nil {
		return
	}
	if fsutil.WriteFileAtomic(p, encoded, 0600) != nil {
		return
	}
	for i := range ob.history {
		if ob.history[i].ID == convID {
			ob.history[i].Title = conv.Title
			break
		}
	}
}

func savedConversationFallbackTitle(turns []oneBotSavedTurn) string {
	for _, turn := range turns {
		if q := collapseSingleLine(turn.Question, 120); q != "" {
			return q
		}
		if len(turn.Attachments) > 0 {
			names := make([]string, 0, len(turn.Attachments))
			for _, att := range turn.Attachments {
				if att.Name != "" {
					names = append(names, att.Name)
				}
			}
			if q := collapseSingleLine(strings.Join(names, ", "), 120); q != "" {
				return q
			}
		}
	}
	return ""
}

func (ob *qaState) beginInlineRenameConversation(convID, currentTitle string, activeBar bool) {
	if !isSafeOneBotID(convID) {
		return
	}
	ob.renameEditID = convID
	ob.renameEditText = currentTitle
	ob.renameEditFocused = false
	ob.renameActive = activeBar
}

func (ob *qaState) cancelInlineRenameConversation() {
	ob.renameEditID = ""
	ob.renameEditText = ""
	ob.renameEditFocused = false
	ob.renameActive = false
}

// oneBotRenameModelPicker renders the "任务命名模型" setting row in OneBot settings.
func (ob *qaState) oneBotRenameModelPicker(c *ui.Context) {
	ai := &ob.host.preferences().AI
	label := i18n.T("跟随对话模型")
	note := i18n.T("自定义供应商和模型；未指定时默认使用当前对话模型")
	if ref := ai.RenameModel; ref != nil && ref.Connection != "" && ref.Model != "" {
		conn := ai.Find(ref.Connection)
		valid := false
		if conn != nil && conn.Protocol != agent.Media && conn.Protocol != agent.Hunyuan3D {
			for _, m := range conn.Models {
				if m.ID == ref.Model && m.Enabled && (len(m.Capabilities.Output) == 0 || slices.Contains(m.Capabilities.Output, "text")) {
					name := m.ID
					if conn.Protocol == agent.ChatGPT && m.Name != "" {
						name = m.Name
					}
					label = oneBotModelName(conn.Name, name)
					valid = true
					break
				}
			}
		}
		if !valid {
			note = i18n.T("所选命名模型已停用或移除，将使用对话模型")
		}
	}
	settingRow(c, "rename-model", i18n.T("任务命名模型"), note, func() {
		ui.PopoverMenuButton(c.Key("choose"), label, func(m *ui.Menu) {
			follow := ai.RenameModel == nil || ai.RenameModel.Connection == "" || ai.RenameModel.Model == ""
			if m.Item(i18n.T("跟随对话模型")).Checked(follow).Chosen() {
				ai.RenameModel = nil
				ob.host.savePrefs()
			}
			for _, conn := range ai.Connections {
				if conn.Protocol == agent.Media || conn.Protocol == agent.Hunyuan3D {
					continue
				}
				var items []agent.ModelInfo
				for _, model := range conn.Models {
					if model.Enabled && (len(model.Capabilities.Output) == 0 || slices.Contains(model.Capabilities.Output, "text")) {
						items = append(items, model)
					}
				}
				if len(items) == 0 {
					continue
				}
				m.Separator()
				for _, model := range items {
					name := model.ID
					if conn.Protocol == agent.ChatGPT && model.Name != "" {
						name = model.Name
					}
					checked := ai.RenameModel != nil && ai.RenameModel.Connection == conn.ID && ai.RenameModel.Model == model.ID
					if m.Item(oneBotModelName(conn.Name, name)).Checked(checked).Chosen() {
						ai.RenameModel = &prefs.AIModelRef{Connection: conn.ID, Model: model.ID}
						ob.host.savePrefs()
					}
				}
			}
		}).Label(i18n.T("任务命名模型"))
	})
}

// oneBotConversationTitleBar displays the current task's title when named or
// being renamed, with quick hover buttons for AI rename and manual editing.
func (ob *qaState) oneBotConversationTitleBar(c *ui.Context, spaceID string, s *qaSession) {
	if s == nil || len(s.turns) == 0 {
		return
	}
	renaming := ob.isRenamingConversation(s.id)
	editing := ob.renameActive && ob.renameEditID == s.id && s.id != ""
	if !editing && !renaming && s.title == "" {
		return
	}
	t := c.Theme()
	bar := ui.Row(c.Key("qa-task-title-bar")).Padding(8, 16, 8, 20).Gap(8).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border.Alpha(0.5))
	bar.Children(func() {
		if editing {
			if c.Shortcut(0, ui.KeyEscape) {
				ob.cancelInlineRenameConversation()
				return
			}
			input := ui.TextInput(c.Key("qa-task-rename-input"), &ob.renameEditText).
				Grow(1).MinWidth(0).Height(28).Padding(4, 8).
				Placeholder(i18n.T("输入任务名称")).Label(i18n.T("任务名称"))
			if !ob.renameEditFocused {
				input.Focus()
			}
			left := ob.renameEditFocused && !input.Focused()
			if input.Focused() {
				ob.renameEditFocused = true
			}
			saveBtn := quietOneBotAction(c, "qa-task-rename-save", i18n.T("保存"))
			cancelBtn := quietOneBotAction(c, "qa-task-rename-cancel", i18n.T("取消"))
			switch {
			case cancelBtn.Clicked():
				ob.cancelInlineRenameConversation()
				return
			case saveBtn.Clicked(), input.Submitted(), left && !cancelBtn.Focused() && !cancelBtn.Hovered():
				ob.applyManualConversationTitle(spaceID, s.id, ob.renameEditText)
				ob.cancelInlineRenameConversation()
				return
			}
			return
		}
		if renaming {
			ui.Spinner(c).Size(12, 12)
		}
		title := s.title
		if title == "" {
			title = i18n.T("正在生成任务名称")
		}
		tooltipIfTruncated(ui.Text(c, title).FontSize(12.5).FontWeight(500).TextColor(t.Text.Alpha(0.88)).SingleLine().Grow(1).MinWidth(0), title)
		aiBtn := qaQuietIconAction(c, "qa-task-ai-rename", iconSparkles, i18n.T("AI 重命名任务"), i18n.T("用 AI 重命名任务"), false, s.running() || renaming)
		revealOnIntent(bar, aiBtn)
		if aiBtn.Clicked() {
			if s.id == "" {
				ob.saveOneBotConversation(spaceID, s)
			}
			ob.renameOneBotConversationWithAI(spaceID, s.id, true, agent.Settings{})
		}
		editBtn := qaQuietIconAction(c, "qa-task-edit-rename", iconPencil, i18n.T("重命名任务"), i18n.T("手动重命名"), false, s.id == "")
		revealOnIntent(bar, editBtn)
		if editBtn.Clicked() {
			curTitle := s.title
			if curTitle == "" {
				curTitle = oneBotConversationTitle(s.turns)
			}
			ob.beginInlineRenameConversation(s.id, curTitle, true)
		}
	})
}
