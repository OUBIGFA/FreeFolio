package app

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/gitsync"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// Saving the connection before login must not persist unfinished space edits
// or reschedule jobs. Private repository creation uses the same saved snapshot.
func (gs *gitUIState) persistedGitConfig() gitsync.Config {
	c := gitsync.DefaultConfig()
	c.Proxy = gs.config.Proxy
	for id, space := range gs.saved {
		copy := space
		c.Spaces[id] = &copy
	}
	return c
}

func (gs *gitUIState) proposedProxy() gitsync.ProxySettings {
	p := gs.config.Proxy
	p.Mode = gs.proxyDraft.SelectedMode()
	switch p.Mode {
	case gitsync.ProxyHTTP:
		p.HTTPAddress = strings.TrimSpace(gs.proxyDraft.HTTPAddress)
	case gitsync.ProxySOCKS:
		p.SOCKSAddress = strings.TrimSpace(gs.proxyDraft.SOCKSAddress)
	}
	return p
}

func (gs *gitUIState) setGitNetwork(n *gitsync.Network) {
	if gs.network == n {
		return
	}
	gs.network.CloseIdleConnections()
	gs.network = n
	// An avatar download may still be running. Give new requests a new client
	// and reuse its disk cache, leaving the in-flight client's route intact.
	gs.avatars = newRemoteImages(filepath.Join(gs.host.appConfig().ConfigDir, "cache", "github-avatars"))
	gs.avatars.maxAge = 24 * time.Hour
	gs.avatars.client.Transport = n
}

func (gs *gitUIState) writeGitConfig(cfg gitsync.Config) bool {
	gs.messageSpace = ""
	cfg.Proxy = gs.proposedProxy()
	n := gs.network
	if cfg.Proxy != gs.config.Proxy {
		var err error
		n, err = cfg.Proxy.Network()
		if err != nil {
			gs.gitError(err)
			return false
		}
	}
	if err := gitsync.SaveConfig(gs.host.appConfig().ConfigDir, cfg); err != nil {
		if n != gs.network {
			n.CloseIdleConnections()
		}
		gs.gitError(err)
		return false
	}
	gs.config.Proxy = cfg.Proxy
	gs.setGitNetwork(n)
	return true
}

func (gs *gitUIState) gitNetworkSettings(c *ui.Context, locked bool) {
	settingsSection(c, i18n.T("GitHub 网络连接"))
	settingsGroup(c, "git-network", func() {
		modes := []string{gitsync.ProxyDirect, gitsync.ProxySystem, gitsync.ProxyHTTP, gitsync.ProxySOCKS}
		labels := []string{i18n.T("无（直连）"), i18n.T("系统"), "HTTP(S)", "SOCKS5"}
		at := 1
		for i, m := range modes {
			if gs.proxyDraft.SelectedMode() == m {
				at = i
			}
		}
		settingDetailRow(c, "mode", i18n.T("连接方式"), "", func() {
			chrome.MenuButton(c.Key("choose"), labels[at], func(menu *ui.Menu) {
				for i, label := range labels {
					if menu.Item(label).Checked(i == at).Chosen() {
						gs.proxyDraft.Mode = modes[i]
					}
				}
			}).Label(i18n.T("选择 GitHub 连接方式")).Disabled(locked)
		})
		var address *string
		var placeholder string
		switch gs.proxyDraft.SelectedMode() {
		case gitsync.ProxyHTTP:
			address = &gs.proxyDraft.HTTPAddress
			placeholder = "http://proxy.example:8080"
		case gitsync.ProxySOCKS:
			address = &gs.proxyDraft.SOCKSAddress
			placeholder = "socks5://proxy.example:1080"
		}
		if address != nil {
			settingsSeparator(c)
			gitFieldRow(c, "endpoint-"+gs.proxyDraft.Mode, i18n.T("代理地址"), "", placeholder, address, locked)
		}
		if gs.proposedProxy() != gs.config.Proxy {
			settingsSeparator(c)
			ui.Row(c.Key("apply")).Padding(12, 0).Gap(8).AlignItems(ui.Center).Children(func() {
				settingsBadge(c, i18n.T("未保存"), "accent")
				ui.Spacer(c)
				if chrome.PrimaryButton(c.Key("save"), i18n.T("保存连接设置")).Disabled(locked).Clicked() && gs.writeGitConfig(gs.persistedGitConfig()) {
					gs.failed = false
					gs.messageSpace = ""
					gs.message = i18n.T("GitHub 连接设置已保存")
				}
			})
		}
	})
}
