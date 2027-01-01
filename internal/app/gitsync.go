package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chatgpt"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/gitsync"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/trashbin"
	"github.com/egoist/mygo"
)

// gitSyncHost is what GitHub repository sync needs from the window.
type gitSyncHost interface {
	appConfig() Config
	asyncPost() func(func())
	chatGPTTokenSource(id string) *chatgpt.TokenSource
	clock() time.Time
	cloudBusy() bool
	syncReceiptsChanged()
	autosaveEnabled() bool
	flushDocs([]*document) bool
	flushForTask() bool
	openSettings(tab string)
	preferences() *prefs.Prefs
	readAIKeys() (aiKeyring, error)
	refreshTree()
	reload()
	residentDocument(id, rel string) *document
	residentDocuments() []*document
	spaceGlyph(c *ui.Context, emoji, symbol, image, name string, size float32, color ui.Color) ui.Element
	spaces() *space.State
	window() *mygo.Window
	withDocument(d *document, fn func())
}

type gitUIState struct {
	host           gitSyncHost
	network        *gitsync.Network
	proxyDraft     gitsync.ProxySettings
	revealConflict string
	// scheduleMore shows the schedule card's less used rows.
	scheduleMore                              bool
	creation                                  *gitRepositoryDraft
	createRemote                              func(context.Context, string, string) (gitsync.RemoteRepository, error)
	exclusions                                *gitExclusionDraft
	signingIn                                 bool
	signIn                                    func(context.Context, func(gitsync.RuntimeProgress)) (gitsync.Account, []gitsync.Account, error)
	applyingSpace                             string
	syncSpace                                 string
	saved                                     map[string]gitsync.SpaceConfig
	messageFingerprint                        string
	messagePaths                              []string
	config                                    gitsync.Config
	loaded, loading, broken, busy, failed     bool
	selected, message, commitMessage, preview string
	client                                    *gitsync.GitHub
	accounts                                  []gitsync.Account
	avatars                                   *remoteImages
	repos                                     map[string]gitsync.Repository
	schedules                                 map[string]*gitsync.Schedule
	checked                                   map[string]map[string]bool
	last                                      map[string]time.Time
	cancel                                    context.CancelFunc
	done                                      chan func()
	progress                                  chan gitsync.RuntimeProgress
	guard                                     chan gitGuard
	protected                                 map[*document]bool
	reviewPath                                map[string]string
	reviews                                   map[string]map[string]*gitConflictFile
	archive                                   map[string]string
	inspected, messageSpace                   string
}
type gitGuard struct {
	id    string
	paths []string
	reply chan error
}

