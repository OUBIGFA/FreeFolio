package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
)

type startupRecoveryHost interface {
	appConfig() Config
	spaces() *space.State
	residentDocuments() []*document
	retryStartupLayout()
	notify(string, ...any)
}

// startupRecovery protects only automatic restoration. Saved pane paths remain
// intact, so the user can retry without reconstructing a lost workspace.
type startupRecovery struct {
	host                        startupRecoveryHost
	blocked, pending            bool
	prompt, available, rendered bool
	popup                       appFloatingState
}

func (r *startupRecovery) marker() string {
	if !r.host.appConfig().StartupGuard {
		return ""
	}
	return filepath.Join(r.host.appConfig().ConfigDir, "startup.pending")
}

func (r *startupRecovery) prepare() {
	p := r.marker()
	if p == "" {
		return
	}
	b, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		r.blocked, r.prompt, r.available = true, true, true
		r.host.notify("读取启动恢复状态失败，%v", err)
		return
	}
	if len(b) > 0 && strings.TrimSpace(string(b)) != "ready" {
		r.blocked, r.prompt, r.available = true, true, true
		return
	}
	for _, sp := range r.host.spaces().Spaces {
		if sp.LastOpen != "" || sp.Split != nil {
			r.arm()
			return
		}
	}
}

func (r *startupRecovery) arm() bool {
	p := r.marker()
	if p == "" {
		return true
	}
	if err := fsutil.WriteFileAtomic(p, []byte("pending\n"), 0600); err != nil {
		r.host.notify("保存启动恢复状态失败，%v", err)
		r.blocked, r.prompt, r.available = true, true, true
		return false
	}
	r.pending, r.rendered = true, false
	return true
}

func (r *startupRecovery) frameComplete(c *ui.Context) {
	if !r.pending || r.blocked {
		return
	}
	for _, d := range r.host.residentDocuments() {
		if d.boardLoading {
			return
		}
	}
	// Wait for the following frame: building a view alone does not prove that
	// MyGo completed its layout and paint without panicking.
	if !r.rendered {
		r.rendered = true
		c.After(0)
		return
	}
	// Keep a tiny owned marker instead of erasing recovery metadata. A failed
	// write leaves the pending marker, so the next launch safely asks to retry.
	if err := fsutil.WriteFileAtomic(r.marker(), []byte("ready\n"), 0600); err != nil {
		r.host.notify("保存启动恢复状态失败，%v", err)
	}
	r.pending = false
}

func (r *startupRecovery) retry() {
	if !r.arm() {
		return
	}
	r.blocked, r.prompt, r.available = false, false, false
	r.host.retryStartupLayout()
}

func (r *startupRecovery) view(c *ui.Context) {
	if !r.prompt {
		return
	}
	w, _ := c.Size()
	styledFloatingModal(c, "startup-recovery", &r.prompt, &r.popup, func(drag func(string, func()), pin func(string)) {
		ui.Column(c).Width(min(400, max(240, w-88))).Gap(20).Children(func() {
			modalHeader(c, "recovery-head", iconHistory, i18n.T("上次未完成恢复文档"), drag, pin, nil, nil)
			ui.Row(c).Gap(12).Justify(ui.End).Children(func() {
				if chrome.Button(c.Key("dismiss"), i18n.T("稍后处理")).Clicked() {
					r.prompt = false
				}
				if chrome.PrimaryButton(c.Key("retry"), i18n.T("重新恢复")).Clicked() {
					r.retry()
				}
			})
		})
	})
}

// Native controls clear their persisted override when following a supported OS
// language; an unsupported system language uses the app's resolved fallback.
func mygoLocaleTag(preference string, preferred []string, resolved string) string {
	if preference != "" {
		return resolved
	}
	for _, tag := range preferred {
		low := strings.ToLower(tag)
		if strings.HasPrefix(low, "en") || strings.HasPrefix(low, "zh") {
			return ""
		}
	}
	return resolved
}
