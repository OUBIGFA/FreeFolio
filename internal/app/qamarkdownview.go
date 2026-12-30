package app

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/mermaid"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// Lobe's chat variant: 14px / 1.72, .02em tracking, 600 strong text,
// compact heading scale and a 4px quotation rule. Colors use FreeFolio tokens.
func (ob *qaState) qaAnswerBlock(c *ui.Context, spaceID string, s *qaSession, turn *qaTurn, b *qaBlock) {
	t := c.Theme()
	if b.fade.active(c.Now()) {
		c.After(time.Second / 60)
	}
	index := 0
	text := func(key string, runs []qaRun, ink ui.Color, fontSize float32) ui.Element {
		return ob.qaMarkdownText(c, key, spaceID, s, turn, runs, b.fade, &index, ink, fontSize)
	}
	switch b.kind {
	case qaRule:
		ui.Column(c).Padding(12, 0, 12, 0).Children(func() {
			ui.Box(c.Key("hr")).Height(1).Background(separator(t).Alpha(0.75))
		})
	case qaCodeBlock:
		ui.Column(c).Opacity(qaFadeAlpha(c.Now(), b.fade.blockBirth)).Children(func() {
			ob.qaMarkdownCode(c, fmt.Sprintf("code-%p-%d", turn, b.start), b)
		})
	case qaHeading:
		text("text", b.runs, t.Text, b.size).FontSize(b.size).FontWeight(600).LineHeight(1.38).Padding(16, 0, 4, 0)
	case qaQuote:
		ui.Row(c).Gap(16).Padding(8, 16).Radius(8).Background(t.Text.Alpha(0.024)).Children(func() {
			ui.Box(c).Width(3).Radius(8).AlignSelf(ui.Stretch).Background(t.Accent.Alpha(0.45))
			text("text", b.runs, t.TextMuted, 14).Shrink(1).MinWidth(0)
		})
	case qaListItem:
		ui.Row(c).Gap(12).AlignItems(ui.Start).Padding(0, 0, 0, float32(max(0, b.indent-1))*20).Children(func() {
			ui.Text(c, b.marker).FontSize(14).LineHeight(1.72).TextColor(t.TextMuted).Width(20).TextAlign(ui.End).Shrink(0)
			text("text", b.runs, t.Text, 14).Shrink(1).MinWidth(0)
		})
	case qaTableRow:
		area := ui.ScrollHorizontal(c.Key("table-scroll")).MinWidth(0)
		if b.table != nil {
			b.table.sync()
			area.TrackScroll(&b.table.scroll)
		}
		area.Children(func() {
			row := ui.Row(c).MinWidth(float32(len(b.cells))*126).Grow(1).Border(1, t.Border.Alpha(0.45))
			if b.header {
				row.Background(t.Text.Alpha(0.04)).FontWeight(600)
			}
			row.Children(func() {
				for i, cell := range b.cells {
					ui.Box(c.Key(i)).Grow(1).Basis(0).MinWidth(0).Padding(8, 16).Children(func() {
						e := text("cell", cell.runs, t.Text, 14)
						switch cell.align {
						case parser.AlignCenter:
							e.TextAlign(ui.Center)
						case parser.AlignRight:
							e.TextAlign(ui.End)
						case parser.AlignNone:
							if b.header {
								e.TextAlign(ui.Center)
							}
						}
					})
				}
			})
		})
	default:
		text("text", b.runs, t.Text, 14)
	}
}