func (gs *gitUIState) initGitSync() {
	s := gs
	if s.client != nil {
		return
	}
	s.config = gitsync.DefaultConfig()
	s.proxyDraft = s.config.Proxy
	s.saved = map[string]gitsync.SpaceConfig{}
	s.client = gitsync.NewGitHub(filepath.Join(gs.host.appConfig().ConfigDir, "credentials"))
	initial, _ := s.config.Proxy.Network()
	s.setGitNetwork(initial)
	s.createRemote = s.client.CreatePrivateRepository
	s.signIn = func(ctx context.Context, progress func(gitsync.RuntimeProgress)) (gitsync.Account, []gitsync.Account, error) {
		account, e := s.client.Login(ctx, progress)
		if e != nil {
			return account, nil, e
		}
		accounts, e := s.client.Accounts()
		return account, accounts, e
	}
	s.repos = map[string]gitsync.Repository{}
	s.schedules = map[string]*gitsync.Schedule{}
	s.checked = map[string]map[string]bool{}
	s.last = map[string]time.Time{}
	s.reviewPath = map[string]string{}
	s.reviews = map[string]map[string]*gitConflictFile{}
	s.archive = map[string]string{}
}
func (gs *gitUIState) gitSpaceConfig(id string) *gitsync.SpaceConfig {
	gs.initGitSync()
	if c := gs.config.Spaces[id]; c != nil {
		return c
	}
	c := gitsync.DefaultSpace()
	gs.config.Spaces[id] = c
	return c
}
func (gs *gitUIState) gitWork(label string, work func(context.Context) func()) {
	s := gs
	if s.busy {
		return
	}
	s.busy = true
	s.failed = false
	s.messageSpace = ""
	s.message = i18n.T(label)
	s.done = make(chan func(), 1)
	s.progress = make(chan gitsync.RuntimeProgress, 1)
	s.guard = make(chan gitGuard)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	ctx = gs.network.Context(ctx)
	s.cancel = cancel
	done := s.done
	win := gs.host.window()
	go func() {
		defer cancel()
		apply := work(ctx)
		done <- apply
		if win != nil {
			windowUpdate(win)(func() {})
		}
	}()
}
func (gs *gitUIState) loadGitSync() {
	gs.initGitSync()
	s := gs
	if s.loading || s.loaded || s.busy {
		return
	}
	s.loading = true
	dir, client := gs.host.appConfig().ConfigDir, s.client
	gs.gitWork("正在读取 Git 同步设置", func(ctx context.Context) func() {
		cfg, e := gitsync.LoadConfig(dir)
		accounts, accountErr := client.Accounts()
		return func() {
			s.loaded = true
			s.loading = false
			if e != nil {
				s.broken = true
				gs.gitError(e)
				return
			}
			network, err := cfg.Proxy.Network()
			if err != nil {
				s.broken = true
				gs.gitError(err)
				return
			}
			s.config = cfg
			s.proxyDraft = cfg.Proxy
			s.setGitNetwork(network)
			s.accounts = accounts
			for id, c := range cfg.Spaces {
				s.saved[id] = *c
				schedule := &gitsync.Schedule{}
				schedule.Configure(c, gs.host.clock(), true)
				s.schedules[id] = schedule
			}
			s.message = ""
			if accountErr != nil {
				gs.gitError(accountErr)
			}
		}
	})
}
func (gs *gitUIState) gitError(err error) {
	gs.failed = err != nil
	if err != nil {
		gs.message = err.Error()
	}
}
func (gs *gitUIState) saveGitSync() bool {
	s := gs
	if s.busy || s.broken {
		return false
	}
	if !gs.writeGitConfig(s.config) {
		return false
	}
	for id, c := range s.config.Spaces {
		sch := s.schedules[id]
		if sch != nil && s.saved[id] == *c {
			continue
		}
		s.saved[id] = *c
		if sch == nil {
			sch = &gitsync.Schedule{}
		}
		sch.Configure(c, gs.host.clock(), false)
		s.schedules[id] = sch
	}
	s.message = i18n.T("Git 同步设置已保存")
	s.failed = false
	return true
}
func (gs *gitUIState) gitTick(c *ui.Context) {
	s := gs
	if s.client == nil {
		return
	}
	if s.busy {
		select {
		case p := <-s.progress:
			if p.Total > 0 {
				s.message = fmt.Sprintf(i18n.T("正在准备 Git · %.1f / %.1f MiB"), float64(p.Received)/(1<<20), float64(p.Total)/(1<<20))
			} else if s.signingIn {
				s.message = i18n.T("请在浏览器中登录并授权 GitHub")
			}
		default:
		}
		select {
		case request := <-s.guard:
			var e error
			for _, rel := range request.paths {
				if d := gs.host.residentDocument(request.id, rel); d != nil && (d.saving || d.dirty() || d.ed.Composing() || d.conflict || d.ed.ReadOnly) {
					e = errors.New(i18n.T("文档有未保存修改或处于锁定状态，请处理后重试"))
					break
				}
			}
			if e == nil {
				s.applyingSpace = request.id
				if s.protected == nil {
					s.protected = map[*document]bool{}
				}
				for _, d := range gs.host.residentDocuments() {
					if d.space.ID == request.id {
						s.protected[d] = d.ed.ReadOnly
						d.ed.SetReadOnly(true)
					}
				}
			}
			request.reply <- e
		case apply := <-s.done:
			s.busy = false
			s.cancel = nil
			for d, locked := range s.protected {
				d.ed.SetReadOnly(locked)
			}
			s.protected = nil
			s.applyingSpace = ""
			if apply != nil {
				apply()
			}
		default:
		}
		c.After(50 * time.Millisecond)
		return
	}
	if !s.loaded || s.broken {
		return
	}
	now := c.Now()
	var first string
	var due time.Time
	for id, sch := range s.schedules {
		next, ok := sch.NextDue(now)
		if !ok || gs.host.spaces().Get(id) == nil {
			continue
		}
		if due.IsZero() || next.Before(due) || next.Equal(due) && id < first {
			due, first = next, id
		}
	}
	if first != "" && !now.Before(due) {
		gs.runGit(first, "sync", true)
		c.After(50 * time.Millisecond)
		return
	}
	if !due.IsZero() {
		c.After(min(time.Minute, max(time.Second, due.Sub(now))))
	}
}
func (gs *gitUIState) gitPlanStatus(id string) string {
	if sch := gs.schedules[id]; sch != nil {
		if sch.Paused() {
			return i18n.T("自动同步已暂停，处理后请手动同步一次")
		}
		if next, ok := sch.NextDue(gs.host.clock()); ok {
			return fmt.Sprintf(i18n.T("下次同步：%s"), next.Format(time.DateTime))
		}
	}
	return ""
}

