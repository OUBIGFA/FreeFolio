package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/cloudsync"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/trashbin"
	"github.com/egoist/mygo"
)

type cloudGuard struct {
	space, rel string
	reply      chan error
}
type cloudOutcome struct {
	result     cloudsync.Result
	err        error
	probe      bool
	conflicts  []cloudConflict
	recovery   *cloudRecoveryTarget
	onlySpace  string
	onlyTarget string
}

// Recovery is bound to the failed space and destination, so editing settings
// cannot turn an old failure into authorization to overwrite another folder.
type cloudRecoveryTarget struct {
	space, name, root, remote, target string
}
type cloudConflict struct {
	space, name string
	target      string
	detail      cloudsync.Conflict
}
type cloudProgress struct {
	spaceID, service, space string
	detail                  cloudsync.Progress
}

// cloudHost is what cloud sync needs from the window.
type cloudHost interface {
	appConfig() Config
	checkDisk()
	clock() time.Time
	flushForTask() bool
	gitBusy() bool
	syncReceiptsChanged()
	sidebarGitSyncItem(m *ui.Menu) bool
	invalidateResolvedImages()
	openSettings(tab string)
	refreshSearch()
	refreshTree()
	residentDocument(id, rel string) *document
	residentDocuments() []*document
	spaceGlyph(c *ui.Context, emoji, symbol, image, name string, size float32, color ui.Color) ui.Element
	spaces() *space.State
	trashBinDir() string
	trashItem(p string) error
	withDocument(d *document, fn func())
}

type cloudState struct {
	host cloudHost
	// scheduleMore and safetyMore show the less used rows of the schedule
	// and safety cards (settingsDisclosure).
	scheduleMore, safetyMore   bool
	config                     cloudsync.Config
	broken                     bool
	message                    string
	failed, busy               bool
	cancel                     context.CancelFunc
	done                       chan cloudOutcome
	guards                     chan cloudGuard
	next, due, last            time.Time
	day                        string
	count, retries             int
	started                    bool
	conflicts                  []cloudConflict
	resolve                    map[string]map[string]cloudsync.Resolution
	resolveTarget              string
	progress                   *atomic.Pointer[cloudProgress]
	activeSpace, activeService string
	lastError                  error
	recheck                    bool
	recoveryFocus              string

	recovery                    *cloudRecoveryTarget
	reconcile, confirmReconcile string
}

func (cs *cloudState) applyLoadedCloudSync(c cloudsync.Config, err error) {
	cs.config = c
	if err != nil {
		cs.broken = true
		cs.failed = true
		cs.message = fmt.Sprintf(i18n.T("读取同步设置失败：%v"), err)
	}
}

func (cs *cloudState) saveCloudSync() bool {
	if cs.broken {
		cs.message = i18n.T("同步设置无法读取，原文件已保留")
		return false
	}
	if cs.busy {
		return false
	}
	if err := cloudsync.SaveConfig(cs.host.appConfig().ConfigDir, cs.config); err != nil {
		cs.failed = true
		cs.message = err.Error()
		return false
	}
	cs.failed = false
	cs.message = i18n.T("同步设置已保存")
	cs.next = cs.config.Next(cs.host.clock())
	return true
}

// Both entry points persist the switch immediately.
// Keep the previous state on failure so a restart cannot silently undo it.
func (cs *cloudState) setCloudEnabled(enabled bool) {
	previous := cs.config.Enabled
	cs.config.Enabled = enabled
	if !cs.saveCloudSync() {
		cs.config.Enabled = previous
	}
}

func (cs *cloudState) setCloudProviderEnabled(provider string, enabled bool) {
	previous := cs.config.Providers
	providers := cs.config.ActiveProviders()
	if enabled && !slices.Contains(providers, provider) {
		providers = append(providers, provider)
	} else if !enabled {
		providers = slices.DeleteFunc(providers, func(value string) bool { return value == provider })
	}
	if providers == nil {
		providers = []string{}
	}
	cs.config.Providers = providers
	if !cs.saveCloudSync() {
		cs.config.Providers = previous
	}
}

func (cs *cloudState) startCloudSync(probe, manual bool) {
	cs.startCloudSyncFor(probe, manual, "", "")
}