func (ob *qaState) qaMarkdownText(c *ui.Context, key, spaceID string, s *qaSession, turn *qaTurn, runs []qaRun, fade *qaFade, index *int, ink ui.Color, fontSize float32) ui.Element {
	t := c.Theme()
	cols := qaCitationColors(t)
	anim := ui.Animation{Duration: 150 * time.Millisecond, Ease: qaCiteEase}
	if size := ob.host.preferences().AnswerSize; size >= 12 && size <= 24 {
		fontSize += float32(size - 14)
	}
	para := ui.RichText(c.Key(key)).FontSize(fontSize).LineHeight(1.72).LetterSpacing(0.28).TextColor(ink)

	runePos := 0
	para.Children(func() {
		for i, run := range runs {
			if len(run.cites) > 0 {
				alpha := fade.alpha(c.Now(), *index)
				*index++

				nums := make([]int, 0, len(run.cites))
				titles := make([]string, 0, len(run.cites))
				for _, ci := range run.cites {
					n := turn.view.numbers[citeKey(ci)]
					if n > 0 {
						nums = append(nums, n)
					}
					title := vault.Title(ci.Path)
					if ref, ok := turn.view.byNum[n]; ok && ref.title != "" {
						title = ref.title
					}
					titles = append(titles, docName(title))
				}

				first := run.cites[0]
				firstTitle := vault.Title(first.Path)
				if len(nums) > 0 {
					if ref, ok := turn.view.byNum[nums[0]]; ok && ref.title != "" {
						firstTitle = ref.title
					}
				}
				chipLabel := qaChipLabel(firstTitle)
				extra := ""
				if len(run.cites) > 1 {
					extra = fmt.Sprintf("+%d", len(run.cites)-1)
				}
				leftPad := float32(0)
				if runePos > 0 {
					// The preceding highlight can extend into the non-breaking space.
					leftPad = chrome.ChoiceGap
					ui.RichText(c.Key(fmt.Sprintf("sp-%d", i)), ui.Span{Text: "\u00a0"})
					runePos++
				}
				rightPad := float32(chrome.ChoiceGap)
				objW := qaChipWidth(c, turn, chipLabel, extra, leftPad, rightPad)
				shift := max(0, (fontSize-14)*0.3)

				chip := ui.Box(c.Key(i)).Size(objW, qaChipObjHeight).Baseline(qaChipObjHeight - qaChipObjDescent + shift).Cursor(ui.CursorPointer).Focusable().FocusRing(false).Role(ui.RoleButton).
					Label(fmt.Sprintf(i18n.T("来源：%s"), strings.Join(titles, ", ")))

				focused := chip.Focused() && chip.FocusVisible()
				hovered := chip.Hovered()
				if (hovered || focused) && s != nil {
					s.preview.observeChip(turn, run.partID, nums, chip.Bounds(), focused)
				}

				lit := s.isChipLit(turn, run.partID, nums)
				targetBg, targetInk := cols.chipFill, cols.chipInk
				if lit {
					targetBg, targetInk = cols.chipActiveFill, cols.chipActiveInk
				} else if hovered {
					targetBg = cols.chipHoverFill
				}
				pillBg := chip.AnimateColor("bg", targetBg, anim).Alpha(alpha)
				pillInk := chip.AnimateColor("ink", targetInk, anim).Alpha(alpha)

				drawn := qaDrawnChip{
					at:        runePos,
					leftPad:   leftPad,
					rightPad:  rightPad,
					label:     chipLabel,
					extra:     extra,
					bg:        pillBg,
					ink:       pillInk,
					focusRing: focused,
				}
				chip.Draw(func(p *ui.Painter, r ui.Rect) { paintQAChipObject(p, []qaDrawnChip{drawn}, drawn.at, r) })
				runePos++

				if chip.Clicked() {
					ob.openCitation(spaceID, first)
				}
				continue
			}

			if !run.code && run.url == "" && strings.Contains(run.text, "$") {
				if formulas := mermaid.ScanMathSpans(run.text); len(formulas) > 0 {
					pos := 0
					plain := func(s string) {
						if s != "" {
							ui.RichText(c, ui.Span{Text: s, Color: ink, Weight: run.weight, Italic: run.italic, Strikethrough: run.strike})
						}
					}
					for _, f := range formulas {
						plain(run.text[pos:f.Start])
						raw := run.text[f.Start:f.End]
						w, h := editor.MeasureMermaidLabel(raw, fontSize, false)
						ui.Box(c).Size(w+4, h+4).Baseline(h).Label(raw).Draw(func(p *ui.Painter, r ui.Rect) {
							editor.PaintMermaidLabel(p, mermaid.LabelOp{Text: raw, Size: fontSize, W: w, H: h}, r.X+2, r.Y+2, ink, t.Danger)
						})
						pos = f.End
					}
					plain(run.text[pos:])
					*index += qaRunChars(run)
					runePos += utf8.RuneCountInString(run.text)
					continue
				}
			}
			base := ui.Span{Text: run.text, Weight: run.weight, Italic: run.italic, Strikethrough: run.strike, Color: ink}
			if run.strike {
				base.Color = t.TextMuted
			}
			if run.url != "" {
				base.Color = t.Accent
			}
			if run.code {
				base.Font, base.Size, base.Background, base.Radius = "monospace", 12.25, t.Text.Alpha(0.07), 4
			}
			if run.claimID > 0 {
				lit := s.isClaimLit(turn, run.claimID)
				targetLine := cols.claimLine.Alpha(0)
				if lit {
					targetLine = cols.claimLine
				}
				lineCol := para.AnimateColor(fmt.Sprintf("cl-%d", run.claimID), targetLine, anim)
				if lineCol.A > 0 {
					base.Underline = true
					base.DecorationColor = lineCol
					base.DecorationThickness = 1
				}
				targetFill := cols.claimFill.Alpha(0)
				if lit {
					targetFill = cols.claimFill
				}
				fillCol := para.AnimateColor(fmt.Sprintf("cf-%d", run.claimID), targetFill, anim)
				if fillCol.A > 0 {
					if run.code {
						if cols.claimFill.A > 0 {
							base.Background = base.Background.Mix(cols.claimFill, float32(fillCol.A)/float32(cols.claimFill.A))
						}
					} else {
						base.Background = fillCol
						base.Radius = 3
					}
				}
			}

			var spans []ui.Span
			if !fade.blockBirth.IsZero() && fade.active(c.Now()) {
				a := fade.alpha(c.Now(), *index)
				base.Color = qaFadeInk(base.Color, a)
				if base.Background.A > 0 {
					base.Background = base.Background.Alpha(a)
				}
				if base.DecorationColor.A > 0 {
					base.DecorationColor = base.DecorationColor.Alpha(a)
				}
				spans = []ui.Span{base}
				*index += qaRunChars(run)
			} else if !run.code && fade.active(c.Now()) {
				// Colors do not participate in MyGo's shape cache. The span
				// boundaries stay fixed while fading, so glyphs never reflow.
				prefix := 0
				for prefix < len(run.text) && *index < fade.settled {
					_, n := utf8.DecodeRuneInString(run.text[prefix:])
					prefix += n
					*index++
				}
				spans = make([]ui.Span, 0, 1+utf8.RuneCountInString(run.text[prefix:]))
				if prefix > 0 {
					s := base
					s.Text = run.text[:prefix]
					spans = append(spans, s)
				}
				for _, ch := range run.text[prefix:] {
					s := base
					s.Text = string(ch)
					s.Color = qaFadeInk(base.Color, fade.alpha(c.Now(), *index))
					*index++
					spans = append(spans, s)
				}
			} else {
				spans = []ui.Span{base}
				*index += qaRunChars(run)
			}
			if run.url != "" && !run.pending && qaWebLink(run.url) {
				ui.Link(c.Key(i), "", run.url).Label(run.text).Tooltip(run.url).Children(func() { ui.RichText(c, spans...) })
			} else {
				ui.RichText(c.Key(i), spans...)
			}
			runePos += utf8.RuneCountInString(run.text)
		}
	})

	return para
}

