package app

// Renaming a #tag in every document (the command bar's tag results, a
// tag chip's menu): the tag and those under it take the new name, in
// prose only; a name another tag has merges the two. The open documents
// change through their editors, the others on disk, and a toast offers to
// put them back, as the find and replace across documents does.

import (
	"fmt"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/wiki"
)

// tagRename is the window renaming a tag.
type tagRename struct {
	open     bool
	popup    appFloatingState
	from, to string
}

// openTagRename shows the window for the tag from.
func (a *App) openTagRename(from string) {
	a.palette.open = false
	a.tagRename = tagRename{open: true, from: from, to: from}
}

// tagCount is how many documents hold the tag name.
func (a *App) tagCount(name string) int {
	for _, tc := range a.liveIndex().Tags(nil) {
		if strings.EqualFold(tc.Name, name) {
			return tc.Count
		}
	}
	return 0
}

// renameTag renames the tag from to to in every space's documents.
func (a *App) renameTag(from, to string) {
	from, to = strings.TrimPrefix(strings.TrimSpace(from), "#"), strings.TrimPrefix(strings.TrimSpace(to), "#")
	if from == "" || !wiki.ValidTag(to) || from == to {
		return
	}
	change := func(d *document) bool {
		if d.board != nil {
			return a.mapDocumentProse(d, func(s string) string { out, _ := wiki.RenameTag(s, from, to); return out })
		}
		return d.ed.RenameTag(from, to)
	}
	merging := !strings.EqualFold(from, to) && a.tagCount(to) > 0
	resident := map[place]*document{}
	var edited []*document
	skipped := 0
	for _, d := range a.residentDocuments() {
		resident[place{d.space.ID, d.rel}] = d
		if d.loadErr != nil {
			continue
		}
		if d.ed.ReadOnly {
			if strings.Contains(strings.ToLower(d.plainText()), "#"+strings.ToLower(from)) {
				skipped++
			}
			continue
		}
		if change(d) {
			edited = append(edited, d)
		}
	}
	var files []replacedFile
	var places []place
	a.links.eachDoc(func(sp *space.Space, n *vault.Node) bool {
		places = append(places, place{sp.ID, n.Path})
		return true
	})
	for _, p := range places {
		if resident[p] != nil || vault.IsSource(p.rel) || vault.IsConverted(p.rel) {
			continue
		}
		sp := a.state.Get(p.space)
		before, err := readFile(sp, p.rel)
		if err != nil {
			continue
		}
		d := openDocument(sp, p.rel, before, false)
		if d.loadErr != nil || !change(d) {
			continue
		}
		if err := d.save(); err != nil {
			a.notify("更新 %s 的标签失败；%v", p.rel, err)
			continue
		}
		after, _ := readFile(sp, d.rel)
		files = append(files, replacedFile{sp.ID, d.rel, before, after})
	}
	a.refreshSearch()
	n := len(edited) + len(files)
	if n == 0 {
		a.notify("没有文档使用 #%s", from)
		return
	}
	verb := i18n.T("已重命名")
	if merging {
		verb = i18n.T("已合并到")
	}
	note := ""
	if skipped > 0 {
		note = fmt.Sprintf(i18n.T("，跳过 %d 篇只读文档"), skipped)
	}
	a.offerUndo(fmt.Sprintf(i18n.T("%s #%s，共 %d 篇文档%s"), verb, to, n, note), "#"+from+" → #"+to, func() { a.undoReplace(files, edited) })
}

// tagRenameView is the window.
func (a *App) tagRenameView(c *ui.Context) {
	r := &a.tagRename
	if !r.open {
		return
	}
	t := c.Theme()
	styledFloatingModal(c, "tag-rename", &r.open, &r.popup, func(drag func(string, func()), pin func(string)) {
		ui.Column(c.Key("tag-rename-body")).Width(380).Gap(20).Children(func() {
			ui.Row(c.Key("tag-rename-head")).AlignItems(ui.Center).Gap(12).Children(func() {
				drag("tag-rename-drag", func() {
					ui.Text(c, i18n.T("重命名标签 #")+r.from).FontSize(16).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
				})
				pin("tag-rename-pin")
			})
			ui.Text(c, fmt.Sprintf(i18n.T("%d 篇文档使用这个标签；其下的标签（#%s/…）一起改名；代码中的不变"), a.tagCount(r.from), r.from)).
				FontSize(12).TextColor(t.TextMuted)
			in := chrome.TextInput(c.Key("tag-rename-to"), &r.to).AutoFocus().Placeholder(i18n.T("新的标签名")).Label(i18n.T("新的标签名"))
			name := strings.TrimPrefix(strings.TrimSpace(r.to), "#")
			valid := wiki.ValidTag(name) && name != r.from
			hint := ""
			switch {
			case name == "" || name == r.from:
			case !wiki.ValidTag(name):
				hint = i18n.T("标签只能包含文字、数字和 _ - /，且至少有一个文字")
			case !strings.EqualFold(name, r.from) && a.tagCount(name) > 0:
				hint = fmt.Sprintf(i18n.T("已有标签 #%s（%d 篇），将合并为一个"), name, a.tagCount(name))
			}
			if hint != "" {
				ui.Text(c, hint).FontSize(12).TextColor(t.Warning)
			}
			submit := func() {
				if valid {
					r.open = false
					a.renameTag(r.from, name)
				}
			}
			if in.Submitted() {
				submit()
			}
			ui.Row(c).Gap(12).Justify(ui.End).Children(func() {
				if chrome.Button(c.Key("tag-rename-cancel"), i18n.T("取消")).Clicked() {
					r.open = false
				}
				if chrome.PrimaryButton(c.Key("tag-rename-go"), i18n.T("重命名")).Disabled(!valid).Clicked() {
					submit()
				}
			})
		})
	})
}
