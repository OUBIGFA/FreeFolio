package editor

import (
	"fmt"
	"path"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo/ui"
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
	b.updateAINode(b.options, id, func(n *whiteboard.AINode) { n.Params.ReferenceAudio = rel })
	return nil
}

func (b *Board) aiMossFields(c *ui.Context, o BoardOptions, id string, n *whiteboard.AINode, inline, disabled bool) {
	voice := n.Params.Speaker
	if voice == "" {
		voice = "Junhao"
	}
	voices := []string{"Junhao", "Zhiming", "Weiguo", "Xiaoyu", "Yuewen", "Lingyu", "Trump", "Ava", "Bella", "Adam", "Nathan", "Soyo", "Saki", "Mortis", "Umiri", "Mei", "Anon", "Arisa"}
	if v := aiParamChoice(c, o, "moss-voice", "音色", voice, voices, voices, disabled || n.Params.ReferenceAudio != "" || n.LinkAt("reference") != ""); v != voice {
		b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Speaker = v })
	}
	if inline {
		return
	}
	aiPropSection(c, o, "语音设置")
	aiField(c, "moss-ref", "参考音频", func(bool) {
		if n.LinkAt("reference") != "" {
			ui.Text(c, i18n.T("使用已连接的参考音频")).FontSize(12)
			return
		}
		ui.Column(c).Gap(8).Children(func() {
			if n.Params.ReferenceAudio != "" {
				ui.Text(c, path.Base(n.Params.ReferenceAudio)).FontSize(12).SingleLine()
			}
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if o.AI != nil && o.AI.PickReferenceAudio != nil && ui.Button(c.Key("moss-reference"), i18n.T("选择参考音频")).Disabled(disabled).Clicked() {
					o.AI.PickReferenceAudio(id)
				}
				if n.Params.ReferenceAudio != "" && ui.Button(c.Key("clear-reference"), i18n.T("使用预设音色")).Disabled(disabled).Clicked() {
					_ = b.SetAIReferenceAudio(id, "")
				}
			})
			ui.Text(c, i18n.T("参考音频支持 WAV、FLAC、MP3，最长 60 秒；长文本自动分段")).FontSize(12).TextColor(o.Theme.TextMuted)
		})
	})
	b.aiLocalSeed(c, o, id, n, disabled)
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
