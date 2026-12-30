package app

import (
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"image"
	"os"
	"path"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/cards"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/comments"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

type knowledgeHost interface {
	residentDocument(string, string) *document
	activeDocument() *document
	spaces() *space.State
	openAnywhere(string, string) bool
	backgroundResult(func() func())
	checkPictureReferences(string, string, string, func(bool, error))
	preferences() *prefs.Prefs
	savePrefs()
	refreshTree()
	notify(string, ...any)
}

type knowledgePanel struct {
	host                                     knowledgeHost
	popup                                    appFloatingState
	open, busy, resolved                     bool
	mode, query, body, title, reply, problem string
	clip                                     []byte
	source                                   cards.Source
	doc                                      *document
	index                                    *cards.Index
	session                                  *comments.Session
	anchor                                   comments.CommentAnchor
	unsubscribe                              func()
	generation                               int
	list                                     ui.ListState
	pair                                     *cards.Card
	covers                                   map[string]editor.ImageResource
	picture                                  editor.PictureViewer
	activeCard                               cards.Card
	previous                                 *cards.Index
	filtered                                 []cards.Card
	filter                                   string
}

func (k *knowledgePanel) begin(mode string, d *document) {
	k.detach()
	*k = knowledgePanel{host: k.host, mode: mode, open: true, doc: d, generation: k.generation + 1}
}
func (k *knowledgePanel) detach() {
	if k.unsubscribe != nil {
		k.unsubscribe()
		k.unsubscribe = nil
	}
}
func (k *knowledgePanel) showLibrary() {
	prior := k.index
	if prior == nil {
		prior = k.previous
	}
	k.begin("library", k.host.activeDocument())
	k.index = prior
	var spaces []cards.SpaceRef
	for _, sp := range k.host.spaces().Spaces {
		if !sp.IsExternal() {
			spaces = append(spaces, cards.SpaceRef{ID: sp.ID, Name: sp.Name, Root: sp.Root})
		}
	}
	k.busy = true
	gen := k.generation
	k.host.backgroundResult(func() func() {
		index, _ := cards.RefreshSnapshotForced(prior, spaces, nil, true)
		return func() {
			if gen == k.generation {
				k.index = index
				k.filtered = nil
				k.busy = false
			}
		}
	})
}
func (k *knowledgePanel) excerpt(d *document) {
	if d == nil || d.space == nil || d.space.IsExternal() {
		return
	}
	k.begin("card", d)
	k.source = cards.Source{Kind: cards.SourceDoc, SpaceID: d.space.ID, Path: d.rel, Label: d.title()}
	if d.pdf != nil && d.pdf.Doc != nil {
		page := d.pdf.CurrentPage
		k.source.Kind = cards.SourcePDF
		k.source.Locator = fmt.Sprintf("page=%d", page+1)
		k.body = d.pdf.Doc.PageText(page)
	} else if d.ed != nil {
		k.body = d.ed.SelectedMarkdown()
	}
}
func (k *knowledgePanel) cropPDF(d *document, page, turn int, r ui.Rect) {
	k.begin("card", d)
	k.source = cards.Source{Kind: cards.SourcePDF, SpaceID: d.space.ID, Path: d.rel, Label: d.title(), Locator: fmt.Sprintf("page=%d", page+1)}
	k.title = fmt.Sprintf("%s — %d", d.title(), page+1)
	k.busy = true
	gen, doc := k.generation, d.pdf.Doc
	k.host.backgroundResult(func() func() {
		img, err := doc.RenderPage(page, 1600, turn)
		var data []byte
		if err == nil {
			w, h := float32(img.Bounds().Dx()), float32(img.Bounds().Dy())
			area := image.Rect(int(r.X*w), int(r.Y*h), int((r.X+r.W)*w), int((r.Y+r.H)*h)).Intersect(img.Bounds())
			data, err = encodeBoardPNG(img.SubImage(area))
		}
		return func() {
			if gen != k.generation {
				return
			}
			k.busy = false
			if err != nil {
				k.problem = err.Error()
				return
			}
			k.clip = data
		}
	})
}

func saveExcerpt(root string, card cards.Card, clip []byte) (cards.Card, error) {
	if len(clip) > 0 {
		dir := path.Join(cards.DirName, "assets")
		full, err := vault.Resolve(root, dir)
		if err != nil {
			return card, err
		}
		if err = os.MkdirAll(full, 0755); err != nil {
			return card, err
		}
		rel, err := createNumbered(root, dir, cards.NewID(), ".png", clip)
		if err != nil {
			return card, err
		}
		card.Body = "![](assets/" + path.Base(rel) + ")\n\n" + card.Body
	}
	saved, _, err := cards.Save(root, card)
	return saved, err
}

func (k *knowledgePanel) saveCard() {
	if k.busy || len(k.clip) == 0 && strings.TrimSpace(k.body) == "" {
		return
	}
	sp := k.doc.space
	card := cards.Card{Title: strings.TrimSpace(k.title), Body: k.body, Source: k.source, SpaceID: sp.ID}
	clip := k.clip
	root, gen := sp.Root, k.generation
	k.busy = true
	k.host.backgroundResult(func() func() {
		saved, err := saveExcerpt(root, card, clip)
		return func() {
			if err == nil {
				k.host.refreshTree()
				k.host.notify("已保存卡片，%s", saved.Title)
			}
			if gen != k.generation {
				return
			}
			k.busy = false
			if err != nil {
				k.problem = err.Error()
				return
			}
			k.open = false
		}
	})
}
func (k *knowledgePanel) showComments(d *document) {
	if d == nil || d.ed == nil || d.space == nil || d.space.IsExternal() || !vault.IsMarkdown(d.rel) {
		return
	}
	k.begin("comments", d)
	selection := d.ed.Selection().Range
	leaf := d.ed.Engine.LeafAt(selection.Start)
	if selection.End <= leaf.End {
		k.anchor, _ = comments.BuildAnchor(leaf.Block, selection.Start-leaf.Start, selection.End-leaf.Start)
	}
	k.busy = true
	root, rel, gen := d.space.Root, d.rel, k.generation
	k.host.backgroundResult(func() func() {
		data, err := comments.Load(root, rel)
		return func() {
			if gen != k.generation || !k.open {
				return
			}
			k.busy = false
			if err != nil {
				k.problem = err.Error()
				return
			}
			k.session = comments.NewSession(rel, data)
			k.session.RebindFromDisk(d.ed.Doc)
			k.unsubscribe = d.ed.Engine.SubscribeTx(k.session.ApplyTx)
		}
	})
}

func (k *knowledgePanel) saveDiscussion(toggle string) {
	d := k.doc
	if k.session == nil || k.busy || d.ed.ReadOnly || d.ed.Composing() || d != k.host.activeDocument() {
		return
	}
	body := strings.TrimSpace(k.body)
	if toggle == "" && body == "" {
		return
	}
	id := k.reply
	if toggle != "" {
		id = toggle
	}
	anchor := comments.RebindAnchor(d.ed.Doc, k.anchor)
	if id == "" && anchor.Status != comments.AnchorAttached {
		k.problem = i18n.T("请在同一段内重新选择文字")
		return
	}
	root, rel, gen := d.space.Root, d.rel, k.generation
	rev := k.session.CommentsRevision
	changes := make(map[string]comments.CommentAnchor)
	for _, th := range k.session.Threads {
		changes[th.ID] = th.Anchor
	}
	k.busy = true
	k.host.backgroundResult(func() func() {
		saved, err := comments.UpdateWithOptions(root, rel, comments.UpdateOptions{ExpectedRev: &rev}, func(dc *comments.DocumentComments) (bool, error) {
			for i := range dc.Threads {
				if a, ok := changes[dc.Threads[i].ID]; ok {
					dc.Threads[i].Anchor = a
				}
			}
			return changeDiscussion(dc, anchor, id, body, toggle != "", "local")
		})
		return func() {
			if k.generation != gen {
				return
			}
			k.busy = false
			if err != nil {
				k.problem = err.Error()
				return
			}
			k.session.MergeFromDisk(saved, d.ed.Doc, d.dirty())
			k.session.RebindFromDisk(d.ed.Doc)
			k.problem, k.body, k.reply = "", "", ""
		}
	})
}
func changeDiscussion(dc *comments.DocumentComments, anchor comments.CommentAnchor, id, body string, toggle bool, source string) (bool, error) {
	now := time.Now().UTC()
	if !toggle && strings.TrimSpace(body) == "" {
		return false, fmt.Errorf("empty comment")
	}
	if id == "" {
		if toggle || anchor.Status != comments.AnchorAttached {
			return false, comments.ErrInvalidAnchor
		}
		id = comments.NewID()
		dc.Threads = append(dc.Threads, comments.Thread{ID: id, Status: comments.StatusOpen, Anchor: anchor, CreatedAt: now})
	}
	for i := range dc.Threads {
		t := &dc.Threads[i]
		if t.ID != id {
			continue
		}
		t.UpdatedAt = now
		if toggle {
			if t.Status == comments.StatusOpen {
				t.Status = comments.StatusResolved
				t.ResolvedAt = &now
				t.ResolvedSource = source
			} else {
				t.Status = comments.StatusOpen
				t.ResolvedAt = nil
				t.ResolvedSource = ""
			}
		} else {
			t.Replies = append(t.Replies, comments.Reply{ID: comments.NewID(), Body: body, Source: source, CreatedAt: now, UpdatedAt: now})
		}
		return true, nil
	}
	return false, fmt.Errorf("comment not found")
}
func (k *knowledgePanel) view(c *ui.Context) {
	if !k.open {
		if k.doc != nil || k.index != nil || k.busy {
			k.detach()
			*k = knowledgePanel{host: k.host, previous: k.index, generation: k.generation + 1}
		}
		return
	}
	title := i18n.T("知识卡片")
	if k.mode == "comments" {
		title = i18n.T("行内批注")
	} else if k.mode == "card" {
		title = i18n.T("新建知识卡片")
	}
	w, h := c.Size()
	styledFloatingModal(c, "knowledge", &k.open, &k.popup, func(drag func(string, func()), pin func(string)) {
		ui.Column(c).Width(min(560, max(240, w-88))).MaxHeight(max(220, h-88)).Gap(12).Children(func() {
			modalHeader(c, "knowledge-head", iconFile, title, drag, pin, nil, func() { k.open = false })
			if k.problem != "" {
				ui.Text(c, k.problem).FontSize(13).TextColor(c.Theme().Danger)
			}
			if k.busy && (k.index == nil || k.mode != "library") {
				ui.Text(c, i18n.T("正在处理…")).FontSize(13)
				return
			}
			if k.mode == "library" {
				k.library(c)
				return
			}
			if k.mode == "comments" {
				k.discussion(c)
				return
			}
			chrome.TextInput(c.Key("card-title"), &k.title).Placeholder(i18n.T("标题")).Height(32)
			ui.TextAreaBase(c.Key("card-body"), &k.body).Lines(3, 9).Padding(12).FontSize(14).Background(c.Theme().Surface).Radius(8).Label(i18n.T("摘录内容"))
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, k.source.Label+" "+k.source.Locator).FontSize(12).TextColor(c.Theme().TextMuted).SingleLine().Grow(1).MinWidth(0)
				if chrome.Button(c, i18n.T("保存卡片")).Disabled(len(k.clip) == 0 && strings.TrimSpace(k.body) == "").Clicked() {
					k.saveCard()
				}
			})
		})
	})
}
func (k *knowledgePanel) library(c *ui.Context) {
	chrome.TextInput(c.Key("query"), &k.query).Placeholder(i18n.T("搜索知识卡片")).Height(32)
	if k.index == nil {
		return
	}
	if k.filtered == nil || k.filter != k.query {
		k.filtered = k.index.Query(cards.Filter{Query: k.query})
		k.filter = k.query
		k.list = ui.ListState{}
	}
	list := k.filtered
	if k.pair != nil {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T("配对卡片")+" · "+k.pair.Title).SingleLine().MinWidth(0).Grow(1)
			if chrome.Button(c, i18n.T("取消配对")).Clicked() {
				k.pair = nil
			}
		})
	}
	if len(list) == 0 {
		ui.Text(c, i18n.T("没有匹配的卡片")).FontSize(13)
		return
	}
	ui.List(c.Key("cards"), &k.list, len(list)).Grow(1).MinHeight(0).PaddingEnd(scrollbarGutter).ItemKey(func(i int) any { return cardKey(list[i]) }).Rows(func(item ui.ListRow) {
		c, v := item.Context, list[item.Index]
		ui.Column(c).PaddingBottom(8).Children(func() {
			modalCard(c, "card-"+v.SpaceID+v.RelPath).Children(func() {
				ui.Text(c, v.Title).FontSize(15).FontWeight(600).SingleLine()
				if v.CoverImage != "" && !isRemoteImage(v.CoverImage) {
					k.cardCover(c, v)
				}
				ui.Text(c, v.Excerpt).FontSize(13).SingleLine().TextColor(c.Theme().TextMuted)
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, v.SpaceName).Grow(1).MinWidth(0).FontSize(12).SingleLine()
					if v.Source.Path != "" && chrome.Button(c, i18n.T("回到来源")).Clicked() {
						k.open = false
						if k.host.openAnywhere(v.SourceSpaceID(), v.Source.Path) {
							d := k.host.activeDocument()
							var n int
							if _, err := fmt.Sscanf(v.Source.Locator, "page=%d", &n); err == nil && d != nil && d.pdf != nil {
								d.pdf.GoToPage(n-1, true)
							}
						}
					}
					if k.doc != nil && k.doc.ed != nil && !k.doc.ed.ReadOnly && k.doc == k.host.activeDocument() && !k.doc.source && !k.doc.isPDF() && chrome.Button(c, i18n.T("引用")).Clicked() {
						if k.pair != nil && cardKey(v) != cardKey(*k.pair) {
							k.doc.ed.InsertMarkdown(cardPairMarkdown(*k.pair, v))
						} else {
							k.doc.ed.ReplaceText(nil, v.Body+"\n[["+v.SpaceID+"/"+v.RelPath+"]]")
						}
						k.open = false
					}
					if k.doc != nil && k.doc.ed != nil && !k.doc.source && !k.doc.ed.ReadOnly && k.pair == nil && chrome.Button(c, i18n.T("配对")).Clicked() {
						k.pair = &v
					}
					if chrome.Button(c, i18n.T("打开")).Clicked() {
						k.open = false
						k.host.openAnywhere(v.SpaceID, v.RelPath)
					}
				})
			})
		})
	})
	k.picture.View(c, k.savePicture, func(src string, done func(bool, error)) {
		k.host.checkPictureReferences(k.activeCard.SpaceID, k.activeCard.RelPath, src, done)
	})
}
func (k *knowledgePanel) discussion(c *ui.Context) {
	if k.session == nil {
		return
	}
	d := k.doc
	enabled := d == k.host.activeDocument() && !d.ed.ReadOnly && !d.ed.Composing()
	label := i18n.T("显示已解决的批注")
	if k.resolved {
		label = i18n.T("显示未解决的批注")
	}
	if chrome.Button(c, label).Clicked() {
		k.resolved = !k.resolved
		k.reply = ""
	}
	ui.Scroll(c.Key("threads")).Grow(1).MinHeight(0).PaddingEnd(scrollbarGutter).Gap(8).Children(func() {
		count := 0
		for _, th := range k.session.Threads {
			if (th.Status == comments.StatusResolved) != k.resolved {
				continue
			}
			count++
			modalCard(c, th.ID).Children(func() {
				ui.Text(c, th.Anchor.Quote).SingleLine().TextColor(c.Theme().TextMuted).FontSize(12)
				for _, r := range th.Replies {
					ui.Text(c, r.Body).FontSize(14).Selectable()
				}
				ui.Row(c).Gap(8).Children(func() {
					if chrome.Button(c, i18n.T("定位")).Disabled(th.Anchor.Status != comments.AnchorAttached).Clicked() {
						if l, ok := d.ed.Engine.LeafByID(th.Anchor.BlockID); ok {
							d.ed.Engine.SetSelection(l.Start+th.Anchor.Start, l.Start+th.Anchor.End)
							d.ed.ScrollToBlock(l.Block.ID)
							k.open = false
						}
					}
					if chrome.Button(c, i18n.T("回复")).Disabled(!enabled).Clicked() {
						k.reply = th.ID
					}
					action := i18n.T("标记已解决")
					if k.resolved {
						action = i18n.T("重新打开")
					}
					if chrome.Button(c, action).Disabled(!enabled).Clicked() {
						k.saveDiscussion(th.ID)
					}
				})
			})
		}
		if count == 0 {
			ui.Text(c, i18n.T("没有批注")).FontSize(13).TextColor(c.Theme().TextMuted)
		}
	})
	if !enabled {
		return
	}
	if k.reply == "" && k.anchor.Quote == "" {
		ui.Text(c, i18n.T("请在同一段内重新选择文字")).FontSize(13)
		return
	}
	ui.Row(c).Gap(8).Children(func() {
		in := chrome.TextInput(c.Key("reply"), &k.body).Placeholder(i18n.T("输入批注")).Grow(1).MinWidth(0)
		label := i18n.T("添加批注")
		if k.reply != "" {
			label = i18n.T("回复")
		}
		if chrome.Button(c, label).Disabled(strings.TrimSpace(k.body) == "").Clicked() || in.Submitted() {
			k.saveDiscussion("")
		}
	})
}