// A sidebar choice scopes this run without changing the saved services or spaces.
func (cs *cloudState) startCloudSyncFor(probe, manual bool, provider, spaceID string) {
	s := cs
	// Explicit decisions belong to this attempt only, including failed preflight
	// and a busy peer. Never let an automatic retry inherit an overwrite.
	reconcile, resolutions, resolveTarget, recheck := s.reconcile, s.resolve, s.resolveTarget, s.recheck
	s.reconcile, s.confirmReconcile, s.resolveTarget = "", "", ""
	s.resolve, s.recheck = nil, false
	if provider != "" {
		// A fresh sidebar action cannot reuse an explicit recovery decision.
		reconcile, resolutions, resolveTarget, recheck = "", nil, "", false
	}
	if !probe && cs.host.gitBusy() {
		// Automatic jobs retain their due time until the other writer finishes.
		if manual {
			cs.failed = true
			cs.message = i18n.T("Git 操作正在执行，请稍后再试")
		}
		return
	}
	if s.busy || s.broken {
		return
	}
	if reconcile != "" && (probe || !manual || !cs.cloudRecoveryValid()) {
		s.failed, s.message = true, i18n.T("同步目标已改变，请先重新同步")
		return
	}
	if !probe && (!s.config.Enabled || !cs.host.flushForTask()) {
		return
	}
	c := s.config
	c.Spaces = maps.Clone(c.Spaces)
	if provider != "" {
		remote, selected := c.Spaces[spaceID]
		if !selected || !slices.Contains(c.ActiveProviders(), provider) {
			return
		}
		c.Provider = provider
		c.Providers = []string{provider}
		c.Spaces = map[string]string{spaceID: remote}
		resolveTarget = c.TargetID()
	}
	if reconcile != "" {
		c.Spaces = map[string]string{s.recovery.space: s.recovery.remote}
	}
	// Connection tests use the visible tab; synchronization visits every enabled
	// service. Explicit conflict/recovery choices remain bound to one target.
	providers := c.ActiveProviders()
	onlyTarget := resolveTarget
	if reconcile != "" {
		onlyTarget = s.recovery.target
	}
	if probe {
		providers = []string{c.Provider}
	}
	var targets []cloudsync.Config
	for _, provider := range providers {
		target := c
		target.Provider = provider
		if onlyTarget == "" || target.TargetID() == onlyTarget {
			targets = append(targets, target)
		}
	}
	if len(targets) == 0 {
		s.failed, s.message = true, i18n.T("请至少启用一个云端同步服务")
		if onlyTarget != "" {
			s.message = i18n.T("同步目标已改变，请先重新同步")
		}
		return
	}
	var spaces []space.Space
	for id := range c.Spaces {
		if sp := cs.host.spaces().Get(id); sp != nil && !sp.IsExternal() {
			spaces = append(spaces, *sp)
		}
	}
	slices.SortFunc(spaces, func(a, b space.Space) int { return strings.Compare(a.ID, b.ID) })
	if !probe && len(spaces) == 0 {
		s.failed = true
		s.message = i18n.T("请至少选择一个同步空间")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(len(targets))*10*time.Minute)
	s.cancel = cancel
	s.busy = true
	s.failed = false
	s.message = i18n.T("正在同步")
	if probe {
		s.message = i18n.T("正在测试连接")
	}
	s.done = make(chan cloudOutcome, 1)
	s.guards = make(chan cloudGuard)
	s.progress = &atomic.Pointer[cloudProgress]{}
	if !probe {
		s.activeSpace, s.activeService = spaces[0].ID, cloudProviderName(targets[0].Provider)
	}
	done, guards := s.done, s.guards
	progress := s.progress
	stateDir := filepath.Join(cs.host.appConfig().ConfigDir, "sync-state")
	bin := trashbin.Bin{Dir: cs.host.trashBinDir()}
	trash := cs.host.trashItem
	if !probe && !manual {
		s.count++
	}
	if !probe {
		// A manual run also satisfies startup sync; do not queue it again on completion.
		s.started = true
	}
	go func() {
		defer cancel()
		out := cloudOutcome{probe: probe, onlyTarget: onlyTarget, onlySpace: spaceID}
		if reconcile != "" {
			out.onlySpace = spaces[0].ID
		}
		if probe {
			out.err = cloudsync.TestConnection(ctx, c)
			done <- out
			return
		}
		for _, c := range targets {
			if ctx.Err() != nil {
				out.err = errors.Join(out.err, ctx.Err())
				break
			}
			for _, sp := range spaces {
				service := cloudProviderName(c.Provider)
				name := service + " · " + sp.Name
				report := func(p cloudsync.Progress) {
					progress.Store(&cloudProgress{sp.ID, service, name, p})
				}
				report(cloudsync.Progress{})
				hooks := cloudsync.Hooks{
					Reconcile: reconcile,
					Recheck:   recheck || len(resolutions[sp.ID]) > 0,
					Merge:     editor.MergeFiles,
					// Keep the latest progress without making the worker wait for a frame.
					Progress: report,
					Resolve:  resolutions[sp.ID],
					BeforeApply: func(rel string) error {
						reply := make(chan error, 1)
						select {
						case guards <- cloudGuard{sp.ID, rel, reply}:
						case <-ctx.Done():
							return ctx.Err()
						}
						select {
						case err := <-reply:
							return err
						case <-ctx.Done():
							return ctx.Err()
						}
					},
					Trash: func(full string) error {
						rel, err := filepath.Rel(sp.Root, full)
						if err != nil {
							return err
						}
						if _, err = bin.Add(sp.ID, sp.Name, sp.Root, filepath.ToSlash(rel), time.Now()); err != nil {
							return err
						}
						return trash(full)
					},
				}
				r, err := cloudsync.Sync(ctx, c, cloudsync.Space{ID: sp.ID, Root: sp.Root, Remote: c.Spaces[sp.ID]}, stateDir, hooks)
				out.result.Uploaded += r.Uploaded
				out.result.Downloaded += r.Downloaded
				out.result.Deleted += r.Deleted
				out.result.Merged += r.Merged
				for _, detail := range r.Details {
					out.conflicts = append(out.conflicts, cloudConflict{space: sp.ID, name: name, target: c.TargetID(), detail: detail})
				}
				for _, rel := range r.Conflicts {
					out.result.Conflicts = append(out.result.Conflicts, name+" / "+rel)
				}
				for _, rel := range r.Skipped {
					out.result.Skipped = append(out.result.Skipped, name+" / "+rel)
				}
				if err != nil {
					// An overwrite action must name the service with the version error,
					// even if another service failed authentication earlier in the run.
					if out.recovery == nil || errors.Is(err, cloudsync.ErrRemoteChanged) && !errors.Is(out.err, cloudsync.ErrRemoteChanged) {
						out.recovery = &cloudRecoveryTarget{sp.ID, name, sp.Root, c.Spaces[sp.ID], c.TargetID()}
					}
					out.err = errors.Join(out.err, fmt.Errorf("%s: %w", name, err))
					break
				}
			}
		}
		done <- out
	}()
}

