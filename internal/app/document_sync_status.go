package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/OUBIGFA/FreeFolio/internal/cloudsync"
	"github.com/OUBIGFA/FreeFolio/internal/gitsync"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/egoist/mygo/ui"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"
)

type documentSyncHost interface {
	appConfig() Config
	activeDocument() *document
	backgroundResult(func() func())
	openSettings(string)
	sidebarSyncMenu(*ui.Menu)
}
type documentSyncPanel struct {
	host       documentSyncHost
	open, busy bool
	forDoc     *document
	rows       []syncStatusRow
	err        string
	next       time.Time
}
type syncStatusRow struct {
	service, state, hash string
	checked              time.Time
}

func receiptState(expected, confirmed string, conflict, skipped bool, runError string) string {
	if conflict {
		return i18n.T("存在冲突")
	}
	if skipped {
		return i18n.T("本次已跳过")
	}
	if runError != "" {
		return i18n.T("同步失败")
	}
	if confirmed == "" {
		return i18n.T("尚未核实")
	}
	if expected != confirmed {
		return i18n.T("等待同步")
	}
	return i18n.T("当前版本已获远端确认")
}

func (s *documentSyncPanel) refresh(d *document) {
	if s.busy || d == nil {
		return
	}
	s.busy, s.forDoc = true, d
	s.rows = nil
	cfg := s.host.appConfig()
	sp := *d.space
	rel := d.rel
	h := sha256.Sum256([]byte(d.diskText))
	hash := hex.EncodeToString(h[:])
	s.host.backgroundResult(func() func() {
		var rows []syncStatusRow
		var problems []error
		cloud, err := cloudsync.LoadConfig(cfg.ConfigDir)
		if err != nil {
			problems = append(problems, err)
		} else if cloud.Enabled && cloud.Spaces[sp.ID] != "" {
			for _, provider := range cloud.ActiveProviders() {
				c := cloud
				c.Provider = provider
				r, e := cloudsync.ReadReceipt(c, cloudsync.Space{ID: sp.ID, Root: sp.Root, Remote: c.Spaces[sp.ID]}, filepath.Join(cfg.ConfigDir, "sync-state"))
				state := receiptState(hash, r.Files[rel], slices.Contains(r.Conflicts, rel), slices.Contains(r.Skipped, rel), r.Error)
				if cloudsync.Excluded(rel) {
					state = i18n.T("已排除同步")
				}
				if e != nil && !errors.Is(e, os.ErrNotExist) {
					problems = append(problems, e)
					state = i18n.T("尚未核实")
				}
				rows = append(rows, syncStatusRow{cloudProviderName(provider), state, r.Files[rel], r.Checked})
			}
		}
		git, err := gitsync.LoadConfig(cfg.ConfigDir)
		if err != nil {
			problems = append(problems, err)
		} else if c := git.Spaces[sp.ID]; c != nil && c.Enabled {
			r, e := gitsync.ReadReceipt(filepath.Join(cfg.ConfigDir, "git-sync-state"), sp.Root, c.Binding)
			state := receiptState(hash, r.Files[rel], false, false, r.Error)
			if excluded, e := gitsync.ManagedExcluded(sp.Root, rel); e != nil {
				problems = append(problems, e)
			} else if excluded {
				state = i18n.T("已排除同步")
			}
			if e != nil && !errors.Is(e, os.ErrNotExist) {
				problems = append(problems, e)
				state = i18n.T("尚未核实")
			}
			rows = append(rows, syncStatusRow{"GitHub", state, r.Files[rel], r.Checked})
		}
		return func() {
			s.busy = false
			if s.forDoc != d {
				return
			}
			s.rows = rows
			s.err = ""
			if err := errors.Join(problems...); err != nil {
				s.err = err.Error()
			}
		}
	})
}

func (s *documentSyncPanel) show(d *document) {
	if d == nil || d.space.IsExternal() {
		return
	}
	s.open = true
	s.next = time.Time{}
	s.refresh(d)
}

func (s *documentSyncPanel) button(c *ui.Context, d *document) {
	if d == nil || d.space.IsExternal() {
		return
	}
	t := c.Theme()
	b := quietButton(c, "document-sync", func(b ui.Element) ui.Element {
		ink := t.Text.Alpha(0.38)
		if s.open {
			ink = t.Accent
			b.Background(navigationFill(t))
		} else if b.Hovered() {
			ink = t.Text.Alpha(0.80)
		}
		return b.Size(30, 30).Padding(0).Center().KeepFocus().
			Label(i18n.T("同步状态")).Tooltip(i18n.T("同步状态")).
			Children(func() { ui.Icon(c, settingsIcons["cloud"]).FontSize(15).TextColor(ink) })
	})
	if b.Clicked() {
		s.show(d)
	}
}

