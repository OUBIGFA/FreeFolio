package app

import (
	"context"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/spacebackup"
	"github.com/egoist/mygo"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type backupHost interface {
	preferences() *prefs.Prefs
	savePrefs()
	spaces() *space.State
	navigationSpace() *space.Space
	backgroundResult(func() func())
	mainWindow() *mygo.Window
	trashItem(string) error
	flushForTask() bool
	notify(string, ...any)
}
type backupPanel struct {
	host                                                      backupHost
	open, busy, encrypt                                       bool
	popup                                                     appFloatingState
	directory, password, source, parent, err, result, spaceID string
	files                                                     []string
	plan                                                      *spacebackup.Plan
	cancel                                                    context.CancelFunc
	next                                                      time.Time
}

func (p *backupPanel) show() {
	p.open = true
	p.directory = p.host.preferences().BackupDirectory
	p.encrypt = p.host.preferences().BackupEncrypted
	if sp := p.host.navigationSpace(); sp != nil {
		p.spaceID = sp.ID
	}
	p.scan()
}
func (p *backupPanel) scan() {
	dir := p.directory
	if dir == "" {
		p.files = nil
		return
	}
	p.host.backgroundResult(func() func() {
		entries, err := os.ReadDir(dir)
		var files []string
		if err == nil {
			for _, entry := range entries {
				if !entry.IsDir() && strings.HasPrefix(entry.Name(), "FreeFolio-") && (strings.HasSuffix(entry.Name(), ".zip") || strings.HasSuffix(entry.Name(), ".ffbackup")) {
					files = append(files, filepath.Join(dir, entry.Name()))
				}
			}
			slices.Sort(files)
			slices.Reverse(files)
		}
		return func() {
			p.files = files
			if err != nil && !os.IsNotExist(err) {
				p.err = err.Error()
			}
		}
	})
}
func (p *backupPanel) choose(which string) {
	win := p.host.mainWindow()
	if win == nil {
		return
	}
	go func() {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: i18n.T("选择备份或恢复位置"), Directory: which != "source", CreateDirectories: which != "source"})
		windowUpdate(win)(func() {
			if err != nil {
				p.err = err.Error()
				return
			}
			if len(files) == 0 {
				return
			}
			switch which {
			case "source":
				p.source = files[0]
				p.plan = nil
			case "parent":
				p.parent = files[0]
			default:
				p.directory = files[0]
				p.scan()
			}
		})
	}()
}
func (p *backupPanel) create(automatic bool) {
	if p.busy {
		return
	}
	sp := p.host.spaces().Get(p.spaceID)
	if sp == nil || sp.IsExternal() {
		p.err = i18n.T("请选择备份空间")
		return
	}
	if p.directory == "" {
		p.err = i18n.T("请选择备份目录")
		return
	}
	if p.encrypt && p.password == "" {
		p.err = i18n.T("请输入备份密码，自动备份已等待")
		if automatic {
			p.host.notify("请输入备份密码，自动备份已等待")
		}
		return
	}
	if !automatic && !p.host.flushForTask() {
		return
	}
	password := ""
	if p.encrypt {
		password = p.password
	}
	root, dir, name, keep := sp.Root, p.directory, sp.Name, p.host.preferences().BackupKeep
	if keep < 1 {
		keep = 10
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.busy = true
	p.err = ""
	p.host.backgroundResult(func() func() {
		file, err := spacebackup.Create(ctx, root, dir, name, password)
		var expired []string
		if err == nil {
			expired, err = spacebackup.Expired(root, dir, keep)
		}
		return func() {
			cancel()
			p.cancel = nil
			p.busy = false
			if err != nil {
				p.err = err.Error()
				if automatic {
					p.host.notify("自动备份失败：%s", err.Error())
				}
				return
			}
			p.result = file
			for _, old := range expired {
				if e := p.host.trashItem(old); e != nil {
					p.err = e.Error()
					break
				}
			}
			p.scan()
		}
	})
}
func (p *backupPanel) inspect() {
	if p.busy || p.source == "" {
		return
	}
	source, password := p.source, p.password
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.busy = true
	p.err = ""
	p.host.backgroundResult(func() func() {
		plan, err := spacebackup.Inspect(ctx, source, password)
		return func() {
			cancel()
			p.cancel = nil
			p.busy = false
			if err != nil {
				p.err = err.Error()
				p.plan = nil
			} else {
				p.plan = plan
			}
		}
	})
}
func (p *backupPanel) restore() {
	if p.busy || p.plan == nil || p.parent == "" {
		return
	}
	plan, parent := p.plan, p.parent
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.busy = true
	p.err = ""
	p.host.backgroundResult(func() func() {
		dest, err := plan.Restore(ctx, parent)
		return func() {
			cancel()
			p.cancel = nil
			p.busy = false
			p.result = dest
			if err != nil {
				p.err = err.Error()
			} else {
				p.plan = nil
			}
		}
	})
}
func (p *backupPanel) tick(c *ui.Context) {
	pr := p.host.preferences()
	if pr.BackupDays <= 0 {
		p.next = time.Time{}
		return
	}
	if p.next.IsZero() {
		p.next, _ = time.Parse(time.RFC3339, pr.BackupNext)
		if p.next.IsZero() {
			p.next = c.Now().Add(time.Duration(pr.BackupDays) * 24 * time.Hour)
			pr.BackupNext = p.next.Format(time.RFC3339)
			p.host.savePrefs()
		}
	}
	if !c.Now().Before(p.next) && !p.busy {
		p.directory = pr.BackupDirectory
		p.spaceID = pr.BackupSpace
		p.encrypt = pr.BackupEncrypted
		p.create(true)
		p.next = c.Now().Add(time.Duration(pr.BackupDays) * 24 * time.Hour)
		pr.BackupNext = p.next.Format(time.RFC3339)
		p.host.savePrefs()
	}
	c.After(max(time.Second, min(time.Minute, p.next.Sub(c.Now()))))
}
func (p *backupPanel) view(c *ui.Context) {
	if !p.open {
		return
	}
	w, h := c.Size()
	t := c.Theme()
	scheduleChoices := []struct {
		days  int
		label string
	}{{0, "关闭"}, {1, "每天"}, {7, "每周"}, {30, "每月"}}
	scheduleLabel := i18n.T("关闭")
	for _, v := range scheduleChoices {
		if v.days == p.host.preferences().BackupDays {
			scheduleLabel = i18n.T(v.label)
			break
		}
	}
	keepCount := p.host.preferences().BackupKeep
	if keepCount < 1 {
		keepCount = 10
	}
	styledFloatingModal(c, "space-backup", &p.open, &p.popup, func(drag func(string, func()), pin func(string)) {
		ui.Column(c).Width(min(760, max(240, w-88))).MaxHeight(max(220, h-88)).Gap(16).Children(func() {
			modalHeader(c, "backup-head", iconFileArchive, i18n.T("空间备份与恢复"), drag, pin, nil, func() { p.open = false })
			ui.Scroll(c.Key("body")).Grow(1).MinHeight(0).PaddingEnd(scrollbarGutter).Gap(12).Children(func() {
				modalCard(c, "backup-create-card").Children(func() {
					ui.Text(c, i18n.T("备份")).FontSize(14).FontWeight(600)
					spaceLabel := i18n.T("备份空间")
					if sp := p.host.spaces().Get(p.spaceID); sp != nil {
						spaceLabel = sp.Name
					}
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Text(c, i18n.T("备份空间")).FontSize(14).Grow(1)
						chrome.MenuButton(c.Key("space"), spaceLabel, func(m *ui.Menu) {
							for _, sp := range p.host.spaces().Spaces {
								if !sp.IsExternal() && m.Item(sp.Name).Checked(p.spaceID == sp.ID).Chosen() {
									p.spaceID = sp.ID
								}
							}
						}).Label(i18n.T("备份空间"))
					})
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						chrome.TextInput(c.Key("directory"), &p.directory).Label(i18n.T("备份目录")).Placeholder(i18n.T("备份目录")).Grow(1).MinWidth(0)
						if chrome.Button(c, i18n.T("选择目录")).Shrink(0).Clicked() {
							p.choose("directory")
						}
					})
					chrome.InlineSwitch(c.Key("encrypted"), &p.encrypt, i18n.T("使用密码加密备份"))
					if p.encrypt {
						chrome.TextInput(c.Key("password"), &p.password).Password().Label(i18n.T("备份密码")).Placeholder(i18n.T("备份密码"))
						ui.Text(c, i18n.T("密码仅在本次运行期间保留，重启后需重新输入")).FontSize(12).TextColor(t.TextMuted)
					}
					settingsSeparator(c)
					ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
						chrome.MenuButton(c.Key("schedule"), i18n.T("自动备份")+" · "+scheduleLabel, func(m *ui.Menu) {
							for _, v := range scheduleChoices {
								if m.Item(i18n.T(v.label)).Checked(p.host.preferences().BackupDays == v.days).Chosen() {
									pr := p.host.preferences()
									pr.BackupDays = v.days
									pr.BackupDirectory = p.directory
									pr.BackupSpace = p.spaceID
									pr.BackupEncrypted = p.encrypt
									p.next = time.Time{}
									pr.BackupNext = ""
									p.host.savePrefs()
								}
							}
						}).Label(i18n.T("自动备份"))
						chrome.MenuButton(c.Key("retention"), fmt.Sprintf(i18n.T("保留 %d 份"), keepCount), func(m *ui.Menu) {
							for _, n := range []int{5, 10, 20, 50} {
								if m.Item(fmt.Sprint(n)).Checked(keepCount == n).Chosen() {
									p.host.preferences().BackupKeep = n
									p.host.savePrefs()
								}
							}
						}).Label(i18n.T("保留备份数"))
						ui.Spacer(c)
						if chrome.PrimaryButton(c, i18n.T("立即备份")).Disabled(p.busy).Clicked() {
							pr := p.host.preferences()
							pr.BackupDirectory = p.directory
							pr.BackupSpace = p.spaceID
							pr.BackupEncrypted = p.encrypt
							p.host.savePrefs()
							p.create(false)
						}
					})
					ui.Text(c, i18n.T("自动备份仅包含已保存文件，应用退出后不运行")).FontSize(12).TextColor(t.TextMuted)
				})
				modalCard(c, "backup-restore-card").Children(func() {
					ui.Text(c, i18n.T("恢复")).FontSize(14).FontWeight(600)
					if len(p.files) == 0 {
						ui.Text(c, i18n.T("尚无备份")).FontSize(13).TextColor(t.TextMuted)
					} else {
						ui.Scroll(c.Key("backups")).Height(min(120, float32(len(p.files)*36-4))).PaddingEnd(scrollbarGutter).Gap(4).Children(func() {
							for _, file := range p.files {
								row := ui.ButtonBase(c.Key(file)).Height(32).Padding(0, 8).Radius(controlRadius).
									Gap(8).AlignItems(ui.Center).Justify(ui.Start).Focusable().Cursor(ui.CursorPointer).Label(filepath.Base(file)).Tooltip(file)
								if p.source == file {
									row.Background(t.Accent.Alpha(0.10))
								} else if row.Hovered() {
									row.Background(t.SurfaceHover)
								}
								row.Children(func() {
									ui.Icon(c, iconFile).FontSize(14).TextColor(t.TextMuted).Shrink(0)
									ui.Text(c, filepath.Base(file)).FontSize(13).SingleLine().Grow(1).MinWidth(0)
								})
								if row.Clicked() {
									p.source = file
									p.inspect()
								}
							}
						})
					}
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						chrome.TextInput(c.Key("source"), &p.source).Label(i18n.T("备份文件")).Placeholder(i18n.T("备份文件")).Grow(1).MinWidth(0)
						if chrome.Button(c, i18n.T("选择备份")).Shrink(0).Clicked() {
							p.choose("source")
						}
						if chrome.Button(c, i18n.T("检查并预览")).Disabled(p.busy).Shrink(0).Clicked() {
							p.inspect()
						}
					})
					if p.plan != nil {
						settingsSeparator(c)
						ui.Text(c, fmt.Sprintf(i18n.T("已校验 %d 个文件，恢复到新文件夹"), len(p.plan.Files))).FontSize(13).FontWeight(500)
						ui.Scroll(c.Key("manifest")).Height(100).PaddingEnd(scrollbarGutter).Gap(4).Children(func() {
							for _, file := range p.plan.Files {
								ui.Text(c, fmt.Sprintf("%s · %d B", file.Path, file.Size)).FontSize(12).TextColor(t.TextMuted).SingleLine()
							}
						})
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							chrome.TextInput(c.Key("parent"), &p.parent).Label(i18n.T("恢复位置")).Placeholder(i18n.T("恢复位置")).Grow(1).MinWidth(0)
							if chrome.Button(c, i18n.T("选择恢复位置")).Shrink(0).Clicked() {
								p.choose("parent")
							}
							if chrome.PrimaryButton(c, i18n.T("恢复到新文件夹")).Disabled(p.busy || p.parent == "").Shrink(0).Clicked() {
								p.restore()
							}
						})
					}
				})
				if p.result != "" {
					modalBanner(c, "backup-result", p.result, "success", func() {
						if chrome.Button(c, i18n.T("打开结果位置")).Height(28).Clicked() {
							target := p.result
							if info, err := os.Stat(target); err == nil && !info.IsDir() {
								target = filepath.Dir(target)
							}
							mygo.Shell.OpenPath(target)
						}
					})
				}
				if p.err != "" {
					modalBanner(c, "backup-err", p.err, "danger", nil)
				}
			})
			ui.Row(c).Shrink(0).Gap(12).AlignItems(ui.Center).Children(func() {
				if p.busy {
					ui.Spinner(c).TextColor(t.Accent)
					ui.Text(c, i18n.T("正在处理备份")).FontSize(13).TextColor(t.TextMuted)
					ui.Spacer(c)
					if chrome.Button(c, i18n.T("取消")).Clicked() && p.cancel != nil {
						p.cancel()
					}
				} else {
					ui.Spacer(c)
					if chrome.Button(c, i18n.T("关闭")).Clicked() {
						p.open = false
					}
				}
			})
		})
	})
}