func (gs *gitUIState) gitSaved(d *document) {
	if !d.justSaved {
		return
	}
	if sch := gs.schedules[d.space.ID]; sch != nil {
		sch.Saved(gs.host.clock())
	}
}
func (gs *gitUIState) cancelGit() {
	if gs.cancel != nil {
		gs.cancel()
	}
}

// Let cancellation finish its on-disk rollback before the application exits.
// Worker completion does not require another UI frame after cancellation.
func (gs *gitUIState) waitGitShutdown() {
	s := gs
	if !s.busy || s.done == nil {
		return
	}
	gs.cancelGit()
	select {
	case <-s.done:
	case <-time.After(35 * time.Second):
		log.Print("Git sync shutdown timed out; recovery journal retained")
	}
}

func (gs *gitUIState) gitApplyingView(c *ui.Context) {
	if gs.applyingSpace == "" {
		return
	}
	ui.Overlay(c.Key("git-applying"), func() {
		ui.Column(c.Key("surface")).Fill().Modal().Center().Background(c.Theme().Background.Alpha(0.94)).Children(func() { ui.Text(c, i18n.T("正在更新空间文件")).FontSize(16) })
	})
}
func (gs *gitUIState) gitLogin() {
	gs.initGitSync()
	if gs.busy {
		return
	}
	gs.signingIn = true
	spaceID := gs.selected
	if spaceID == "" {
		spaceID = gs.host.spaces().Active
	}
	signIn := gs.signIn
	gs.gitWork("请在浏览器中登录并授权 GitHub", func(ctx context.Context) func() {
		account, accounts, e := signIn(ctx, func(p gitsync.RuntimeProgress) {
			if p.Total == 0 {
				select {
				case <-gs.progress:
				default:
				}
			}
			select {
			case gs.progress <- p:
			default:
			}
		})
		return func() {
			gs.signingIn = false
			if e != nil {
				gs.gitError(e)
				return
			}
			gs.accounts = accounts
			if gs.host.spaces().Get(spaceID) != nil {
				gs.gitSpaceConfig(spaceID).Account = account.ID
			}
			gs.message = i18n.T("GitHub 已连接")
		}
	})
}
func (gs *gitUIState) gitDisconnect(id string) {
	client := gs.client
	gs.gitWork("正在断开 GitHub", func(ctx context.Context) func() {
		e := client.Disconnect(ctx, id)
		accounts, accountErr := client.Accounts()
		if e == nil {
			e = accountErr
		}
		return func() {
			gs.accounts = accounts
			gs.gitError(e)
			if e == nil {
				gs.message = i18n.T("GitHub 已断开")
			}
		}
	})
}
func (gs *gitUIState) gitEngine(ctx context.Context, id, root string) (*gitsync.Git, error) {
	resources := filepath.Join(gs.host.appConfig().ConfigDir, "resources")
	progress := gs.progress
	path, e := gitsync.EnsureGit(ctx, resources, func(p gitsync.RuntimeProgress) {
		select {
		case progress <- p:
		default:
		}
	})
	if e != nil {
		return nil, e
	}
	dir := gs.host.appConfig().ConfigDir
	name := id
	guard := gs.guard
	return &gitsync.Git{Path: path, StateDir: filepath.Join(dir, "git-sync-state"), Progress: func(p gitsync.RuntimeProgress) {
		select {
		case progress <- p:
		default:
		}
	}, Trash: func(path string) error {
		rel, e := filepath.Rel(root, path)
		if e != nil {
			return e
		}
		_, e = (trashbin.Bin{Dir: filepath.Join(dir, "trash")}).Add(id, name, root, filepath.ToSlash(rel), time.Now())
		if e != nil {
			return e
		}
		return mygo.Shell.TrashItem(path)
	}, Guard: func(paths []string) error {
		reply := make(chan error, 1)
		select {
		case guard <- gitGuard{id, paths, reply}:
		case <-ctx.Done():
			return ctx.Err()
		}
		select {
		case e := <-reply:
			return e
		case <-ctx.Done():
			return ctx.Err()
		}
	}}, nil
}
func (gs *gitUIState) refreshGit(id string) {
	sp := gs.host.spaces().Get(id)
	if sp == nil {
		return
	}
	root := sp.Root
	prefer := gs.reviewPath[id]
	gs.gitWork("正在检查仓库", func(ctx context.Context) func() {
		g, e := gs.gitEngine(ctx, id, root)
		var repo gitsync.Repository
		if e == nil {
			repo, e = g.Inspect(ctx, root)
		}
		var file *gitConflictFile
		if e == nil {
			file, e = readGitConflict(ctx, g, repo, prefer)
		}
		return func() {
			gs.messageSpace = id
			if repo.Root != "" {
				gs.applyGitRepo(id, repo)
				gs.showGitConflict(id, file)
			}
			if e != nil {
				gs.gitError(e)
				return
			}
			c := gs.gitSpaceConfig(id)
			if c.Binding.Remote == "" {
				remote := "origin"
				if repo.Remotes[remote] == "" {
					for name := range repo.Remotes {
						remote = name
						break
					}
				}
				c.Binding = gitsync.Binding{Remote: remote, URL: repo.Remotes[remote], Branch: repo.Branch, Root: repo.Root}
			}
			gs.message = i18n.T("仓库检查完成")
		}
	})
}
func (gs *gitUIState) applyGitRepo(id string, repo gitsync.Repository) {
	if repo.Pending != nil && gs.repos[id].Pending == nil {
		gs.revealConflict = id
	}
	if repo.Pending == nil || gs.repos[id].Pending == nil || gs.repos[id].Pending.Head != repo.Pending.Head {
		delete(gs.reviewPath, id)
		delete(gs.reviews, id)
	}
	gs.repos[id] = repo
	selected := map[string]bool{}
	for _, change := range repo.Changes {
		on, exists := gs.checked[id][change.Path]
		if !exists {
			on = change.ExcludedRemoval || gitAutoPath(change.Path)
		}
		selected[change.Path] = on
	}
	gs.checked[id] = selected
}
func gitAutoPath(path string) bool {
	for _, part := range strings.Split(path, "/") {
		if part == "credentials" || part == "_temp" || part == ".local" || part == ".freefolio" || part == ".arcmd" || part == "node_modules" || part == ".env" || strings.HasPrefix(part, ".env.") {
			return false
		}
	}
	return true
}

