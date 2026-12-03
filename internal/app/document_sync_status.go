package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/cloudsync"
	"github.com/OUBIGFA/FreeFolio/internal/gitsync"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/egoist/mygo/ui"
	"os"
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

func (s *documentSyncPanel) button(c *ui.Context, d *document) {
	if d == nil || d.space.IsExternal() {
		return
	}
	if ui.Button(c.Key("document-sync"), i18n.T("同步状态")).FontSize(11).KeepFocus().Clicked() {
		s.open = true
		s.next = time.Time{}
		s.refresh(d)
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
		ui.Column(c).Width(460).Padding(24).Gap(16).Children(func() {
			ui.Text(c, i18n.T("同步状态")).FontSize(17).FontWeight(600)
			local := i18n.T("本机已保存")
			if d.dirty() {
				local = i18n.T("已修改")
			}
			if d.saveErr != nil {
				local = i18n.T("保存失败")
			}
			ui.Text(c, local)
			if s.busy {
				ui.Spinner(c)
			}
			h := sha256.Sum256([]byte(d.diskText))
			hash := hex.EncodeToString(h[:])
			rows := s.rows
			if s.forDoc != d {
				rows = nil
			}
			for _, row := range rows {
				state := row.state
				if row.state == i18n.T("当前版本已获远端确认") && (d.dirty() || row.hash != "" && row.hash != hash) {
					state = i18n.T("等待同步")
				}
				ui.Text(c, row.service+" · "+state)
				if !row.checked.IsZero() {
					ui.Text(c, fmt.Sprintf("%s", row.checked.Local().Format("2006-01-02 15:04:05"))).TextColor(c.Theme().TextMuted)
				}
			}
			if len(s.rows) == 0 && !s.busy {
				ui.Text(c, i18n.T("此空间未启用同步"))
			}
			if s.err != "" {
				ui.Text(c, s.err).TextColor(c.Theme().Danger)
			}
			ui.Text(c, i18n.T("远端确认不代表另一台设备已下载")).FontSize(12).TextColor(c.Theme().TextMuted)
			ui.Row(c).Gap(12).Children(func() {
				ui.Button(c, i18n.T("立即同步")).Menu(s.host.sidebarSyncMenu)
				if ui.Button(c, i18n.T("云端同步")).Clicked() {
					s.open = false
					s.host.openSettings(tabCloud)
				}
				if ui.Button(c, i18n.T("GitHub 同步")).Clicked() {
					s.open = false
					s.host.openSettings(tabGit)
				}
				if ui.Button(c, i18n.T("关闭")).Clicked() {
					s.open = false
				}
			})
		})
	})
}
