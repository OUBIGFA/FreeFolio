package app

import (
	"errors"
	"github.com/OUBIGFA/FreeFolio/internal/cards"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"os"
	"path"
	"strings"
)

func cardKey(v cards.Card) string { return v.SpaceID + "\x00" + v.RelPath }
func cardPairMarkdown(a, b cards.Card) string {
	cell := func(s string) string { return strings.NewReplacer("|", "&#124;", "\n", " ", "\r", " ").Replace(s) }
	link := func(v cards.Card) string { return "[[" + cell(v.SpaceID+"/"+v.RelPath) + "]]" }
	return "| " + link(a) + " | " + link(b) + " |\n| --- | --- |\n| " + cell(a.Excerpt) + " | " + cell(b.Excerpt) + " |\n"
}
func (k *knowledgePanel) cardCover(c *ui.Context, v cards.Card) {
	sp := k.host.spaces().Get(v.SpaceID)
	if sp == nil || k.busy {
		return
	}
	if k.covers == nil {
		k.covers = map[string]editor.ImageResource{}
	}
	key := cardKey(v)
	res, ok := k.covers[key]
	if !ok {
		gen, root := k.generation, sp.Root
		k.covers[key] = editor.ImageResource{Loading: true}
		k.host.backgroundResult(func() func() {
			full, err := localImageFile(root, v.RelPath, v.CoverImage)
			var image editor.ImageResource
			if err == nil {
				image = decodeLocalImageSync(full)
			}
			return func() {
				if k.generation == gen && k.open {
					k.covers[key] = image
				}
			}
		})
		return
	}
	if res.Loading {
		return
	}
	if res.Bitmap == nil {
		ui.Text(c, i18n.T("无法读取图片")).TextColor(c.Theme().TextMuted)
		return
	}
	b := ui.ButtonBase(c.Key("cover")).Height(120).Clip().Radius(8).Label(i18n.T("标注图片"))
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		if v.IsCoverContain() {
			p.Image(res.Bitmap, r, ui.Contain)
			return
		}
		w, h := float32(max(res.Width, 1)), float32(max(res.Height, 1))
		z := max(r.W/w, r.H/h)
		r.X += (r.W - w*z) * float32(1+v.CoverX) / 2
		r.Y += (r.H - h*z) * float32(1+v.CoverY) / 2
		r.W, r.H = w*z, h*z
		p.Image(res.Bitmap, r, ui.Cover)
	})
	if b.Clicked() {
		full, err := localImageFile(sp.Root, v.RelPath, v.CoverImage)
		var data []byte
		if err == nil {
			data, err = os.ReadFile(full)
		}
		if err != nil {
			k.problem = err.Error()
			return
		}
		k.activeCard = v
		k.picture.Open(v.CoverImage, data)
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		label := i18n.T("显示完整封面")
		if v.IsCoverContain() {
			label = i18n.T("封面裁剪")
		}
		if chrome.Button(c, label).Disabled(v.ParseError != "").Clicked() {
			if v.IsCoverContain() {
				v.CoverFit = ""
			} else {
				v.CoverFit = cards.CoverFitContain
			}
			k.changeCover(v)
		}
		if !v.IsCoverContain() {
			for i, name := range []string{"←", "↑", "↓", "→"} {
				if chrome.Button(c.Key(i), name).Disabled(v.ParseError != "").Clicked() {
					v.CoverX = cards.ClampCoverOffset(v.CoverX + []float64{-.25, 0, 0, .25}[i])
					v.CoverY = cards.ClampCoverOffset(v.CoverY + []float64{0, -.25, .25, 0}[i])
					k.changeCover(v)
				}
			}
		}
	})
}
func (k *knowledgePanel) changeCover(v cards.Card) {
	if k.busy {
		return
	}
	sp := k.host.spaces().Get(v.SpaceID)
	if sp == nil {
		return
	}
	gen, root := k.generation, sp.Root
	k.busy = true
	k.host.backgroundResult(func() func() {
		saved, err := updateCardCover(root, v, nil)
		return func() {
			if k.generation != gen {
				return
			}
			k.busy = false
			if err != nil {
				k.problem = err.Error()
				return
			}
			k.cardUpdated(root, saved)
		}
	})
}
func (k *knowledgePanel) cardUpdated(root string, v cards.Card) {
	k.index = k.index.WithSaved(v, v.RelPath, root)
	k.filtered = nil
	k.problem = ""
	if k.pair != nil && cardKey(*k.pair) == cardKey(v) {
		k.pair = &v
	}
	k.host.refreshTree()
}
func (k *knowledgePanel) savePicture(_, src string, data []byte) error {
	v := k.activeCard
	sp := k.host.spaces().Get(v.SpaceID)
	if sp == nil || v.CoverImage != src {
		return errors.New(i18n.T("卡片已被修改，请重新打开"))
	}
	saved, err := updateCardCover(sp.Root, v, data)
	if err == nil {
		delete(k.covers, cardKey(v))
		k.cardUpdated(sp.Root, saved)
	}
	return err
}
func updateCardCover(root string, v cards.Card, data []byte) (cards.Card, error) {
	full, err := vault.Resolve(root, v.RelPath)
	if err != nil {
		return v, err
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		return v, err
	}
	if v.ParseError != "" || !v.MatchesContent(string(raw)) {
		return v, errors.New(i18n.T("卡片已被修改，请重新打开"))
	}
	if data != nil {
		dir := path.Join(cards.DirName, "assets")
		folder, err := vault.Resolve(root, dir)
		if err != nil {
			return v, err
		}
		if err = os.MkdirAll(folder, 0755); err != nil {
			return v, err
		}
		rel, err := createNumbered(root, dir, cards.NewID(), ".png", data)
		if err != nil {
			return v, err
		}
		v.Cover = "assets/" + path.Base(rel)
		v.Body = "![](" + v.Cover + ")\n\n" + v.Body
		v.CoverX, v.CoverY = 0, 0
	}
	saved, _, err := cards.Save(root, v)
	return saved, err
}