// cloudTick is the only consumer of worker results. Active editor state is
// checked here, on the UI thread, before a worker replaces a local file.
func (cs *cloudState) cloudTick(c *ui.Context) {
	s := cs
	now := c.Now()
	enabled := s.config.Enabled && (s.config.Providers == nil || len(s.config.Providers) > 0)
	if !s.started {
		// Startup is a one-time launch decision, even when automatic sync is off.
		s.started = true
		if enabled && s.config.Automatic && !s.broken && s.config.SyncOnStart {
			s.due = now.Add(2 * time.Second)
		}
	}
	if !enabled || !s.config.Automatic || s.broken {
		// Turning sync off cancels pending work, so enabling it cannot replay
		// startup, save, retry or overdue scheduled jobs from before the pause.
		s.next = time.Time{}
		s.due = time.Time{}
		s.retries = 0
	}
	if s.busy {
		if s.progress != nil {
			if p := s.progress.Swap(nil); p != nil {
				s.activeSpace, s.activeService = p.spaceID, p.service
				phase := i18n.T("正在检查文件")
				switch p.detail.Phase {
				case "local":
					phase = i18n.T("正在扫描本地文件")
				case "list":
					phase = i18n.T("正在检查云端目录")
				case "verify":
					phase = i18n.T("正在核对云端文件")
				case "upload":
					phase = i18n.T("正在上传文件")
				case "download":
					phase = i18n.T("正在应用云端更改")
				case "merge":
					phase = i18n.T("正在合并文档改动")
				case "delete":
					phase = i18n.T("正在同步删除")
				}
				s.message = phase + " · " + p.space
				if p.detail.Total > 0 {
					s.message += fmt.Sprintf(" · %d/%d", p.detail.Checked, p.detail.Total)
				}
				if p.detail.Path != "" {
					s.message += "\n" + p.detail.Path
				}
			}
		}
		select {
		case g := <-s.guards:
			var err error
			if d := cs.host.residentDocument(g.space, g.rel); d != nil && (d.saving || d.dirty() || d.ed.Composing() || d.conflict || d.ed.ReadOnly) {
				err = errors.New("document has active or protected edits")
			}
			g.reply <- err
		case out := <-s.done:
			s.lastError = out.err
			s.recovery, s.confirmReconcile = out.recovery, ""
			if !out.probe {
				if out.onlyTarget == "" {
					s.conflicts = out.conflicts
				} else {
					s.conflicts = slices.DeleteFunc(s.conflicts, func(conflict cloudConflict) bool {
						return conflict.target == out.onlyTarget && (out.onlySpace == "" || conflict.space == out.onlySpace)
					})
					s.conflicts = append(s.conflicts, out.conflicts...)
				}
			}
			s.busy = false
			s.activeSpace, s.activeService = "", ""
			if !out.probe {
				cs.host.syncReceiptsChanged()
			}
			s.cancel = nil
			s.progress = nil
			if !out.probe && out.err == nil {
				s.last = now
			}
			s.next = s.config.Next(now)
			s.due = time.Time{}
			canceled := errors.Is(out.err, context.Canceled)
			s.failed = out.err != nil && !canceled
			if canceled {
				s.message = i18n.T("已取消同步")
				s.retries = 0
			} else if out.err != nil {
				s.message = fmt.Sprintf(i18n.T("同步失败：%v"), errText(out.err))
				var networkError net.Error
				if errors.Is(out.err, context.DeadlineExceeded) || errors.As(out.err, &networkError) && networkError.Timeout() {
					s.message = fmt.Sprintf(i18n.T("同步超时，请检查网络后重试：%v"), out.err)
				}
				// Version conflicts and rejected credentials need a user decision,
				// not another scheduled attempt with the same cached state.
				var httpError *cloudsync.HTTPError
				needsAction := errors.Is(out.err, cloudsync.ErrRemoteChanged) || errors.As(out.err, &httpError) && (httpError.Status < 500 && httpError.Status != http.StatusTooManyRequests || httpError.Status == http.StatusInsufficientStorage)
				if !needsAction && s.config.Automatic && s.retries < s.config.RetryLimit {
					s.retries++
					s.due = now.Add(time.Duration(s.retries) * time.Minute)
				}
			} else if out.probe {
				s.message = i18n.T("连接测试通过")
				s.retries = 0
			} else {
				r := out.result
				s.retries = 0
				s.message = fmt.Sprintf(i18n.T("同步完成：上传 %d，下载 %d，删除 %d，冲突 %d"), r.Uploaded, r.Downloaded, r.Deleted, len(r.Conflicts))
				if r.Merged > 0 {
					s.message += fmt.Sprintf(i18n.T("；已合并 %d 篇文档"), r.Merged)
				}
				if r.Uploaded == 0 && r.Downloaded == 0 && r.Deleted == 0 && len(r.Conflicts) == 0 && len(r.Skipped) == 0 {
					s.message = i18n.T("无需同步：本地与云端内容一致")
				}
				if len(r.Conflicts) > 0 {
					s.message += "\n" + i18n.T("已保留冲突副本：") + strings.Join(r.Conflicts, "、")
				}
				if len(r.Skipped) > 0 {
					s.message += "\n" + i18n.T("已跳过正在编辑或只读的文件：") + strings.Join(r.Skipped, "、")
				}
			}
			if !out.probe && (out.result.Downloaded > 0 || out.result.Deleted > 0 || len(out.result.Conflicts) > 0) {
				cs.host.invalidateResolvedImages()
				cs.host.refreshTree()
				cs.host.refreshSearch()
				for _, d := range cs.host.residentDocuments() {
					cs.host.withDocument(d, cs.host.checkDisk)
				}
			}
		default:
		}
		c.After(50 * time.Millisecond)
		return
	}
	if !enabled || !s.config.Automatic || s.broken {
		return
	}
	if day := now.Format("2006-01-02"); day != s.day {
		s.day = day
		s.count = 0
	}
	if s.next.IsZero() {
		s.next = s.config.Next(now)
	}
	if s.config.DailyLimit > 0 && s.count >= s.config.DailyLimit {
		c.After(time.Minute)
		return
	}
	due := s.next
	if !s.due.IsZero() && (due.IsZero() || s.due.Before(due)) {
		due = s.due
	}
	if !due.IsZero() && !now.Before(due) {
		cs.startCloudSync(false, false)
		c.After(50 * time.Millisecond)
		return
	}
	if !due.IsZero() {
		c.After(min(time.Minute, max(time.Millisecond, due.Sub(now))))
	}
}

