package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/cloudsync"
	"github.com/OUBIGFA/FreeFolio/internal/gitsync"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type documentSyncHost interface {
	appConfig() Config
	activeDocument() *document
	backgroundResult(func() func())
	documentSyncService(spaceID string) string
	documentGitPlan(id string) string
	openDocumentGitSettings(id string)
	openSettings(string)
	sidebarSyncMenu(*ui.Menu)
}
type documentSyncPanel struct {
	host       documentSyncHost
	open, busy bool
	popup      appFloatingState
	results    ui.ScrollState
	forDoc     *document
	forRel     string
	rows       []syncStatusRow
	err        string
	next       time.Time
}
type syncStatusRow struct {
	service, state, hash string
	checked              time.Time
	problem              string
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
	s.busy = true
	// Keep even an empty result mounted while rechecking the same file.
	if s.forDoc != d || s.forRel != d.rel {
		s.forDoc, s.forRel, s.rows, s.err = d, d.rel, nil, ""
	}
	cfg := s.host.appConfig()
	sp := *d.space
	rel := d.rel
	h := sha256.Sum256([]byte(d.diskText))
	hash := hex.EncodeToString(h[:])
	s.host.backgroundResult(func() func() {
		rows := make([]syncStatusRow, 0, 3)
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
				rows = append(rows, syncStatusRow{service: cloudProviderName(provider), state: state, hash: r.Files[rel], checked: r.Checked})
			}
		}
		git, err := gitsync.LoadConfig(cfg.ConfigDir)
		if err != nil {
			problems = append(problems, err)
		} else if c := git.Spaces[sp.ID]; c != nil && c.Enabled {
			r, e := gitsync.ReadReceipt(filepath.Join(cfg.ConfigDir, "git-sync-state"), sp.Root, c.Binding)
			state := receiptState(hash, r.Files[rel], slices.Contains(r.Conflicts, rel), false, "")
			problem := r.Error
			if excluded, e := gitsync.ManagedExcluded(sp.Root, rel); e != nil {
				problems = append(problems, e)
			} else if excluded {
				state = i18n.T("已排除同步")
				problem = ""
			}
			if e != nil && !errors.Is(e, os.ErrNotExist) {
				problems = append(problems, e)
				state = i18n.T("尚未核实")
				problem = ""
			}
			rows = append(rows, syncStatusRow{service: "GitHub", state: state, hash: r.Files[rel], checked: r.Checked, problem: problem})
		}
		return func() {
			s.busy = false
			if s.forDoc != d || d.rel != rel {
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
}

func (s *documentSyncPanel) button(c *ui.Context, d *document) {
	if d == nil || d.space.IsExternal() {
		return
	}
	b := iconButton(c, "document-sync", iconDocSync, i18n.T("同步状态"), i18n.T("同步状态"), false).KeepFocus()
	if s.open {
		t := c.Theme()
		b.Background(navigationFill(t)).TextColor(t.Accent)
	}
	if b.Clicked() {
		s.show(d)
	}
}

func syncStatusBadge(c *ui.Context, text string, tone ui.Color) ui.Element {
	t := c.Theme()
	bg := t.SurfaceHover
	if tone != t.TextMuted {
		bg = tone.Alpha(0.12)
	}
	return ui.Box(c).Padding(4, 8).Radius(999).Background(bg).Shrink(0).Children(func() {
		ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(tone).NoWrap()
	})
}

func syncServiceIcon(service string) *ui.SVG {
	if service == "GitHub" {
		return iconGitBranch
	}
	return settingsIcons["cloud"]
}

func syncStatusColor(t *ui.Theme, state string) ui.Color {
	switch state {
	case i18n.T("当前版本已获远端确认"):
		return t.Success
	case i18n.T("同步失败"), i18n.T("存在冲突"):
		return t.Danger
	case i18n.T("正在同步"):
		return t.Accent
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
	if d == nil || d.space.IsExternal() {
		s.open = false
		return
	}
	if !s.busy && (!c.Now().Before(s.next) || s.forDoc != d || s.forRel != d.rel) {
		s.next = c.Now().Add(5 * time.Second)
		s.refresh(d)
	}
	if !s.busy {
		c.After(s.next.Sub(c.Now()))
	}
	active := s.host.documentSyncService(d.space.ID)
	t := c.Theme()
	w, h := c.Size()
	styledFloatingModal(c, "document-sync-status", &s.open, &s.popup, func(drag func(string, func()), pin func(string)) {
		width := min(740, max(240, w-64))
		ui.Column(c.Key("document-sync-body")).Width(width).MaxHeight(max(220, h-64)).Gap(12).Children(func() {
			ui.Row(c.Key("document-sync-head")).Shrink(0).AlignItems(ui.Center).Gap(12).Children(func() {
				drag("document-sync-drag", func() {
					ui.Box(c).Size(24, 24).Shrink(0).Center().Children(func() {
						ui.Icon(c, iconDocSync).FontSize(17).TextColor(t.TextMuted)
					})
					ui.Text(c, i18n.T("同步状态")).FontSize(16).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
				})
				pin("document-sync-pin")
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
			breadcrumb := d.space.Name
			if dir := path.Dir(d.rel); dir != "." {
				breadcrumb += " / " + strings.ReplaceAll(dir, "/", " / ")
			}
			ui.Row(c.Key("document-sync-local")).Background(t.Surface).Radius(12).Padding(12, 16).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Box(c).Size(24, 24).Shrink(0).Center().Children(func() {
					ui.Icon(c, iconFile).FontSize(16).TextColor(t.TextMuted)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, path.Base(d.rel)).FontSize(14).FontWeight(600).SingleLine().MinWidth(0).Tooltip(d.shownPath())
					ui.Text(c, breadcrumb).FontSize(12).TextColor(t.TextMuted).SingleLine().MinWidth(0)
				})
				badge := syncStatusBadge(c, local, localColor)
				if d.saveErr != nil {
					badge.Tooltip(errText(d.saveErr))
				}
			})
			hSum := sha256.Sum256([]byte(d.diskText))
			hash := hex.EncodeToString(hSum[:])
			rows, problem := s.rows, s.err
			if s.forDoc != d || s.forRel != d.rel {
				rows, problem = nil, ""
			}
			ui.Scroll(c.Key("document-sync-results")).MaxHeight(max(88, h-254)).MinHeight(0).
				TrackScroll(&s.results).MarginEnd(-scrollbarGutter).Padding(0, scrollbarGutter, 4, 0).Gap(12).Children(func() {
				ui.Column(c.Key("document-sync-services")).Shrink(0).Background(t.Surface).Radius(12).Clip().Children(func() {
					switch {
					case s.busy && rows == nil:
						ui.Row(c.Key("document-sync-loading")).Padding(16, 16).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Spinner(c).TextColor(t.Accent)
							ui.Text(c, i18n.T("正在核实同步状态")).FontSize(13).TextColor(t.TextMuted)
						})
					case len(rows) > 0:
						for i, row := range rows {
							if i > 0 {
								ui.Box(c).PaddingX(16).Children(func() { settingsSeparator(c) })
							}
							state := row.state
							if row.service == active && state != i18n.T("已排除同步") {
								state = i18n.T("正在同步")
							} else if state == i18n.T("当前版本已获远端确认") && (d.dirty() || row.hash != "" && row.hash != hash) {
								state = i18n.T("等待同步")
							}
							ui.Row(c.Key("service-"+row.service)).Padding(12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
								ui.Box(c).Size(24, 24).Shrink(0).Center().Children(func() {
									ui.Icon(c, syncServiceIcon(row.service)).FontSize(16).TextColor(t.TextMuted)
								})
								ui.Column(c).Grow(1).MinWidth(0).MinHeight(42).Justify(ui.Center).Gap(4).Children(func() {
									ui.Text(c, row.service).FontSize(14).FontWeight(500).SingleLine()
									ui.Row(c).Wrap().Gap(12).Children(func() {
										if !row.checked.IsZero() {
											ui.Text(c, row.checked.Local().Format(time.DateTime)).FontSize(12).TextColor(t.TextMuted).SingleLine()
										}
										if row.service == "GitHub" && state != i18n.T("已排除同步") && state != i18n.T("正在同步") {
											if plan := s.host.documentGitPlan(d.space.ID); plan != "" {
												ui.Text(c, plan).FontSize(12).TextColor(t.TextMuted)
											}
										}
									})
								})
								syncStatusBadge(c, state, syncStatusColor(t, state))
							})
						}
					default:
						ui.Row(c.Key("document-sync-empty")).Padding(16, 16).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Size(24, 24).Shrink(0).Center().Children(func() {
								ui.Icon(c, iconInfo).FontSize(16).TextColor(t.TextMuted)
							})
							ui.Text(c, i18n.T("此空间未启用同步")).FontSize(13).TextColor(t.TextMuted)
						})
					}
				})
				for _, row := range rows {
					if row.problem != "" && row.service != active {
						modalBanner(c, "document-sync-problem-"+row.service, row.service+" · "+row.problem, "danger", nil)
					}
				}
				if problem != "" {
					modalBanner(c, "document-sync-error", problem, "danger", nil)
				}
			})
			ui.Row(c.Key("document-sync-note")).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconInfo).FontSize(14).TextColor(t.TextMuted).Shrink(0)
				ui.Text(c, i18n.T("远端确认不代表另一台设备已下载")).FontSize(12).TextColor(t.TextMuted).LineHeight(1.4).Grow(1).MinWidth(0)
			})
			ui.Row(c.Key("document-sync-actions")).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
				if chrome.Button(c.Key("document-sync-cloud"), i18n.T("云端同步")).Clicked() {
					s.open = false
					s.host.openSettings(tabCloud)
				}
				if chrome.Button(c.Key("document-sync-git"), i18n.T("GitHub 同步")).Clicked() {
					s.open = false
					s.host.openDocumentGitSettings(d.space.ID)
				}
				ui.Spacer(c)
				label := i18n.T("立即同步")
				if active != "" {
					label = i18n.T("正在同步")
				}
				syncNow := chrome.PrimaryButton(c.Key("document-sync-now"), "").Label(label).Role(ui.RoleMenuButton).MinWidth(104).Children(func() {
					ui.Text(c, label).SingleLine()
					ui.Icon(c, iconChevronDown).FontSize(13)
				})
				chrome.Menu(c, syncNow, s.host.sidebarSyncMenu)
			})
		})
	})
}
