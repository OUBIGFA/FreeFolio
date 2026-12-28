package app

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/pinyin"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/trashbin"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// Recently deleted (package trashbin): what goes to the system's trash
// from FreeFolio is copied first, so that the recently deleted panel can list
// it and put it back where it was for thirty days.

const (
	trashPanelWidth = 320
	trashRowH       = 54
	trashHeaderH    = 36
	trashSlide      = 14
	trashSlideIn    = 120 * time.Millisecond
)

// trashHost is what the recently deleted panel needs from the window.
type trashHost interface {
	dismissForTrash()
	finishSpaceEdit()
	overlayOpen() bool
	preferences() *prefs.Prefs
	restoreDeleted(it trashbin.Item)
	titleBar(c *ui.Context) ui.TitleBar
	trashBin() *trashbin.Bin
	withKey(tip, id string) string
}

// trashPanel holds the recently deleted sidebar mode.
type trashPanel struct {
	host   trashHost
	open   bool
	frames int
	query  string
	items  []trashbin.Item
	err    error
}

func (tp *trashPanel) openTrash() {
	tp.host.finishSpaceEdit()
	if !tp.open {
		tp.frames = 0
	}
	tp.open = true
	tp.host.dismissForTrash()
	tp.reload()
}

func (tp *trashPanel) reload() {
	tp.items, tp.err = tp.host.trashBin().List(time.Now())
}

func (tp *trashPanel) close() {
	if tp.open {
		tp.open, tp.frames = false, 0
	}
}

func (tp *trashPanel) toggle() {
	if tp.open {
		tp.close()
		return
	}
	tp.openTrash()
}

func (tp *trashPanel) width() float32 { return trashPanelWidth }

// footButton shares the workspace toolbar's hit target and icon style.
func (tp *trashPanel) footButton(c *ui.Context) ui.Element {
	label := i18n.T("最近删除")
	return iconButton(c, "trash", iconTrash, label, tp.host.withKey(label, "trash"), false).Shrink(0).Checked(tp.open)
}

func trashInk(t *ui.Theme) ui.Color { return pick(t, black, white) }