func (cs *cloudState) cloudSaved(d *document) {
	if !d.justSaved {
		return
	}
	d.justSaved = false
	if cs.config.Enabled && cs.config.Automatic && (cs.config.Providers == nil || len(cs.config.Providers) > 0) && cs.config.Spaces[d.space.ID] != "" {
		cs.due = cs.host.clock().Add(15 * time.Second)
	}
}

func (cs *cloudState) cancelCloudSync() {
	if cs.cancel != nil {
		cs.cancel()
	}
}

func (cs *cloudState) cloudRecoveryValid() bool {
	s := cs
	r := s.recovery
	if r == nil || s.config.Spaces[r.space] != r.remote {
		return false
	}
	matched := false
	for _, provider := range s.config.ActiveProviders() {
		cfg := s.config
		cfg.Provider = provider
		matched = matched || r.target == cfg.TargetID()
	}
	if !matched {
		return false
	}
	sp := cs.host.spaces().Get(r.space)
	return sp != nil && !sp.IsExternal() && sp.Root == r.root
}

func (cs *cloudState) cloudOverwriteChoices(c *ui.Context) {
	s := cs
	if s.recovery == nil {
		return
	}
	valid := cs.cloudRecoveryValid() && s.config.Enabled && !s.broken
	ui.Text(c, fmt.Sprintf(i18n.T("覆盖范围：%s，单侧文件保留并补齐"), s.recovery.name)).FontSize(12).TextColor(c.Theme().TextMuted)
	ui.Row(c).Gap(12).Wrap().Children(func() {
		if chrome.Button(c.Key("prefer-remote"), i18n.T("以云端为准")).Disabled(!valid).Clicked() {
			s.confirmReconcile = "remote"
		}
		if chrome.Button(c.Key("prefer-local"), i18n.T("以本地为准")).Disabled(!valid).Clicked() {
			s.confirmReconcile = "local"
		}
	})
	if s.confirmReconcile == "" {
		return
	}
	hint := i18n.T("将用云端同名文件覆盖本地版本，覆盖前保留恢复副本")
	if s.confirmReconcile == "local" {
		hint = i18n.T("将用本地同名文件覆盖云端版本，覆盖前保留恢复副本")
	}
	if !valid {
		hint = i18n.T("同步目标已改变，请先重新同步")
	}
	ui.Text(c, hint).FontSize(12).TextColor(c.Theme().Text)
	ui.Row(c).Gap(12).Children(func() {
		if chrome.PrimaryButton(c.Key("confirm-overwrite"), i18n.T("确认覆盖并同步")).Disabled(!valid).Clicked() {
			direction := s.confirmReconcile
			if cs.saveCloudSync() {
				s.reconcile, s.resolve, s.recheck = direction, nil, false
				cs.startCloudSync(false, true)
			}
		}
		if chrome.Button(c.Key("cancel-overwrite"), i18n.T("取消覆盖")).Clicked() {
			s.confirmReconcile = ""
		}
	})
}

// cloudRecoveryActions offers a different operation when a plain retry cannot
// help. A recheck keeps the baseline and exposes conflicts for explicit choice.
func (cs *cloudState) cloudRecoveryActions(c *ui.Context) {
	s := cs
	remoteChanged := errors.Is(s.lastError, cloudsync.ErrRemoteChanged)
	hint := "检查服务地址、账号和同步目录，修改后测试连接，再重试同步"
	label, target := "检查连接设置", "connection"
	var status *cloudsync.HTTPError
	if remoteChanged {
		hint = "重新读取云端文件并核对内容，发现冲突后保留两份文件，再选择要采用的版本"
	} else if errors.As(s.lastError, &status) {
		switch status.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			hint = "请修改账号、密码或密钥，并确认该账号有同步目录的读写权限"
			label = "修改账号或密钥"
		case http.StatusConflict, http.StatusNotFound:
			hint = "请检查远端目录是否存在，路径中是否有同名文件，以及账号是否允许创建目录"
			label, target = "检查远端目录", "spaces"
		case http.StatusInsufficientStorage:
			hint = "请在云服务中释放空间，或更换有剩余空间的服务地址，再重试同步"
		}
	} else {
		var networkError net.Error
		if errors.Is(s.lastError, context.DeadlineExceeded) || errors.As(s.lastError, &networkError) {
			hint = "请检查网络、代理和服务地址，先测试连接，再重试同步"
		}
	}
	ui.Column(c.Key("cloud-recovery")).Padding(0, 0, 20, 0).Gap(12).Children(func() {
		if remoteChanged {
			cs.cloudOverwriteChoices(c)
		}
		ui.Text(c, i18n.T(hint)).FontSize(12).TextColor(c.Theme().TextMuted)
		ui.Row(c).Gap(12).Wrap().Children(func() {
			if remoteChanged && chrome.PrimaryButton(c.Key("recheck"), i18n.T("重新核对并同步")).Disabled(s.broken || !s.config.Enabled).Clicked() {
				if cs.saveCloudSync() {
					s.recheck = true
					s.resolve = nil
					cs.startCloudSync(false, true)
				}
			}
			if chrome.Button(c.Key("settings"), i18n.T(label)).Clicked() {
				s.recoveryFocus = target
			}
		})
	})
}