func qaWebLink(url string) bool {
	lower := strings.ToLower(url)
	return strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "mailto:")
}

func (ob *qaState) qaMarkdownCode(c *ui.Context, key string, b *qaBlock) {
	t := c.Theme()
	lang := strings.TrimSpace(b.language)
	if lang == "" {
		lang = "text"
	}
	copied := ob.isQACopied(c, key)
	ui.Column(c).Radius(8).Background(t.Text.Alpha(0.035)).Clip().Children(func() {
		ui.Row(c).Padding(8, 16).AlignItems(ui.Center).Background(t.Text.Alpha(0.03)).Children(func() {
			ui.Text(c, lang).Font("monospace").FontSize(11).TextColor(t.TextMuted)
			ui.Spacer(c)
			if strings.EqualFold(lang, "mermaid") {
				label := i18n.T("源码")
				if b.showSource {
					label = i18n.T("预览")
				}
				if ui.ButtonBase(c.Key("diagram-mode")).Height(24).PaddingX(8).Label(label).Children(func() { ui.Text(c, label).FontSize(12).TextColor(t.Text) }).Clicked() {
					b.showSource = !b.showSource
				}
			}
			copyBtn := ui.Row(c.Key("copy")).Height(22).Padding(0, 12).Gap(8).Radius(8).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(i18n.T("复制代码"))
			if copyBtn.Hovered() {
				copyBtn.Background(hoverFill(t))
			}
			icon, label, ink := iconCopy, i18n.T("复制代码"), t.TextMuted
			if copied {
				icon, label, ink = iconCheck, i18n.T("已复制"), t.Accent
			} else if copyBtn.Hovered() {
				ink = t.Text
			}
			copyBtn.Children(func() {
				ui.Icon(c, icon).FontSize(11.5).TextColor(ink)
				ui.Text(c, label).FontSize(11).TextColor(ink).NoWrap()
			})
			if copyBtn.Clicked() {
				ob.copyQAText(c, key, b.text)
			}
		})
		if strings.EqualFold(lang, "mermaid") && !b.showSource {
			if b.diagram == nil {
				b.diagram = &editor.DiagramPreview{}
			}
			if b.diagram.View(c, b.text) {
				return
			}
		}
		ui.ScrollHorizontal(c).Children(func() {
			ui.Text(c, b.text).Font("monospace").FontSize(12.25).LineHeight(1.6).NoWrap().Selectable().Padding(16, 20, 16, 20)
		})
	})
}