func (tp *trashPanel) view(c *ui.Context, width float32) {
	if c.Shortcut(0, ui.KeyEscape) && !tp.host.overlayOpen() {
		tp.close()
	}
	t := c.Theme()
	ink := trashInk(t)
	bar := tp.host.titleBar(c)
	col := ui.Column(c.Key("trash-panel")).Width(width).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
	pose := ui.Pose{}
	if tp.frames == 0 {
		pose = ui.Pose{X: trashSlide, Fade: 1}
		if tp.host.preferences().SidebarLeft {
			pose.X = -trashSlide
		}
	}
	col.AnimatePose(pose, ui.Animation{Duration: trashSlideIn, Ease: ui.EaseOut})
	if tp.frames++; tp.frames == 1 {
		c.AnimationFrame()
	}
	backButton := func() {
		b := ui.Row(c.Key("trash-back")).Height(28).PaddingX(8).Radius(controlRadius).Gap(6).Center().
			Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).
			Label(i18n.T("关闭最近删除")).Tooltip(i18n.T("关闭最近删除 (Esc)"))
		if b.Hovered() {
			b.Background(hoverFill(t))
		}
		b.Children(func() {
			ui.Icon(c, iconBack).FontSize(14).TextColor(t.TextMuted)
			ui.Text(c, i18n.T("返回")).FontSize(12).FontWeight(500).TextColor(t.TextMuted).NoWrap()
		})
		if b.Clicked() {
			tp.close()
		}
	}
	col.Children(func() {
		if tp.host.preferences().SidebarLeft {
			ui.Row(c.Key("trash-windowbar")).Height(max(bar.Height, mainBarHeight)).Shrink(0).
				Padding(0, 12, 0, bar.Left+12).AlignItems(ui.Center).DragWindow().Children(func() {
				brand(c, "", true)
				ui.Spacer(c)
				backButton()
			})
			ui.Row(c.Key("trash-head")).Height(32).Shrink(0).Padding(0, 20, 4, 20).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconTrash).FontSize(15).TextColor(t.TextMuted)
				ui.Text(c, i18n.T("最近删除")).FontSize(14).FontWeight(600).TextColor(t.Text).SingleLine()
			})
		} else {
			if bar.Right > 0 {
				ui.Box(c.Key("trash-title-band")).Height(bar.Height).Shrink(0).DragWindow()
			}
			ui.Row(c.Key("trash-head")).Height(44).Shrink(0).Padding(4, 16, 4, 20).Gap(8).AlignItems(ui.Center).DragWindow().Children(func() {
				ui.Icon(c, iconTrash).FontSize(15).TextColor(t.TextMuted)
				ui.Text(c, i18n.T("最近删除")).FontSize(14).FontWeight(600).TextColor(t.Text).SingleLine()
				ui.Spacer(c)
				backButton()
			})
		}
		ui.Row(c.Key("trash-search")).Height(34).Shrink(0).Margin(4, 20, 8, 20).Radius(controlRadius).PaddingX(16).Gap(12).
			AlignItems(ui.Center).Background(t.Surface).Children(func() {
			ui.Icon(c, iconSearch).FontSize(14).TextColor(t.TextMuted)
			chrome.TextInput(c.Key("trash-query"), &tp.query).Grow(1).MinWidth(0).Height(24).Padding(0).
				Placeholder(i18n.T("搜索最近删除")).Label(i18n.T("搜索最近删除")).TextColor(t.Text).
				Background(ui.Transparent).Border(0, ui.Transparent).FontSize(13).AutoFocus()
		})
		switch {
		case tp.err != nil:
			ui.Text(c, i18n.T("读取失败")+" "+tp.err.Error()).TextColor(t.Danger).FontSize(13).Margin(24, 20, 0, 20)
			return
		case len(tp.items) == 0:
			ui.Column(c.Key("trash-empty")).Grow(1).PaddingX(36).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				ui.Icon(c, iconTrash).FontSize(28).TextColor(t.TextMuted.Alpha(0.75))
				ui.Box(c).Height(12)
				ui.Text(c, i18n.T("这里什么都没有")).FontSize(15).FontWeight(600).TextColor(t.Text).TextAlign(ui.Center)
				ui.Box(c).Height(8)
				ui.Text(c, i18n.T("从 FreeFolio 删除的文档和文件夹会在这里保留 30 天，可以放回原处")).FontSize(13).TextColor(t.TextMuted).TextAlign(ui.Center).MaxWidth(240)
				ui.Spacer(c)
				ui.Box(c).Height(32)
			})
			return
		}
		words := strings.Fields(strings.ToLower(tp.query))
		var shown []trashbin.Item
		for _, it := range tp.items {
			hay := strings.ToLower(it.Name() + " " + it.SpaceName + " " + it.Path)
			ok := true
			for _, w := range words {
				if !pinyin.ContainsToken(hay, w) {
					ok = false
					break
				}
			}
			if ok {
				shown = append(shown, it)
			}
		}
		if len(shown) == 0 {
			ui.Text(c, i18n.T("没有符合搜索的项目")).FontSize(13).TextColor(ink.Alpha(0.55)).AlignSelf(ui.Center).Margin(36, 0, 0, 0)
			return
		}
		now := time.Now()
		ui.Scroll(c.Key("trash-list")).Grow(1).MinHeight(0).PaddingEnd(scrollbarGutter).Children(func() {
			day := ""
			for _, it := range shown {
				if d := dayLabel(it.Deleted, now); d != day {
					day = d
					ui.Row(c.Key("day:"+d)).Height(trashHeaderH).Shrink(0).Padding(0, 0, 8, 16).
						AlignItems(ui.End).Children(func() {
						ui.Text(c, d).FontSize(13).FontWeight(600).TextColor(ink.Alpha(0.6))
					})
				}
				tp.trashRow(c, it, now)
			}
		})
	})
}

func (tp *trashPanel) trashRow(c *ui.Context, it trashbin.Item, now time.Time) {
	t := c.Theme()
	ink := trashInk(t)
	name := it.Name()
	title := name
	if !it.Dir {
		title = vault.Title(it.Path)
	}
	where := it.SpaceName
	if dir := path.Dir(it.Path); dir != "." {
		where += " / " + dir
	}
	ui.Row(c.Key("trash:"+it.ID)).Height(trashRowH).Shrink(0).Padding(4, 8, 4, 8).Children(func() {
		card := ui.Row(c.Key("card")).Grow(1).MinWidth(0).Padding(4, 8).Gap(12).Radius(controlRadius).
			AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(title)
		tooltipIfTruncated(card, where+" / "+name)
		hovered := card.Hovered()
		if hovered {
			card.Background(hoverFill(t))
		}
		acted := false
		card.Children(func() {
			ui.Box(c).Size(24, 24).Shrink(0).Center().Children(func() {
				if it.Dir {
					ui.Icon(c, iconFolder).FontSize(15).TextColor(t.Accent)
				} else {
					ui.Icon(c, iconFile).FontSize(15).TextColor(t.TextMuted)
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, docName(title)).FontSize(14).TextColor(ink.Alpha(0.82)).SingleLine()
				ui.Text(c, where+" · "+strings.TrimSpace(ago(it.Deleted, now))+i18n.T("删除")).FontSize(12).
					TextColor(ink.Alpha(0.55)).SingleLine().Tooltip(it.Deleted.Format(time.DateTime))
			})
			forget := tp.trashButton(c, "forget", iconTrash, i18n.T("从列表移除 ")+name, i18n.T("只移除 FreeFolio 保留的副本，系统废纸篓中的原件不受影响"), hovered)
			if forget.Clicked() {
				acted = true
				tp.host.trashBin().Forget(it)
				tp.reload()
			}
			restore := tp.trashButton(c, "restore", iconUndo, i18n.T("恢复 ")+name, i18n.T("放回原处"), hovered).Margin(0, 0, 0, 16)
			if restore.Clicked() {
				acted = true
				tp.host.restoreDeleted(it)
			}
		})
		if card.Clicked() && !acted {
			tp.host.restoreDeleted(it)
		}
	})
}