func (cs *cloudState) settingsCloudSync(c *ui.Context) {
	t := c.Theme()
	s := cs
	cfg := &s.config
	locked := s.busy || s.broken
	w, _ := c.Size()
	twoCol := w >= 720

	settingsHeading(c, i18n.T("云端同步"))

	// Overview: the page's state, its main switch and actions, and what
	// went wrong with the way out, on one card above the details.
	tone := ""
	if s.broken || s.failed {
		tone = "danger"
	}
	settingsOverview(c, "cloud-overview", i18n.T("启用云端同步"), cs.cloudSummary(), tone, func() {
		enabled := cfg.Enabled
		if ui.Switch(c.Key("control"), &enabled).Label(i18n.T("启用云端同步")).Disabled(locked).Changed() {
			cs.setCloudEnabled(enabled)
		}
	}, func() {
		if chrome.PrimaryButton(c.Key("sync"), i18n.T("立即同步")).Disabled(locked || !cfg.Enabled).Clicked() {
			if cs.saveCloudSync() {
				cs.startCloudSync(false, true)
			}
		}
		if s.busy && chrome.Button(c.Key("cancel"), i18n.T("取消同步")).Clicked() {
			cs.cancelCloudSync()
		}
		if chrome.Button(c.Key("probe"), i18n.T("测试连接")).Disabled(locked).Clicked() {
			if cs.saveCloudSync() {
				cs.startCloudSync(true, true)
			}
		}
		if chrome.Button(c.Key("save"), i18n.T("保存同步设置")).Disabled(locked).Clicked() {
			cs.saveCloudSync()
		}
	}, func() {
		if s.message == "" {
			return
		}
		col, bg := t.TextMuted, t.SurfaceHover
		if s.failed {
			col, bg = t.Danger, t.Danger.Alpha(0.08)
		}
		ui.Row(c.Key("status-bar")).Padding(12, 16).Radius(controlRadius).Background(bg).Children(func() {
			ui.Text(c.Key("status"), s.message).FontSize(13).TextColor(col).LineHeight(1.5).Grow(1)
		})
		if s.failed && !s.busy {
			cs.cloudRecoveryActions(c)
		}
	})

	// Conflicts appear right under the overview so they are immediately actionable.
	if len(s.conflicts) > 0 {
		settingsSection(c, fmt.Sprintf(i18n.T("待处理冲突（%d）"), len(s.conflicts)))
		settingsGroup(c, "cloud-conflicts", func() {
			for i, conflict := range s.conflicts {
				if i > 0 {
					settingsSeparator(c)
				}
				note := i18n.T("本地与云端均有修改，已保留冲突副本")
				remoteLabel := i18n.T("采用云端版本")
				if !conflict.detail.RemoteExists {
					note = i18n.T("云端已删除该文件，本地仍有修改")
					remoteLabel = i18n.T("采用云端删除")
				}
				settingDetailRow(c, fmt.Sprintf("conflict:%d", i), conflict.name+" / "+conflict.detail.Path, note, func() {
					choose := func(local bool) {
						s.resolveTarget = conflict.target
						s.resolve = map[string]map[string]cloudsync.Resolution{
							conflict.space: {conflict.detail.Path: {UseLocal: local, RemoteHash: conflict.detail.RemoteHash}},
						}
						cs.startCloudSync(false, true)
					}
					if chrome.Button(c.Key("local"), i18n.T("保留本地版本")).Disabled(s.busy).Clicked() {
						choose(true)
					}
					if chrome.Button(c.Key("remote"), remoteLabel).Disabled(s.busy).Clicked() {
						choose(false)
					}
				})
			}
		})
	}

	// Connection settings.
	settingsSection(c, i18n.T("连接"))
	settingsGroup(c, "cloud-connection", func() {
		anchor := ui.Box(c.Key("connection-recovery-anchor")).Height(1)
		if s.recoveryFocus == "connection" {
			anchor.ScrollIntoView()
			s.recoveryFocus = ""
		}
		provider := 0
		if cfg.Provider == "s3" {
			provider = 1
		}
		settingRow(c, "provider-row", i18n.T("同步服务"), "", func() {
			// Switching tabs edits a connection without changing which services run.
			if segmentedChoice(c.Key("provider"), &provider, "WebDAV", "S3").Label(i18n.T("同步服务")).Disabled(locked).Changed() {
				if cfg.Providers == nil {
					cfg.Providers = cfg.ActiveProviders()
				}
				cfg.Provider = []string{"webdav", "s3"}[provider]
			}
		})
		settingsSeparator(c)
		providerLabel := i18n.T("启用 WebDAV 同步")
		if cfg.Provider == "s3" {
			providerLabel = i18n.T("启用 S3 同步")
		}
		settingRow(c, "provider-enabled", providerLabel, i18n.T("WebDAV、S3 与 GitHub 可同时启用，云端服务共用下方的空间和计划"), func() {
			enabled := slices.Contains(cfg.ActiveProviders(), cfg.Provider)
			if ui.Switch(c.Key("control"), &enabled).Label(providerLabel).Disabled(locked).Changed() {
				cs.setCloudProviderEnabled(cfg.Provider, enabled)
			}
		})
		settingsSeparator(c)
		if cfg.Provider == "s3" {
			cloudFieldRow(c, "endpoint", i18n.T("服务地址"), "https://s3.example.com", &cfg.S3Endpoint, false, locked)
			settingsSeparator(c)
			cloudFieldPair(c, "s3-target", twoCol, locked,
				cloudFieldSpec{"region", i18n.T("区域"), "us-east-1", &cfg.S3Region, false},
				cloudFieldSpec{"bucket", i18n.T("存储桶"), "my-notes", &cfg.S3Bucket, false},
			)
			settingsSeparator(c)
			cloudFieldRow(c, "prefix", i18n.T("S3 目录"), i18n.T("可选，例如 freefolio"), &cfg.S3Prefix, false, locked)
			settingsSeparator(c)
			cloudFieldPair(c, "s3-auth", twoCol, locked,
				cloudFieldSpec{"access", "Access Key", "", &cfg.S3AccessKey, false},
				cloudFieldSpec{"secret", "Secret Key", "", &cfg.S3SecretKey, true},
			)
			settingsSeparator(c)
			settingRow(c, "path-style", i18n.T("使用路径风格地址"), i18n.T("MinIO、R2 等兼容服务通常需要开启"), func() {
				ui.Switch(c.Key("control"), &cfg.S3PathStyle).Label(i18n.T("使用路径风格地址")).Disabled(locked)
			})
		} else {
			cloudFieldRow(c, "url", i18n.T("WebDAV 地址"), "https://dav.example.com/notes", &cfg.WebDAVURL, false, locked)
			settingsSeparator(c)
			cloudFieldPair(c, "webdav-auth", twoCol, locked,
				cloudFieldSpec{"user", i18n.T("账号"), "", &cfg.WebDAVUser, false},
				cloudFieldSpec{"password", i18n.T("密码"), "", &cfg.WebDAVPassword, true},
			)
		}
	})

	// Spaces to sync.
	settingsSection(c, i18n.T("同步空间"))
	settingsGroup(c, "cloud-spaces", func() {
		anchor := ui.Box(c.Key("spaces-recovery-anchor")).Height(1)
		if s.recoveryFocus == "spaces" {
			anchor.ScrollIntoView()
			s.recoveryFocus = ""
		}
		shown := 0
		for _, sp := range cs.host.spaces().Spaces {
			if sp.IsExternal() {
				continue
			}
			if shown > 0 {
				settingsSeparator(c)
			}
			shown++
			remote, on := cfg.Spaces[sp.ID]
			ui.Column(c.Key("space:" + sp.ID)).Children(func() {
				ui.Row(c).Padding(16, 0).Gap(20).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(24, 24).Center().Shrink(0).Children(func() {
						cs.host.spaceGlyph(c, sp.Icon, sp.Symbol, sp.Image, sp.Name, 18, spaceAccent(space.ThemeOf(sp).Colors[0], t.Dark))
					})
					ui.Column(c).Grow(1).MinWidth(0).Clip().Gap(4).Children(func() {
						ui.Text(c, sp.Name).FontSize(14).SingleLine()
						shownRoot := shortPath(sp.Root)
						rootText := ui.Text(c, shownRoot).FontSize(13).TextColor(t.TextMuted).SingleLine()
						if shownRoot != sp.Root || rootText.Truncated() {
							rootText.Tooltip(sp.Root)
						}
					})
					if ui.Switch(c.Key("control"), &on).Label(sp.Name).Disabled(locked).Changed() {
						if on {
							remote = sp.Name
							cfg.Spaces[sp.ID] = remote
						} else {
							delete(cfg.Spaces, sp.ID)
						}
					}
				})
				if on {
					ui.Row(c.Key("remote-row")).Padding(0, 0, 20, 44).Gap(16).AlignItems(ui.Center).Children(func() {
						ui.Text(c, i18n.T("远端空间目录")).FontSize(12).TextColor(t.TextMuted).Shrink(0)
						if chrome.TextInput(c.Key("remote"), &remote).Grow(1).MinWidth(0).Placeholder(sp.Name).
							Label(i18n.T("远端空间目录") + " · " + sp.Name).Disabled(locked).Changed() {
							cfg.Spaces[sp.ID] = remote
						}
					})
				}
			})
		}
		if shown == 0 {
			ui.Row(c).Padding(20, 0).Children(func() {
				ui.Text(c, i18n.T("暂无可同步的空间")).FontSize(13).TextColor(t.TextMuted)
			})
		}
	})

	// Automatic schedule.
	settingsSection(c, i18n.T("自动同步"))
	settingsGroup(c, "cloud-schedule", func() {
		settingRow(c, "auto", i18n.T("自动同步"), i18n.T("开启时不会立即同步；之后保存文档或到达计划时间时同步"), func() {
			ui.Switch(c.Key("control"), &cfg.Automatic).Label(i18n.T("自动同步")).Disabled(locked)
		})
		if cfg.Automatic {
			settingsSeparator(c)
			mode := 0
			if cfg.Schedule == "daily" {
				mode = 1
			}
			settingRow(c, "schedule-row", i18n.T("同步计划"), "", func() {
				if segmentedChoice(c.Key("schedule"), &mode, i18n.T("按间隔"), i18n.T("每天定时")).Label(i18n.T("同步计划")).Disabled(locked).Changed() {
					cfg.Schedule = []string{"interval", "daily"}[mode]
				}
			})
			settingsSeparator(c)
			if cfg.Schedule == "daily" {
				settingRow(c, "daily", i18n.T("每天同步时间"), i18n.T("24 小时制，例如 21:00"), func() {
					chrome.TextInput(c.Key("input"), &cfg.DailyTime).Width(112).Placeholder("21:00").
						Label(i18n.T("每天同步时间")).Disabled(locked)
				})
			} else {
				cloudNumberRow(c, "interval", i18n.T("间隔（分钟）"), "", &cfg.IntervalMinutes, 1, 1440, locked)
			}
			settingsSeparator(c)
			settingRow(c, "startup", i18n.T("启动后同步一次"), i18n.T("仅在应用启动时执行；运行期间开启自动同步不会补跑"), func() {
				ui.Switch(c.Key("control"), &cfg.SyncOnStart).Label(i18n.T("启动后同步一次")).Disabled(locked)
			})
			settingsSeparator(c)
			if settingsDisclosure(c, "schedule-more", &s.scheduleMore) {
				cloudNumberRow(c, "limit", i18n.T("每日最多次数（0 表示不限）"), "", &cfg.DailyLimit, 0, 1440, locked)
				settingsSeparator(c)
				cloudNumberRow(c, "retry", i18n.T("失败重试次数"), "", &cfg.RetryLimit, 0, 10, locked)
			}
		}
	})

	// Backups & encryption.
	settingsSection(c, i18n.T("备份与加密"))
	settingsGroup(c, "cloud-safety", func() {
		settingDetailRow(c, "encrypt", i18n.T("加密云端文件内容"), i18n.T("加密时文件名仍可见；每台电脑需填写相同密码，忘记密码无法恢复内容"), func() {
			ui.Switch(c.Key("control"), &cfg.Encrypt).Label(i18n.T("加密云端文件内容")).Disabled(locked)
		})
		if cfg.Encrypt {
			settingsSeparator(c)
			cloudFieldRow(c, "encryption-password", i18n.T("内容加密密码"), i18n.T("输入加密密码"), &cfg.EncryptPassword, true, locked)
		}
		settingsSeparator(c)
		if settingsDisclosure(c, "safety-more", &s.safetyMore) {
			cloudNumberRow(c, "retention", i18n.T("每个文件保留的远端备份数"), i18n.T("远端覆盖或删除前保留的历史副本数量"), &cfg.KeepSnapshots, 1, 100, locked)
			settingsSeparator(c)
			settingRow(c, "backups-row", i18n.T("本地恢复备份"), i18n.T("同步替换或删除本地文件前的恢复副本"), func() {
				if chrome.Button(c.Key("backups"), i18n.T("打开恢复备份")).Clicked() {
					mygo.Shell.OpenPath(filepath.Join(cs.host.appConfig().ConfigDir, "sync-state", "backups"))
				}
			})
		}
	})
}

