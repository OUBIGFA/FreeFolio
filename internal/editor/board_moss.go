package editor

import (
	"fmt"
	"path"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// SetAIReferenceAudio uses the same edit transaction as node parameters, so
// importing/clearing an attachment remains undoable and respects node locks.
func (b *Board) SetAIReferenceAudio(id, rel string) error {
	e := b.Scene.ElementByID(id)
	if e == nil || e.Locked || b.ReadOnly {
		return fmt.Errorf("speech node is read-only")
	}
	n := b.aiNode(e)
	if n == nil || n.Connection != "local-moss" {
		return fmt.Errorf("select a MOSS speech node")
	}
	b.updateAINode(b.options, id, func(n *whiteboard.AINode) { n.Params.ReferenceAudio, n.Params.ReferenceVoice = rel, "" })
	return nil
}

// SetAIReferenceVoice makes rel, the board's copy of the library voice
// name, the node's reference audio in one undoable edit.
func (b *Board) SetAIReferenceVoice(id, rel, name string) error {
	if err := b.SetAIReferenceAudio(id, rel); err != nil {
		return err
	}
	b.updateAINode(b.options, id, func(n *whiteboard.AINode) { n.Params.ReferenceVoice = name })
	return nil
}

// NameAIReferenceVoice records that the node's reference audio is now the
// library voice name, as after saving it there. The recording is unchanged.
func (b *Board) NameAIReferenceVoice(id, name string) {
	if e := b.Scene.ElementByID(id); e != nil && !e.Locked && !b.ReadOnly {
		b.updateAINode(b.options, id, func(n *whiteboard.AINode) { n.Params.ReferenceVoice = name })
	}
}

func (b *Board) aiMossFields(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, inline, disabled bool) {
	voice := n.Params.Speaker
	if voice == "" {
		voice = "Junhao"
	}
	voices := []string{"Junhao", "Zhiming", "Weiguo", "Xiaoyu", "Yuewen", "Lingyu", "Trump", "Ava", "Bella", "Adam", "Nathan", "Soyo", "Saki", "Mortis", "Umiri", "Mei", "Anon", "Arisa"}
	voiceDisabled := disabled || n.Params.ReferenceAudio != "" || n.LinkAt("reference") != ""
	if inline {
		if v, ok := b.aiInlineSelect(c, o, "inline-moss-voice-"+id, i18n.T("音色"), voice, voices, voices, voiceDisabled); ok {
			b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Speaker = v })
		}
		return
	}
	aiPropSection(c, o, "语音设置")
	if v := aiParamChoice(c, o, "moss-voice", "音色", voice, voices, voices, voiceDisabled); v != voice {
		b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Speaker = v })
	}
	aiFieldLayout(c, "moss-ref", "参考音频", false, func(bool) {
		if n.LinkAt("reference") != "" {
			ui.Text(c, i18n.T("使用已连接的参考音频")).FontSize(12)
			return
		}
		ui.Column(c).Gap(8).Children(func() {
			if n.Params.ReferenceVoice != "" {
				ui.Text(c, fmt.Sprintf(i18n.T("音色库：%s"), n.Params.ReferenceVoice)).FontSize(12).SingleLine()
			} else if n.Params.ReferenceAudio != "" {
				ui.Text(c, path.Base(n.Params.ReferenceAudio)).FontSize(12).SingleLine()
			}
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if o.AI != nil && o.AI.PickReferenceAudio != nil && chrome.Button(c.Key("moss-reference"), i18n.T("选择参考音频")).Disabled(disabled).Clicked() {
					o.AI.PickReferenceAudio(id)
				}
				if n.Params.ReferenceAudio != "" && chrome.Button(c.Key("clear-reference"), i18n.T("使用预设音色")).Disabled(disabled).Clicked() {
					_ = b.SetAIReferenceAudio(id, "")
				}
			})
			ui.Text(c, i18n.T("参考音频支持 WAV、FLAC、MP3，最长 60 秒；长文本自动分段")).FontSize(12).TextColor(o.Theme.TextMuted)
		})
	})
	if _, height := c.Size(); height >= 800 {
		b.aiVoiceLibrary(c, o, id, n, disabled)
	}
	b.aiLocalSeed(c, o, id, n, disabled)
}