func (tp *trashPanel) trashButton(c *ui.Context, key string, icon *ui.SVG, label, tip string, rowHovered bool) ui.Element {
	t := c.Theme()
	b := ui.Box(c.Key(key)).Size(24, 24).Shrink(0).Radius(8).Center().Cursor(ui.CursorPointer).
		Focusable().Role(ui.RoleButton).Label(label).Tooltip(tip)
	if b.Hovered() {
		b.Background(hoverFill(t))
	}
	if !rowHovered && !b.Focused() {
		b.Opacity(0)
	}
	b.Children(func() { ui.Icon(c, icon).FontSize(14).TextColor(trashInk(t).Alpha(0.6)) })
	return b
}

// dayLabel is the header of the day t was: 今天, 昨天, or its date.
func dayLabel(t, now time.Time) string {
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	today := time.Date(y2, m2, d2, 0, 0, 0, 0, now.Location())
	day := time.Date(y1, m1, d1, 0, 0, 0, 0, t.Location())
	switch {
	case day.Equal(today):
		return fmt.Sprintf("%s · %s", i18n.T("今天"), t.Format(time.DateOnly))
	case day.Equal(today.AddDate(0, 0, -1)):
		return fmt.Sprintf("%s · %s", i18n.T("昨天"), t.Format(time.DateOnly))
	}
	return t.Format(i18n.T("2006年1月2日"))
}

// keepDeleted copies the file or folder at rel of the space before it goes
// to the trash; failing, only the trash has it.
func (a *App) keepDeleted(spaceID, spaceName, root, rel string) (trashbin.Item, bool) {
	it, err := a.bin.Add(spaceID, spaceName, root, rel, time.Now())
	if err != nil {
		if trashbin.TooLarge(err) {
			a.notify("「%s」太大，FreeFolio 不保留副本，可在系统废纸篓中找回", path.Base(rel))
		}
		return trashbin.Item{}, false
	}
	return it, true
}

func (a *App) recycleDocument(sp *space.Space, rel, full string, allowOversize bool) (trashbin.Item, error) {
	it, err := a.bin.Add(sp.ID, sp.Name, sp.Root, rel, time.Now())
	if err != nil && !(allowOversize && trashbin.TooLarge(err)) {
		return trashbin.Item{}, err
	}
	a.releasePDFHandles(sp, rel)
	if trashbin.TooLarge(err) {
		a.notify("「%s」太大，FreeFolio 不保留副本，可在系统废纸篓中找回", path.Base(rel))
		err = a.trashItem(full)
	} else {
		err = a.bin.Recycle(it, sp.Root, func() error { return a.trashItem(full) })
	}
	if err != nil {
		a.reopenResidentPDFs(sp, rel)
		return trashbin.Item{}, err
	}
	return it, nil
}

// restoreDeleted puts the item back in its space, numbered when its name
// is taken, and opens it when it is a document of the active space.
func (a *App) restoreDeleted(it trashbin.Item) {
	sp := a.state.Get(it.Space)
	if sp == nil {
		a.notify("「%s」所在的空间「%s」已从 FreeFolio 移除，无法恢复", it.Name(), it.SpaceName)
		return
	}
	rel, err := a.bin.Restore(it, sp.Root)
	if err != nil {
		a.notify("恢复「%s」失败；%v", it.Name(), err)
		return
	}
	a.trashView.reload()
	if sp == a.state.ActiveSpace() {
		a.refreshTree()
		if dir := path.Dir(rel); dir != "." {
			sp.SetExpanded(dir, true)
		}
		if vault.IsDocument(rel) {
			a.trashView.close()
			a.open(rel)
		}
	}
	a.notify("已恢复「%s」到 %s / %s", path.Base(rel), sp.Name, strings.TrimSuffix(rel, "/"+path.Base(rel)))
}