func (gs *gitUIState) gitProvider(c gitsync.SpaceConfig) (agent.Provider, error) {
	conn := gs.host.preferences().AI.Find(c.Connection)
	if conn == nil || conn.GenerationOnly(c.Model) {
		return nil, errors.New(i18n.T("请选择可用的 OneBot 文本模型"))
	}
	settings := agent.Settings{ConnectionID: conn.ID, Protocol: conn.ProtocolFor(c.Model), BaseURL: conn.BaseURL, Vendor: conn.Vendor, Model: c.Model, Parameters: conn.Parameters, KeyStrategy: conn.KeyStrategy}
	found := false
	for _, m := range conn.Models {
		if m.ID == c.Model && m.Enabled {
			settings.Capabilities = m.Capabilities
			found = true
		}
	}
	if !found {
		return nil, errors.New(i18n.T("OneBot 模型已停用或移除"))
	}
	if conn.Protocol == agent.ChatGPT {
		settings.TokenSource = gs.host.chatGPTTokenSource(conn.ID)
	} else {
		keys, e := gs.host.readAIKeys()
		if e != nil {
			return nil, e
		}
		settings.APIKeys = keys.Active(conn.ID)
		if len(settings.APIKeys) > 0 {
			settings.APIKey = settings.APIKeys[0]
		}
	}
	return settings.NewProvider(), nil
}
func (gs *gitUIState) runGit(id, action string, automatic bool) {
	gs.runGitAction(id, action, automatic, false)
}