// aiVoiceLibrary lets a speech node reuse a saved voice by name, play it,
// remove it, or save its current reference audio under a name. A linked
// reference audio wins over both, as it does over the presets.
func (b *Board) aiVoiceLibrary(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool) {
	if o.AI == nil || o.AI.Voices == nil || n.LinkAt("reference") != "" {
		return
	}
	s := b.aiState()
	voices := o.AI.Voices()
	aiFieldLayout(c, "voice-library", "音色库", false, func(bool) {
		ui.Column(c).Gap(8).WidthPercent(100).Children(func() {
			if len(voices) == 0 {
				ui.Text(c, i18n.T("还没有保存的音色，选择参考音频后可保存到音色库")).FontSize(12).TextColor(o.Theme.TextMuted)
			} else {
				ids, labels := make([]string, len(voices)), make([]string, len(voices))
				picked := voices[0].ID
				for i, v := range voices {
					ids[i] = v.ID
					labels[i] = fmt.Sprintf(i18n.T("%s（%.0f 秒）"), v.Name, v.Seconds)
					if v.ID == s.voice {
						picked = v.ID
					}
				}
				s.voice = picked
				if v := aiParamChoice(c, o, "voice-pick", "已保存的音色", picked, ids, labels, false); v != picked {
					s.voice = v
				}
				ui.Row(c).Gap(8).Wrap().Children(func() {
					if o.AI.UseVoice != nil && chrome.Button(c.Key("voice-use"), i18n.T("使用此音色")).Disabled(disabled).Clicked() {
						o.AI.UseVoice(id, s.voice)
					}
					if o.AI.PreviewVoice != nil && chrome.Button(c.Key("voice-play"), i18n.T("试听")).Clicked() {
						o.AI.PreviewVoice(s.voice)
					}
					if o.AI.DeleteVoice != nil && chrome.Button(c.Key("voice-delete"), i18n.T("从音色库删除")).Tooltip(i18n.T("录音移到系统回收站，已使用此音色的白板不受影响")).Clicked() {
						o.AI.DeleteVoice(s.voice)
						s.voice = ""
					}
				})
			}
			if n.Params.ReferenceAudio == "" || n.Params.ReferenceVoice != "" || o.AI.SaveVoice == nil {
				return
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).WidthPercent(100).Children(func() {
				chrome.TextInput(c.Key("voice-name"), &s.voiceName).Placeholder(i18n.T("音色名称，如「旁白」")).Grow(1).MinWidth(0).Height(28).Disabled(disabled).Label(i18n.T("音色名称"))
				if chrome.Button(c.Key("voice-save"), i18n.T("保存到音色库")).Disabled(disabled || strings.TrimSpace(s.voiceName) == "").Clicked() {
					name := s.voiceName
					s.voiceErr = ""
					o.AI.SaveVoice(id, name, func(err error) {
						if err != nil {
							s.voiceErr = err.Error()
							return
						}
						s.voiceName = ""
					})
				}
			})
			if s.voiceErr != "" {
				ui.Text(c, s.voiceErr).FontSize(12).TextColor(o.Theme.Danger)
			}
		})
	})
}
func (b *Board) aiLocalSeed(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool) {
	seed := -1.0
	if n.Params.Seed != nil {
		seed = float64(*n.Params.Seed)
	}
	aiParamNumber(c, "local-seed", "种子（-1 为默认）", seed, -1, 9007199254740991, 1, disabled, func(v float64) {
		b.updateAINode(o, id, func(n *whiteboard.AINode) {
			n.Params.Seed = nil
			if v >= 0 {
				s := int64(v)
				n.Params.Seed = &s
			}
		})
	})
}

func (b *Board) aiSVGFields(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, disabled bool) {
	aiPropSection(c, o, "矢量参数")
	for _, field := range []struct {
		key, label            string
		value, min, max, step float64
	}{{"svg.max_length", "SVG 最大生成长度", 30000, 1, 32768, 1}, {"svg.temperature", "SVG 采样温度", 0, 0, 2, .05}} {
		value := field.value
		switch v := n.Params.Native[field.key].(type) {
		case float64:
			value = v
		case int:
			value = float64(v)
		}
		aiParamNumber(c, field.key, field.label, value, field.min, field.max, field.step, disabled, func(v float64) {
			b.updateAINode(o, id, func(n *whiteboard.AINode) {
				if n.Params.Native == nil {
					n.Params.Native = map[string]any{}
				}
				n.Params.Native[field.key] = v
			})
		})
	}
}