func cloudProviderName(provider string) string {
	if provider == "s3" {
		return "S3"
	}
	return "WebDAV"
}

func (cs *cloudState) cloudSummary() string {
	s := cs
	cfg := &s.config
	if s.broken {
		return i18n.T("同步设置无法读取，原文件已保留")
	}
	if !cfg.Enabled {
		return i18n.T("已关闭 · 开启后可手动或自动同步选定空间")
	}
	if len(cfg.ActiveProviders()) == 0 {
		return i18n.T("请至少启用一个云端同步服务")
	}
	selected := 0
	for id := range cfg.Spaces {
		if sp := cs.host.spaces().Get(id); sp != nil && !sp.IsExternal() {
			selected++
		}
	}
	if selected == 0 {
		return i18n.T("已启用 · 请在下方选择至少一个同步空间")
	}
	if !s.last.IsZero() {
		return fmt.Sprintf(i18n.T("上次同步 %s · 已选 %d 个空间"), s.last.Format(time.DateTime), selected)
	}
	return fmt.Sprintf(i18n.T("已启用 · 已选 %d 个空间"), selected)
}

// cloudFailure returns the first line of the last sync failure, or "" when
// nothing failed or a run is in progress (its progress is shown instead).
func (cs *cloudState) cloudFailure() string {
	s := cs
	if s.busy || !s.failed && !s.broken {
		return ""
	}
	if msg := strings.TrimSpace(strings.SplitN(s.message, "\n", 2)[0]); msg != "" {
		return msg
	}
	return i18n.T("同步出现问题")
}