// Quick sync uses the saved policy and discovers eligible changes, because the
// sidebar has no file selection or commit-message editor. It stays a manual run.
func (gs *gitUIState) runGitAction(id, action string, automatic, quick bool) {
	s := gs
	if s.busy || s.broken {
		return
	}
	sp := gs.host.spaces().Get(id)
	if sp == nil {
		return
	}
	cfg := *gs.gitSpaceConfig(id)
	if automatic || quick {
		var ok bool
		cfg, ok = s.saved[id]
		if !ok {
			return
		}
	}
	root := sp.Root
	if gs.host.cloudBusy() {
		// Keep automatic jobs due; another sync running is not a failed attempt.
		if !automatic {
			gs.gitError(errors.New(i18n.T("云端同步正在执行，请稍后再试")))
		}
		return
	}
	if automatic {
		if gs.host.autosaveEnabled() {
			var docs []*document
			for _, d := range gs.host.residentDocuments() {
				if d.space.ID == id {
					docs = append(docs, d)
				}
			}
			if !gs.host.flushDocs(docs) {
				s.messageSpace = id
				gs.gitError(errors.New(i18n.T("本地保存失败，请处理后再同步")))
				if sch := s.schedules[id]; sch != nil {
					sch.Finished(gs.host.clock(), gitsync.PauseSync)
				}
				return
			}
		}
		if sch := s.schedules[id]; sch != nil {
			sch.Started(gs.host.clock())
		}
	} else if action != "diff" && action != "generate" && !gs.host.flushForTask() {
		return
	}
	var provider agent.Provider
	var providerErr error
	if action == "generate" || cfg.MessageMode == "ai" && (action == "commit" || action == "sync" && cfg.Mode != "pull") {
		provider, providerErr = gs.gitProvider(cfg)
	}
	paths := []string{}
	for path, on := range s.checked[id] {
		if on {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	manualMessage := s.commitMessage
	messageFingerprint, messagePaths := s.messageFingerprint, slices.Clone(s.messagePaths)
	conflictPath := s.reviewPath[id]
	choiceText := ""
	var seen [4]string
	if file := s.reviews[id][conflictPath]; file != nil {
		seen = file.v.IDs
		if action == "edit" {
			choiceText = file.draft()
		}
	}
	viewedHead := s.repos[id].Head
	account := gitsync.Account{}
	for _, v := range s.accounts {
		if v.ID == cfg.Account {
			account = v
		}
	}
	client := s.client
	started := gs.host.clock()
	updatesReceipt := action == "push" || action == "pull" || action == "sync" || action == "finish" || action == "restart-merge"
	if updatesReceipt {
		s.syncSpace = id
	}
	gs.gitWork("正在处理 Git 仓库", func(ctx context.Context) func() {
		stage := i18n.T("检查仓库失败")
		g, e := gs.gitEngine(ctx, id, root)
		var repo gitsync.Repository
		message, preview := "", ""
		var review *gitConflictFile
		var archive string
		var pushed, committed, blocked bool
		fallback := ""
		if e == nil {
			repo, e = g.Inspect(ctx, root)
		}
		initialFingerprint := repo.Fingerprint
		resumePush := false
		if e == nil && (action == "sync" || action == "commit" || action == "pull" || action == "push") {
			e = repo.ExternalMergeError()
			blocked = e != nil
			if p := repo.Pending; p != nil {
				if action == "sync" && !automatic && p.Remaining() == 0 && !p.Stale(repo.Head) {
					resumePush = cfg.Mode != "pull"
					action = "finish"
				} else {
					e = p.PendingError(repo.Head)
					blocked = true
				}
			}
		}
		if e == nil && len(paths) > 0 && !automatic && !quick && manualMessage != "" && messageFingerprint != "" && (action == "commit" || action == "sync" && cfg.Mode != "pull") && (messageFingerprint != repo.Fingerprint || !slices.Equal(paths, messagePaths)) {
			e = errors.New(i18n.T("生成说明后改动已变化，请重新生成或清空说明"))
		}
		if e == nil && action == "sync" && (automatic || quick) {
			paths = nil
			for _, change := range repo.Changes {
				if change.Staged && !change.ExcludedRemoval {
					blocked = true
					e = errors.New(i18n.T("仓库有已暂存的改动，自动同步已暂停"))
					if quick {
						e = errors.New(i18n.T("仓库有已暂存的改动，请先处理后再同步"))
					}
					break
				}
				if change.ExcludedRemoval || gitAutoPath(change.Path) {
					paths = append(paths, change.Path)
				}
			}
		}
		if g != nil && strings.HasPrefix(cfg.Binding.URL, "https://") {
			var release func()
			defer func() {
				if release != nil {
					release()
				}
			}()
			g.BeforeRemote = func() error {
				if release != nil {
					return nil
				}
				remote, err := gitsync.GitHubRepository(cfg.Binding.URL)
				if err != nil {
					return err
				}
				token, err := client.Token(ctx, cfg.Account)
				if err != nil {
					return err
				}
				env, close, err := gitsync.CredentialSession(ctx, remote, token)
				if err != nil {
					return err
				}
				g.Env = append(g.Env, env...)
				release = close
				return nil
			}
		}
		if e == nil && account.Login != "" {
			g.Env = append(g.Env, "GIT_AUTHOR_NAME="+account.Login, "GIT_AUTHOR_EMAIL="+account.Email, "GIT_COMMITTER_NAME="+account.Login, "GIT_COMMITTER_EMAIL="+account.Email)
		}
		if e == nil {
			switch action {
			case "diff":
				preview, e = g.Diff(ctx, root, paths)
			case "generate":
				e = providerErr
				if e == nil {
					preview, e = g.Diff(ctx, root, paths)
				}
				if e == nil {
					message, e = gitsync.GenerateMessage(ctx, provider, preview, cfg.Language, cfg.Prompt)
				}
			case "local", "remote", "edit":
				e = g.ResolveReviewed(ctx, root, conflictPath, action, choiceText, seen)
				if e == nil {
					conflictPath = ""
				}
			case "finish":
				stage = i18n.T("应用合并结果失败")
				resumePush = resumePush || repo.Pending != nil && repo.Pending.PushAfter
				e = g.FinishMerge(ctx, root, cfg.Binding)
				if e == nil && resumePush {
					stage = i18n.T("推送失败")
					e = g.Push(ctx, root, cfg.Binding)
					pushed = e == nil
					if e != nil {
						e = fmt.Errorf(i18n.T("已在本地完成合并，推送失败，可重试推送：%w"), e)
					}
				}
			case "restart-merge":
				stage = i18n.T("拉取失败")
				archive, e = g.ArchiveMerge(ctx, root, cfg.Binding, viewedHead)
				if e == nil {
					var p *gitsync.Merge
					p, e = g.Pull(ctx, root, cfg.Binding)
					if e == nil && p != nil {
						e = p.PendingError(p.Head)
					}
				}
			case "cancel-merge":
				e = g.CancelMerge(ctx, root)
			default:
				commit := action == "commit" || action == "sync" && cfg.Mode != "pull"
				if commit && len(paths) > 0 {
					message = manualMessage
					if automatic || quick || message == "" {
						switch cfg.MessageMode {
						case "template":
							message = gitsync.Template(cfg, started, len(paths))
						case "ai":
							stage = i18n.T("生成提交说明失败")
							e = providerErr
							if e == nil {
								preview, e = g.Diff(ctx, root, paths)
							}
							if e == nil {
								message, e = gitsync.GenerateMessage(ctx, provider, preview, cfg.Language, cfg.Prompt)
							}
							if e != nil && cfg.TemplateOnFailure {
								fallback = e.Error()
								e = nil
								message = gitsync.Template(cfg, started, len(paths))
							}
						default:
							e = errors.New(i18n.T("请填写提交说明"))
						}
					}
					if e == nil {
						stage = i18n.T("本地提交失败")
						e = g.Commit(ctx, root, cfg.Binding, paths, message, repo.Fingerprint)
						committed = e == nil
					}
				}
				if e == nil && (action == "pull" || action == "sync" && cfg.Mode != "push") {
					stage = i18n.T("拉取失败")
					var merge *gitsync.Merge
					if action == "sync" && cfg.Mode == "both" {
						merge, e = g.PullForSync(ctx, root, cfg.Binding)
					} else if automatic {
						merge, e = g.PullAutomatic(ctx, root, cfg.Binding)
					} else {
						merge, e = g.Pull(ctx, root, cfg.Binding)
					}
					if e == nil && merge != nil {
						e = merge.PendingError(merge.Head)
					}
				}
				if e == nil && (action == "push" || action == "sync" && cfg.Mode != "pull") {
					stage = i18n.T("推送失败")
					e = g.Push(ctx, root, cfg.Binding)
					pushed = e == nil
				}
			}
		}
		if e == nil {
			stage = i18n.T("重新检查仓库失败")
		}
		if g != nil {
			if updated, inspectErr := g.Inspect(ctx, root); inspectErr == nil {
				if e == nil && action == "generate" && updated.Fingerprint != initialFingerprint {
					e = gitsync.ErrChanged
				}
				repo = updated
				var readErr error
				review, readErr = readGitConflict(ctx, g, repo, conflictPath)
				if readErr != nil {
					e = errors.Join(e, readErr)
				}
			} else if e == nil {
				e = inspectErr
			}
		}
		if updatesReceipt {
			var confirmed map[string]string
			if e == nil && g != nil && (action != "finish" || pushed) {
				stage = i18n.T("未能核对远端版本")
				if pushed {
					stage = i18n.T("已推送，未能核对远端版本")
				}
				confirmed, e = g.ConfirmedFiles(ctx, root, cfg.Binding)
			}
			var conflicts []string
			if repo.Pending != nil {
				blocked = true
				for _, conflict := range repo.Pending.Conflicts {
					if !conflict.Resolved {
						conflicts = append(conflicts, conflict.Path)
					}
				}
			}
			for _, change := range repo.Changes {
				if change.Conflict {
					conflicts = append(conflicts, change.Path)
				}
			}
			if errors.Is(e, context.Canceled) {
				e = errors.New(i18n.T("已取消同步"))
			} else if e != nil && !blocked {
				e = fmt.Errorf("%s · %w", stage, e)
			}
			if receiptErr := gitsync.SaveReceipt(filepath.Join(gs.host.appConfig().ConfigDir, "git-sync-state"), root, cfg.Binding, confirmed, e, conflicts...); receiptErr != nil {
				e = errors.Join(e, receiptErr)
			}
		}
		return func() {
			if updatesReceipt {
				s.syncSpace = ""
				gs.host.syncReceiptsChanged()
			}
			s.messageSpace = id
			if archive != "" {
				s.archive[id] = archive
			}
			if repo.Root != "" {
				gs.applyGitRepo(id, repo)
				gs.showGitConflict(id, review)
			}
			s.last[id] = gs.host.clock()
			if sch := s.schedules[id]; sch != nil && automatic {
				sch.Finished(gs.host.clock(), gitScheduleResult(e, blocked))
			} else if sch != nil && e == nil && updatesReceipt && repo.Pending == nil {
				sch.Resume(gs.host.clock())
			}
			if e != nil {
				gs.gitError(e)
			} else {
				s.message = i18n.T("Git 操作已完成")
				s.failed = false
				if action == "diff" {
					s.preview = preview
				}
				if action == "generate" {
					s.commitMessage = message
					s.messageFingerprint = repo.Fingerprint
					s.messagePaths = slices.Clone(paths)
				}
				switch action {
				case "local", "remote", "edit":
					s.message = ""
				case "finish":
					s.message = i18n.T("已在本地完成合并，可继续同步")
					if pushed {
						s.message = i18n.T("合并结果已推送")
					}
				case "restart-merge":
					s.message = i18n.T("已按当前分支重新拉取")
				}
				if fallback != "" {
					s.message = fmt.Sprintf(i18n.T("已使用提交模板，OneBot 生成失败：%s"), fallback)
				}
			}
			// A later pull conflict or rejected push does not undo the commit
			// that consumed this draft. Background runs never consume UI drafts.
			if committed && !quick && !automatic {
				s.commitMessage = ""
				s.messageFingerprint = ""
				s.messagePaths = nil
			}
			if quick && !automatic && (repo.Pending != nil || repo.ExternalMergeError() != nil) {
				s.selected = id
				s.revealConflict = id
				gs.host.openSettings(tabGit)
			}
			if action == "pull" || action == "sync" || action == "finish" || action == "restart-merge" {
				gs.host.refreshTree()
				for _, d := range gs.host.residentDocuments() {
					if d.space.ID == id && !d.dirty() && !d.saving {
						gs.host.withDocument(d, func() { gs.host.reload() })
					}
				}
			}
		}
	})
}

func gitScheduleResult(err error, blocked bool) gitsync.ScheduleResult {
	switch {
	case err == nil:
		return gitsync.SyncSucceeded
	case blocked || errors.Is(err, gitsync.ErrConflict):
		return gitsync.PauseSync
	case gitRetryable(err):
		return gitsync.RetrySync
	default:
		return gitsync.WaitForNextPlan
	}
}

func gitRetryable(e error) bool {
	if e == nil || errors.Is(e, gitsync.ErrChanged) || errors.Is(e, gitsync.ErrConflict) || errors.Is(e, context.Canceled) {
		return false
	}
	var api *agent.APIError
	if errors.As(e, &api) || errors.Is(e, agent.ErrStreamCut) {
		return agent.Retryable(e)
	}
	text := strings.ToLower(e.Error())
	for _, word := range []string{"authentication failed", "permission denied", "access denied", "returned error: 403", "returned error: 401"} {
		if strings.Contains(text, word) {
			return false
		}
	}
	for _, word := range []string{
		"无法连接", "could not resolve host", "could not resolve proxy", "could not connect to", "failed to connect to",
		"connection reset", "connection closed", "connection refused", "connection aborted", "network", "timeout", "timed out",
		"rpc failed", "early eof", "unexpected eof", "ssl_error_syscall", "empty reply from server",
		"returned error: 408", "returned error: 429", "returned error: 500", "returned error: 502", "returned error: 503", "returned error: 504",
	} {
		if strings.Contains(text, word) {
			return true
		}
	}
	return errors.Is(e, context.DeadlineExceeded)
}