func syncStatusColor(t *ui.Theme, state string) ui.Color {
	switch state {
	case i18n.T("当前版本已获远端确认"):
		return t.Success
	case i18n.T("同步失败"), i18n.T("存在冲突"):
		return t.Danger
	case i18n.T("等待同步"), i18n.T("本次已跳过"):
		return t.Warning
	default:
		return t.TextMuted
	}
}

func (s *documentSyncPanel) view(c *ui.Context) {
	if !s.open {
		return
	}
	d := s.host.activeDocument()
	if d == nil {
		s.open = false
		return
	}
	if !s.busy && (!c.Now().Before(s.next) || s.forDoc != d) {
		s.next = c.Now().Add(5 * time.Second)
		s.refresh(d)
	}
	c.After(5 * time.Second)
	ui.Modal(c.Key("document-sync-status"), &s.open, func() {
		t := c.Theme()
		ui.Column(c).Width(440).Padding(24).Gap(16).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T("同步状态")).FontSize(16).FontWeight(600)
				ui.Spacer(c)
				if iconButton(c, "document-sync-close", iconX, i18n.T("关闭"), i18n.T("关闭"), false).Size(28, 28).Clicked() {
					s.open = false
				}
			})
			local, localColor := i18n.T("本机已保存"), t.Success
			if d.dirty() {
				local, localColor = i18n.T("已修改"), t.TextMuted
			}
			if d.saveErr != nil {
				local, localColor = i18n.T("保存失败"), t.Danger
			}
			ui.Row(c).Background(t.Background).Radius(controlRadius).Padding(12, 16).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Text(c, path.Base(d.rel)).FontSize(13).FontWeight(500).SingleLine().MinWidth(0).Shrink(1)
				ui.Spacer(c)
				ui.Text(c, local).FontSize(12).FontWeight(500).TextColor(localColor).NoWrap()
			})
			h := sha256.Sum256([]byte(d.diskText))
			hash := hex.EncodeToString(h[:])
			rows := s.rows
			if s.forDoc != d {
				rows = nil
			}
			switch {
			case s.busy && len(rows) == 0:
				ui.Row(c).Background(t.Background).Radius(controlRadius).Padding(12, 16).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Spinner(c)
				})
			case len(rows) > 0:
				ui.Column(c).Background(t.Background).Radius(controlRadius).Padding(4, 16).Children(func() {
					for i, row := range rows {
						if i > 0 {
							ui.Box(c).Height(1).Background(separator(t))
						}
						state := row.state
						if row.state == i18n.T("当前版本已获远端确认") && (d.dirty() || row.hash != "" && row.hash != hash) {
							state = i18n.T("等待同步")
						}
						ui.Row(c).Padding(12, 0).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Gap(4).MinWidth(0).Shrink(1).Children(func() {
								ui.Text(c, row.service).FontSize(14).FontWeight(500)
								if !row.checked.IsZero() {
									ui.Text(c, row.checked.Local().Format("2006-01-02 15:04:05")).FontSize(12).TextColor(t.TextMuted)
								}
							})
							ui.Spacer(c)
							ui.Text(c, state).FontSize(12).FontWeight(500).TextColor(syncStatusColor(t, state)).NoWrap()
						})
					}
				})
			default:
				ui.Box(c).Background(t.Background).Radius(controlRadius).Padding(12, 16).Children(func() {
					ui.Text(c, i18n.T("此空间未启用同步")).FontSize(13).TextColor(t.TextMuted)
				})
			}
			if s.err != "" {
				ui.Box(c).Background(t.Danger.Alpha(0.10)).Radius(controlRadius).Padding(12, 16).Children(func() {
					ui.Text(c, s.err).FontSize(13).TextColor(t.Danger)
				})
			}
			ui.Text(c, i18n.T("远端确认不代表另一台设备已下载")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if quietButton(c, "document-sync-cloud", func(b ui.Element) ui.Element {
					return b.Padding(6, 12).Radius(controlRadius).Children(func() {
						ui.Text(c, i18n.T("云端同步")).FontSize(13).TextColor(t.TextMuted)
					})
				}).Clicked() {
					s.open = false
					s.host.openSettings(tabCloud)
				}
				if quietButton(c, "document-sync-git", func(b ui.Element) ui.Element {
					return b.Padding(6, 12).Radius(controlRadius).Children(func() {
						ui.Text(c, i18n.T("GitHub 同步")).FontSize(13).TextColor(t.TextMuted)
					})
				}).Clicked() {
					s.open = false
					s.host.openSettings(tabGit)
				}
				ui.Spacer(c)
				ui.Button(c, i18n.T("立即同步")).Menu(s.host.sidebarSyncMenu)
			})
		})
	})
}