// cloudProblem sums up what needs the user's attention: a failure and the
// conflicts left to resolve, or "" when sync is fine.
func (cs *cloudState) cloudProblem() string {
	var parts []string
	if f := cs.cloudFailure(); f != "" {
		parts = append(parts, f)
	}
	if n := len(cs.conflicts); n > 0 && !cs.busy {
		parts = append(parts, fmt.Sprintf(i18n.T("%d 个冲突待处理"), n))
	}
	return strings.Join(parts, " · ")
}

// sidebarCloudActions offers a per-service sync menu and cloud configuration.
func (cs *cloudState) sidebarCloudActions(c *ui.Context) {
	t := c.Theme()
	s := cs
	cfg := &s.config
	locked := s.busy || s.broken

	// Keep the menu available even when no service is enabled, so its empty
	// state explains why there is nothing to synchronize in this space.
	syncLabel := i18n.T("立即同步")
	syncTip := syncLabel
	if s.busy {
		if s.message != "" {
			syncTip += " · " + strings.SplitN(s.message, "\n", 2)[0]
		}
	} else if p := cs.cloudProblem(); p != "" {
		syncTip += " · " + p
	} else if !s.last.IsZero() {
		syncTip = fmt.Sprintf(i18n.T("立即同步 · 上次 %s"), s.last.Format(time.DateTime))
	}
	syncBtn := iconButton(c, "sidebar-cloud-sync", iconCloudSync, syncLabel, syncTip, false).Size(28, 28).Role(ui.RoleMenuButton)
	if s.busy {
		syncBtn.TextColor(t.Success).Background(t.Success.Alpha(0.10))
	}
	chrome.Menu(c, syncBtn, cs.sidebarSyncMenu, ui.PopoverMenuButtonOptions{
		// The service labels need only their natural width, not the toolkit's
		// minimum width reserved for general action menus.
		Panel: func(panel ui.Element) { panel.MinWidth(0) },
	})

	// Cloud Sync quick menu: choose sync spaces, toggle enabled, test, or open settings.
	cloudTip := i18n.T("云端同步") + " · " + cs.cloudSummary()
	if s.busy && s.message != "" {
		cloudTip = i18n.T("云端同步") + " · " + strings.SplitN(s.message, "\n", 2)[0]
	} else if p := cs.cloudProblem(); p != "" {
		cloudTip = i18n.T("云端同步") + " · " + p
	}
	cloudBtn := iconButton(c, "sidebar-cloud-menu", settingsIcons["cloud"], i18n.T("云端同步"), cloudTip, false).
		Size(28, 28).Role(ui.RoleMenuButton)
	// Green says sync is on whatever the space's accent is (which may be
	// red); red stays for failures and conflicts.
	switch {
	case s.failed || len(s.conflicts) > 0:
		cloudBtn.TextColor(t.Danger)
	case s.busy || cfg.Enabled:
		cloudBtn.TextColor(t.Success)
	}
	chrome.Menu(c, cloudBtn, func(m *ui.Menu) {
		m.MaxWidth(340)
		// Lead with the failure so it is seen before any action is chosen.
		if f := cs.cloudFailure(); f != "" {
			if m.Item(i18n.T("同步出现问题")).Subtitle(f).Tooltip(f).Danger().Chosen() {
				cs.host.openSettings(tabCloud)
			}
			m.Separator()
		}
		if s.busy {
			if m.Item(i18n.T("取消同步")).Chosen() {
				cs.cancelCloudSync()
			}
		} else {
			m.Submenu(i18n.T("立即同步"), cs.sidebarSyncMenu)
		}
		m.Submenu(i18n.T("选择同步空间"), func(sub *ui.Menu) {
			shown := 0
			for _, sp := range cs.host.spaces().Spaces {
				if sp.IsExternal() {
					continue
				}
				shown++
				_, on := cfg.Spaces[sp.ID]
				if sub.Item(sp.Name).Checked(on).Disabled(locked).Chosen() {
					if on {
						delete(cfg.Spaces, sp.ID)
					} else {
						if cfg.Spaces == nil {
							cfg.Spaces = map[string]string{}
						}
						cfg.Spaces[sp.ID] = sp.Name
					}
					cs.saveCloudSync()
				}
			}
			if shown == 0 {
				sub.Item(i18n.T("暂无可同步的空间")).Disabled(true)
			}
		})
		if m.Item(i18n.T("启用云端同步")).Checked(cfg.Enabled).Disabled(locked).Chosen() {
			cs.setCloudEnabled(!cfg.Enabled)
		}
		if m.Item(i18n.T("测试连接")).Disabled(locked).Chosen() {
			cs.startCloudSync(true, true)
		}
		if len(s.conflicts) > 0 {
			m.Separator()
			if m.Item(fmt.Sprintf(i18n.T("待处理冲突（%d）"), len(s.conflicts))).Danger().Chosen() {
				cs.host.openSettings(tabCloud)
			}
		}
		m.Separator()
		if m.Item(i18n.T("云端同步设置")).Chosen() {
			cs.host.openSettings(tabCloud)
		}
	})
}

