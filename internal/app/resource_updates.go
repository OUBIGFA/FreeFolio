package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
)

func (rs *resourceState) checkResourceUpdates() {
	if rs.busy != "" || rs.checkCancel != nil || rs.resourcesDownloading() || rs.installed == nil {
		return
	}
	root := rs.resourceDirectory()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	rs.checkCancel, rs.checkErr = cancel, nil
	rs.host.backgroundResult(func() func() {
		defer cancel()
		updates, err := localresource.CheckResourceUpdates(ctx, root, allInspectableSingleResources(), localresource.AllPacks())
		return func() {
			rs.checkCancel = nil
			if rs.resourceDirectory() == root && !errors.Is(err, context.Canceled) {
				rs.updates, rs.checkErr = updates, err
			}
		}
	})
}

func (rs *resourceState) resourceUpdatesRow(c *ui.Context) {
	var status string
	switch {
	case rs.checkCancel != nil:
		status = i18n.T("正在检查更新")
	case len(rs.updates) > 0:
		var names []string
		for _, item := range allInspectableSingleResources() {
			if _, found := rs.updates[item.ID]; found {
				names = append(names, localresource.ActiveResource(rs.dir, item).Name)
			}
		}
		for _, pack := range localresource.AllPacks() {
			if _, found := rs.updates[pack.ID]; found {
				names = append(names, pack.Name)
			}
		}
		status = fmt.Sprintf(i18n.T("可更新 %d 项 · %s"), len(names), strings.Join(names, " · "))
	case rs.updates != nil && rs.checkErr == nil:
		status = i18n.T("已下载的资源暂无兼容更新")
	default:
		status = i18n.T("检查已下载的模型和运行库")
	}
	settingDetailRow(c, "resource-updates", i18n.T("资源更新"), status, func() {
		if rs.checkCancel != nil {
			if chrome.Button(c.Key("cancel"), i18n.T("取消")).Clicked() {
				rs.checkCancel()
			}
		} else if chrome.Button(c.Key("check"), i18n.T("检查更新")).Disabled(rs.installed == nil || rs.busy != "" || rs.resourcesDownloading()).Clicked() {
			rs.checkResourceUpdates()
		}
	})
	if rs.checkErr != nil {
		settingsBanner(c, "check-error", i18n.T("无法检查更新：")+rs.checkErr.Error(), "danger", nil)
	}
}

func (rs *resourceState) resourceUpdateButton(c *ui.Context, id, name string) {
	update, ok := rs.updates[id]
	if !ok {
		return
	}
	label := fmt.Sprintf(i18n.T("更新到 %s"), update.Version)
	if chrome.Button(c.Key("update"), label).Label(name + " · " + label).Tooltip(i18n.T("下载并安装") + " · " + formatResourceBytes(update.Size)).Disabled(rs.busy != "" || rs.checkCancel != nil).Clicked() {
		rs.installResourceUpdate(id, update)
	}
}

func (rs *resourceState) installResourceUpdate(id string, update localresource.ResourceUpdate) {
	job := rs.resourceTransferFor(id)
	if job.busy != "" || rs.busy != "" || rs.checkCancel != nil {
		return
	}
	root, config := rs.resourceDirectory(), rs.host.appConfig().ConfigDir
	ctx, cancel := context.WithCancel(context.Background())
	job.busy, job.err, job.cancel = id, nil, cancel
	job.paused, job.pausing, job.stopping = false, false, false
	job.received.Store(0)
	job.total, job.ownStart, job.dependencyTotal, job.dependencyLabel = update.Size, 0, 0, ""
	job.resume = func() { job.busy = ""; rs.installResourceUpdate(id, update) }
	rs.confirm = ""
	manager := rs.comfy
	pack, comfy := localresource.ComfyPack(id)
	comfy = comfy && pack.Kind != "audio-moss"
	rs.host.backgroundResult(func() func() {
		defer cancel()
		err := update.Install(ctx, root, config, job.received.Store, rs.host.trashItem)
		if comfy && !update.Pending(root) && manager != nil {
			manager.Stop()
			manager.InvalidateCaps()
		}
		return func() {
			if !update.Pending(root) {
				for key, pending := range rs.updates {
					if !pending.Pending(root) {
						delete(rs.updates, key)
					}
				}
				if comfy {
					rs.comfyCaps = nil
				}
			}
			rs.finishResourceDownload(job, err)
		}
	})
}
