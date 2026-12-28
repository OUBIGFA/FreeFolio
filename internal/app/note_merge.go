package app

import (
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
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
	popup               appFloatingState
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
		// Inline pictures share the same attachment paths as standalone images;
		// reuse the mapper that leaves code examples and ordinary text intact.
		mapNotePictures(doc, rebase)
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
	t := c.Theme()
	styledFloatingModal(c, "merge-notes", &p.open, &p.popup, func(drag func(string, func()), pin func(string)) {
		ui.Column(c).Width(min(760, max(240, w-88))).MaxHeight(max(220, h-88)).Gap(16).Children(func() {
			modalHeader(c, "merge-head", iconFile, i18n.T("合并笔记"), drag, pin, nil, func() { p.open = false })
			ui.Scroll(c.Key("merge-body")).Grow(1).MinHeight(0).PaddingEnd(scrollbarGutter).Gap(12).Children(func() {
				modalCard(c, "merge-config").Children(func() {
					chrome.TextInput(c.Key("title"), &p.title).Label(i18n.T("新笔记标题"))
					settingsSeparator(c)
					ui.Text(c, i18n.T("合并顺序")).FontSize(13).FontWeight(600).TextColor(t.TextMuted)
					ui.Scroll(c.Key("source-order")).MaxHeight(150).PaddingEnd(scrollbarGutter).Gap(0).Children(func() {
						for i, rel := range p.paths {
							if i > 0 {
								settingsSeparator(c)
							}
							ui.Row(c.Key(rel)).MinHeight(36).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, rel).FontSize(13).SingleLine().Grow(1).MinWidth(0)
								quietReorderButtons(c, i > 0, i < len(p.paths)-1, func(delta int) {
									p.paths[i], p.paths[i+delta] = p.paths[i+delta], p.paths[i]
									p.rebuild()
								})
							})
						}
					})
					ui.Text(c, i18n.T("创建新笔记，保留原笔记与附件")).FontSize(12).TextColor(t.TextMuted)
				})
				modalCard(c, "merge-preview-card").Children(func() {
					ui.Text(c, i18n.T("内容预览")).FontSize(13).FontWeight(600).TextColor(t.TextMuted)
					ui.Scroll(c.Key("preview")).Height(min(220, max(120, h-460))).PaddingEnd(scrollbarGutter).Children(func() {
						ui.Text(c, p.preview).FontSize(13).TextColor(t.Text)
					})
				})
			})
			if p.err != "" {
				modalBanner(c, "merge-err", p.err, "danger", nil)
			}
			ui.Row(c).Shrink(0).Gap(12).AlignItems(ui.Center).Children(func() {
				if chrome.Button(c, i18n.T("重新预览")).Clicked() {
					p.rebuild()
				}
				ui.Spacer(c)
				if chrome.Button(c, i18n.T("取消")).Clicked() {
					p.open = false
				}
				if chrome.PrimaryButton(c, i18n.T("创建合并笔记")).Disabled(p.busy || p.err != "").Clicked() {
					p.save()
				}
			})
		})
	})
}