// Both sidebar entry points use the same explicit service selection.
func (cs *cloudState) sidebarSyncMenu(m *ui.Menu) {
	shown := cs.host.sidebarGitSyncItem(m)
	sp := cs.host.spaces().ActiveSpace()
	if sp != nil && !sp.IsExternal() && cs.config.Enabled && cs.config.Spaces[sp.ID] != "" {
		for _, provider := range cs.config.ActiveProviders() {
			shown = true
			if m.Item(cloudProviderName(provider)).Disabled(cs.busy || cs.broken || cs.host.gitBusy()).Chosen() {
				cs.startCloudSyncFor(false, true, provider, sp.ID)
			}
		}
	}
	if !shown {
		m.Item(i18n.T("当前空间未启用同步")).Disabled(true)
	}
	if cs.busy {
		if m.Item(i18n.T("取消同步")).Chosen() {
			cs.cancelCloudSync()
		}
	}
	if p := cs.cloudProblem(); p != "" {
		if m.Item(i18n.T("解决同步问题")).Subtitle(p).Danger().Chosen() {
			cs.host.openSettings(tabCloud)
		}
	}
}

type cloudFieldSpec struct {
	key, label, placeholder string
	value                   *string
	password                bool
}

func cloudFieldRow(c *ui.Context, key, label, placeholder string, value *string, password, disabled bool) {
	ui.Column(c.Key(key)).Padding(settingsRowInset(c), 0).Gap(8).Children(func() {
		ui.Text(c, label).FontSize(14)
		in := chrome.TextInput(c.Key("input"), value).FillWidth().Placeholder(placeholder).Label(label).Disabled(disabled)
		if password {
			in.Password()
		}
	})
}

func cloudFieldPair(c *ui.Context, key string, twoCol, disabled bool, left, right cloudFieldSpec) {
	if !twoCol {
		cloudFieldRow(c, left.key, left.label, left.placeholder, left.value, left.password, disabled)
		settingsSeparator(c)
		cloudFieldRow(c, right.key, right.label, right.placeholder, right.value, right.password, disabled)
		return
	}
	ui.Row(c.Key(key)).Padding(settingsRowInset(c), 0).Gap(20).Children(func() {
		for _, spec := range []cloudFieldSpec{left, right} {
			ui.Column(c.Key(spec.key)).Grow(1).MinWidth(0).Gap(8).Children(func() {
				ui.Text(c, spec.label).FontSize(14)
				in := chrome.TextInput(c.Key("input"), spec.value).FillWidth().Placeholder(spec.placeholder).Label(spec.label).Disabled(disabled)
				if spec.password {
					in.Password()
				}
			})
		}
	})
}

func cloudNumberRow(c *ui.Context, key, label, note string, value *int, lo, hi int, disabled bool) {
	settingRow(c, key, label, note, func() {
		v := float64(*value)
		if ui.NumberInput(c.Key("number"), &v, float64(lo), float64(hi), 1).Width(112).Label(label).Disabled(disabled).Changed() {
			*value = int(v)
		}
	})
}
