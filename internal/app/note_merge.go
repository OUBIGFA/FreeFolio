package app

import (
	"fmt"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo/ui"
	"net/url"
	"path"
	"strings"
)

type mergeHost interface {
	navigationSpace() *space.Space
	navigationOpen(string)
	backgroundResult(func() func())
	refreshTree()
	refreshSearch()
	mergeSource(string) (string, error)
}

type mergePanel struct {
	host                mergeHost
	open, busy          bool
	title, preview, err string
	paths               []string
	root, spaceID       string
	originals           map[string]string
}

func (p *mergePanel) prepare(paths []string) {
	sp := p.host.navigationSpace()
	if sp == nil || sp.IsExternal() {
		return
	}
	p.paths = append([]string(nil), paths...)
	p.root, p.spaceID = sp.Root, sp.ID
	p.title = "Merged note"
	p.open = true
	p.rebuild()
}

// Source text comes from committed editor state when resident; merge never
// changes the source files or their attachment paths.
func (p *mergePanel) rebuild() {
	p.err = ""
	p.originals = map[string]string{}
	var out strings.Builder
	for i, rel := range p.paths {
		if !vault.IsMarkdown(rel) {
			p.err = i18n.T("仅支持合并 Markdown 笔记")
			return
		}
		raw, err := p.host.mergeSource(rel)
		if err != nil {
			p.err = err.Error()
			return
		}
		p.originals[rel] = raw
		doc := editor.ImportMarkdown(raw)
		rebase := func(link string) string {
			u, err := url.Parse(link)
			if err != nil || u.Scheme != "" || u.Host != "" || strings.HasPrefix(link, "#") || strings.HasPrefix(link, "/") {
				return link
			}
			u.Path = path.Join(path.Dir(rel), u.Path)
			return u.String()
		}
		doc.MapFileLinks(rebase)
		var images func([]*model.Block)
		images = func(blocks []*model.Block) {
			for _, block := range blocks {
				if block.Kind == "image" {
					block.URL = rebase(block.URL)
				}
				images(block.Children)
			}
		}
		images(doc.Blocks)
		doc.Frontmatter = ""
		if i > 0 {
			out.WriteString("\n\n---\n\n")
		}
		fmt.Fprintf(&out, "## %s\n\n[[%s]]\n\n", vault.Title(rel), rel)
		out.WriteString(editor.ExportMarkdown(doc))
	}
	p.preview = out.String()
}

func (p *mergePanel) save() {
	if p.busy || p.err != "" || strings.TrimSpace(p.title) == "" {
		return
	}
	sp := p.host.navigationSpace()
	if sp == nil || sp.ID != p.spaceID {
		p.err = i18n.T("空间已改变，请重新预览")
		return
	}
	for _, rel := range p.paths {
		raw, err := p.host.mergeSource(rel)
		if err != nil || raw != p.originals[rel] {
			p.err = i18n.T("源笔记已改变，请重新预览")
			return
		}
	}
	p.busy = true
	root, title, text := p.root, p.title, p.preview
	p.host.backgroundResult(func() func() {
		rel, err := vault.CreateFile(root, "", title, ".md", text)
		return func() {
			p.busy = false
			if err != nil {
				p.err = err.Error()
				return
			}
			p.open = false
			p.host.refreshTree()
			p.host.refreshSearch()
			if current := p.host.navigationSpace(); current != nil && current.ID == p.spaceID {
				p.host.navigationOpen(rel)
			}
		}
	})
}

func (p *mergePanel) view(c *ui.Context) {
	if !p.open {
		return
	}
	w, h := c.Size()
	ui.Modal(c.Key("merge-notes"), &p.open, func() {
		ui.Column(c).Width(min(760, w-48)).MaxHeight(h - 48).Padding(24).Gap(16).Children(func() {
			ui.Text(c, i18n.T("合并笔记")).FontSize(18).FontWeight(600)
			ui.TextInput(c.Key("title"), &p.title).Label(i18n.T("新笔记标题"))
			ui.Scroll(c.Key("source-order")).MaxHeight(150).Children(func() {
				for i, rel := range p.paths {
					ui.Row(c.Key(rel)).Gap(8).Children(func() {
						ui.Text(c, rel).Grow(1)
						if ui.Button(c, "↑").Disabled(i == 0).Clicked() {
							p.paths[i], p.paths[i-1] = p.paths[i-1], p.paths[i]
							p.rebuild()
						}
						if ui.Button(c, "↓").Disabled(i == len(p.paths)-1).Clicked() {
							p.paths[i], p.paths[i+1] = p.paths[i+1], p.paths[i]
							p.rebuild()
						}
					})
				}
			})
			ui.Text(c, i18n.T("创建新笔记，保留原笔记与附件")).TextColor(c.Theme().TextMuted)
			ui.Scroll(c.Key("preview")).Height(240).Children(func() { ui.Text(c, p.preview).FontSize(13) })
			if p.err != "" {
				ui.Text(c, p.err).TextColor(c.Theme().Danger)
			}
			ui.Row(c).Gap(12).Justify(ui.End).Children(func() {
				if ui.Button(c, i18n.T("重新预览")).Clicked() {
					p.rebuild()
				}
				if ui.Button(c, i18n.T("取消")).Clicked() {
					p.open = false
				}
				if ui.PrimaryButton(c, i18n.T("创建合并笔记")).Disabled(p.busy || p.err != "").Clicked() {
					p.save()
				}
			})
		})
	})
}
