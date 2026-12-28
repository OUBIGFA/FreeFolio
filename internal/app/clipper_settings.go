package app

import (
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/clipper"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"os"
)

func (cf *clipperFeature) install(remove bool) {
	if cf.busy {
		return
	}
	cf.busy, cf.status = true, ""
	cfg := cf.host.appConfig()
	cf.host.backgroundResult(func() func() {
		home, err := os.UserHomeDir()
		message := ""
		if err == nil {
			if remove {
				_, err = clipper.UninstallHost(home, cfg.ConfigDir)
				message = i18n.T("已断开浏览器连接")
			} else {
				var bin string
				bin, err = os.Executable()
				if err == nil {
					var result clipper.InstallResult
					result, err = clipper.InstallHost(home, cfg.ConfigDir, bin, nil)
					message = fmt.Sprintf(i18n.T("已连接 %d 个浏览器"), result.InstalledCount)
					for _, warning := range result.Warnings {
						message += "\n" + warning
					}
				}
			}
		}
		return func() {
			cf.busy = false
			if err != nil {
				cf.status = err.Error()
			} else {
				cf.status = message
			}
		}
	})
}

func (cf *clipperFeature) settings(c *ui.Context) {
	settingsSection(c, i18n.T("浏览器剪藏"))
	settingsGroup(c, "web-clipper", func() {
		settingRow(c, "clip-extension", i18n.T("浏览器扩展"), "", func() {
			if chrome.Button(c, i18n.T("查看安装说明")).Clicked() {
				c.OpenURL(clipper.ExtensionRepoURL)
			}
		})
		settingsSeparator(c)
		settingRow(c, "clip-connection", i18n.T("浏览器连接"), "", func() {
			if chrome.Button(c, i18n.T("一键安装连接")).Disabled(cf.busy).Clicked() {
				cf.install(false)
			}
			if chrome.Button(c, i18n.T("移除连接")).Disabled(cf.busy).Clicked() {
				cf.install(true)
			}
		})
		if cf.status != "" {
			ui.Box(c).Padding(4, 0, 12, 0).Children(func() {
				settingsBanner(c, "clip-status", cf.status, "info", nil)
			})
		}
	})
}