func (k *knowledgePanel) control(raw []byte, resolve func(string) (*space.Space, error), read func(*space.Space, string) (string, bool, error)) (any, error) {
	var p struct{ Space, Path, Op, ThreadID, Quote, Body string }
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	sp, err := resolve(p.Space)
	if err != nil {
		return nil, err
	}
	rel, err := normalizeDocRel(sp, p.Path)
	if err != nil {
		return nil, err
	}
	if sp.IsExternal() || !vault.IsMarkdown(rel) {
		return nil, fmt.Errorf("comments require a space Markdown document")
	}
	text, _, err := read(sp, rel)
	if err != nil {
		return nil, err
	}
	doc := editor.ImportMarkdown(text)
	if p.Op == "list" {
		dc, err := comments.Load(sp.Root, rel)
		if err != nil {
			return nil, err
		}
		for i := range dc.Threads {
			dc.Threads[i].Anchor = comments.RebindAnchor(doc, dc.Threads[i].Anchor)
		}
		return dc, nil
	}
	d := k.host.residentDocument(sp.ID, rel)
	if savedDocumentLock(k.host.preferences(), sp.ID, rel) || d != nil && (d.ed == nil || d.ed.ReadOnly || d.sourceComposing || d.ed.Composing()) {
		return nil, fmt.Errorf("document is read-only or composing")
	}
	var anchor comments.CommentAnchor
	switch p.Op {
	case "create":
		anchor, _, err = comments.FindTextAnchor(doc, comments.TextAnchorQuery{Quote: p.Quote})
		if err != nil {
			return nil, err
		}
		p.ThreadID = ""
	case "reply", "resolve", "reopen":
		if p.ThreadID == "" {
			return nil, fmt.Errorf("threadId required")
		}
	default:
		return nil, fmt.Errorf("unknown comment operation")
	}
	return comments.UpdateWithOptions(sp.Root, rel, comments.UpdateOptions{}, func(dc *comments.DocumentComments) (bool, error) {
		toggle := p.Op == "resolve" || p.Op == "reopen"
		if toggle {
			for _, th := range dc.Threads {
				if th.ID == p.ThreadID && (th.Status == comments.StatusResolved) == (p.Op == "resolve") {
					return false, nil
				}
			}
		}
		return changeDiscussion(dc, anchor, p.ThreadID, p.Body, toggle, "mcp")
	})
}

func (k *knowledgePanel) followMove(fromID, from, toID, to string) {
	if k.host == nil || fromID == toID && from == to {
		return
	}
	src, dst := k.host.spaces().Get(fromID), k.host.spaces().Get(toID)
	if src == nil || dst == nil {
		return
	}
	p := k.host.preferences()
	oldKey, newKey := fromID+"/"+from, toID+"/"+to
	changed := false
	if p != nil {
		for key, state := range p.Reading {
			if under(key, oldKey) {
				p.Reading[newKey+key[len(oldKey):]] = state
				delete(p.Reading, key)
				changed = true
			}
		}
		if changed {
			k.host.savePrefs()
		}
	}
	if !src.IsExternal() && !dst.IsExternal() {
		move := comments.MoveDir
		if vault.IsDocument(from) {
			move = comments.RenameDoc
		}
		if err := move(src.Root, from, dst.Root, to); err != nil {
			k.host.notify("移动批注失败，%v", err)
		}
	}
}
