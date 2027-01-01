package app

import (
	"fmt"
	"path"
	"strings"
	"unicode"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// oneBotQuote is a selection added to OneBot's input as a reference, as
// obsidian-yolo's block mention: a badge naming the file and the length,
// sent as <user_selected_content> with the Markdown source's line numbers,
// the same numbers OneBot's file tools read.
type oneBotQuote struct {
	SpaceID string
	Path    string
	// Block is the first selected top-level block, revealed on a click.
	Block string
	// From and To are the source lines; zero when they cannot be mapped.
	From, To int
	Text     string
}

// addSelectionToOneBot adds d's selection to OneBot's input and opens it.
func (ob *qaState) addSelectionToOneBot(d *document) {
	if d == nil {
		return
	}
	r := d.ed.Selection().Range
	text := d.ed.SelectedMarkdown()
	if r.Start == r.End || strings.TrimSpace(text) == "" {
		ob.host.notify("%s", i18n.T("请先选择需要引用的内容"))
		return
	}
	q := oneBotQuote{SpaceID: d.space.ID, Path: d.rel, Block: d.ed.LeafAt(r.Start).Owner, Text: text}
	last := d.ed.LeafAt(max(r.Start, r.End-1)).Owner
	_, spans := editor.MarkdownSourceSpans(d.ed.Doc)
	for _, s := range spans {
		if s.Block == q.Block && q.From == 0 {
			q.From = s.From
		}
		if s.Block == last {
			q.To = s.To
		}
	}
	if q.From == 0 || q.To < q.From {
		q.From, q.To = 0, 0
	}
	ob.appendOneBotQuote(q)
	ob.setOneBotOpen(true)
	ob.historyOpen, ob.focusInput = false, true
}

func (ob *qaState) appendOneBotQuote(q oneBotQuote) {
	for _, old := range ob.quotes {
		if old == q {
			return
		}
	}
	ob.quotes = append(ob.quotes, q)
}

// oneBotQuotePrompt renders the quotes before the question, in
// obsidian-yolo's format; each line carries its source line number.
func oneBotQuotePrompt(quotes []oneBotQuote) string {
	var b strings.Builder
	attr := strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;")
	for _, q := range quotes {
		content := q.Text
		fmt.Fprintf(&b, `<user_selected_content path="%s"`, attr.Replace(q.Path))
		if vault.IsWhiteboard(q.Path) {
			fmt.Fprintf(&b, ` node="%s"`, attr.Replace(q.Block))
		}
		if q.From > 0 {
			fmt.Fprintf(&b, ` startLine="%d" endLine="%d"`, q.From, q.To)
			lines := strings.Split(content, "\n")
			for i, line := range lines {
				lines[i] = fmt.Sprintf("%d|%s", q.From+i, line)
			}
			content = strings.Join(lines, "\n")
		}
		fmt.Fprintf(&b, ">\n```%s\n%s\n```\n</user_selected_content>\n", q.Path, content)
	}
	return b.String()
}

// count is the badge's length of the quote: its characters other than
// spaces, which reads the same for Chinese and for English.
func (q oneBotQuote) count() int {
	n := 0
	for _, r := range q.Text {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// revealOneBotQuote opens the quoted document at its first block.
func (ob *qaState) revealOneBotQuote(q oneBotQuote) {
	if d := ob.host.activeDocument(); d != nil && d.board != nil && d.space.ID == q.SpaceID && d.rel == q.Path {
		d.board.RevealElement(q.Block)
		return
	}
	if !ob.host.openAnywhere(q.SpaceID, q.Path) || ob.host.activeDocument() == nil || ob.host.activeDocument().loadErr != nil {
		ob.host.notify("找不到引用的文档：%s", q.Path)
		return
	}
	d := ob.host.activeDocument()
	if d.boardLoading && vault.IsWhiteboard(q.Path) {
		d.boardReveal = q.Block
		return
	}
	if d.board != nil {
		d.board.RevealElement(q.Block)
		return
	}
	if d.source {
		d.toggleMode()
	}
	d.ed.RevealBlock(q.Block)
}

// oneBotQuoteChip renders one compact reference chip for a quoted selection.
func (ob *qaState) oneBotQuoteChip(c *ui.Context, key string, q oneBotQuote, onRemove func()) bool {
	t := c.Theme()
	name := path.Base(q.Path)
	tip := q.Path
	icon := iconFile
	if vault.IsWhiteboard(q.Path) {
		icon = iconWhiteboard
		name = strings.Join(strings.Fields(clip(strings.TrimSpace(q.Text), 24)), " ")
		tip += "\n" + name
	}
	if q.From > 0 {
		tip += fmt.Sprintf(" · L%d–%d", q.From, q.To)
	}
	removed := false
	ui.Row(c.Key(key)).Height(24).Radius(8).AlignItems(ui.Center).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		body := ui.Row(c.Key("open")).Height(22).PaddingX(8).Gap(6).Radius(7).AlignItems(ui.Center).
			Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(i18n.T("引用：") + name).Tooltip(tip)
		if body.Hovered() {
			body.Background(hoverFill(t))
		}
		body.Children(func() {
			ui.Icon(c, icon).FontSize(12).TextColor(t.TextMuted).Shrink(0)
			ui.Text(c, name).FontSize(11.5).TextColor(t.Text.Alpha(0.86)).SingleLine().MaxWidth(156)
			ui.Text(c, fmt.Sprintf(i18n.T("(%d 字)"), q.count())).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).NoWrap()
		})
		if body.Clicked() {
			ob.revealOneBotQuote(q)
		}
		if onRemove != nil {
			x := ui.Row(c.Key("remove")).Size(20, 22).Radius(7).Center().Cursor(ui.CursorPointer).
				Focusable().Role(ui.RoleButton).Label(i18n.T("移除引用：") + name)
			if x.Hovered() {
				x.Background(hoverFill(t))
			}
			x.Children(func() { ui.Icon(c, iconX).FontSize(11).TextColor(t.TextMuted) })
			if x.Clicked() {
				onRemove()
				removed = true
			}
		}
	})
	return removed
}
