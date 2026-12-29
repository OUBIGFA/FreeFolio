package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/gitsync"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

type gitConflictFile struct {
	path, edit string
	edits      map[int]string
	v          gitsync.Versions
	at         int
	choices    []string
	lines      []int
	editing    bool
}

// Read just the selected file in the worker. On discovery or after resolving
// a file, open the first unresolved location without another user action.
func readGitConflict(ctx context.Context, g *gitsync.Git, repo gitsync.Repository, prefer string) (*gitConflictFile, error) {
	p := repo.Pending
	if p == nil || len(p.Conflicts) == 0 || p.Archive != "" || p.Applied {
		return nil, nil
	}
	i := slices.IndexFunc(p.Conflicts, func(c gitsync.Conflict) bool { return c.Path == prefer })
	if i < 0 {
		i = max(0, slices.IndexFunc(p.Conflicts, func(c gitsync.Conflict) bool { return !c.Resolved }))
	}
	path := p.Conflicts[i].Path
	v, err := g.ConflictVersions(ctx, repo.Root, path)
	if err != nil {
		return nil, err
	}
	f := &gitConflictFile{path: path, v: v, choices: make([]string, len(v.Blocks)), lines: make([]int, len(v.Blocks))}
	f.updateLocations()
	return f, nil
}

func (gs *gitUIState) showGitConflict(id string, f *gitConflictFile) {
	if f == nil {
		delete(gs.reviewPath, id)
		return
	}
	if gs.reviews[id] == nil {
		gs.reviews[id] = map[string]*gitConflictFile{}
	}
	prev := gs.reviews[id][f.path]
	// Keep choices and typed drafts when switching between files or refreshing.
	if prev == nil || prev.v.IDs != f.v.IDs || prev.v.Resolved != f.v.Resolved {
		gs.reviews[id][f.path] = f
	}
	gs.reviewPath[id] = f.path
}

// Switching the selected conflict reads its index stages, without rescanning
// or flushing an entire workspace just to view another excerpt.
func (gs *gitUIState) viewGitConflict(id, path string) {
	repo := gs.repos[id]
	gs.gitWork("正在读取冲突片段", func(ctx context.Context) func() {
		g, err := gs.gitEngine(ctx, id, repo.Root)
		var f *gitConflictFile
		if err == nil {
			f, err = readGitConflict(ctx, g, repo, path)
		}
		return func() {
			gs.messageSpace = id
			if err != nil {
				gs.gitError(err)
				return
			}
			gs.message = ""
			gs.showGitConflict(id, f)
		}
	})
}

// Locations are in the assembled draft, including Git's clean changes.
func (f *gitConflictFile) updateLocations() {
	line := 1
	for i, b := range f.v.Blocks {
		line += strings.Count(b.Before, "\n")
		f.lines[i] = line
		text := b.Local
		if f.choices[i] == "remote" {
			text = b.Remote
		} else if f.choices[i] == "edit" {
			text = f.edits[i]
		}
		line += strings.Count(text, "\n")
	}
}

func (f *gitConflictFile) draft() string {
	var s strings.Builder
	for i, b := range f.v.Blocks {
		s.WriteString(b.Before)
		if f.choices[i] == "remote" {
			s.WriteString(b.Remote)
		} else if f.choices[i] == "edit" {
			s.WriteString(f.edits[i])
		} else {
			s.WriteString(b.Local)
		}
	}
	s.WriteString(f.v.Tail)
	return s.String()
}

func (gs *gitUIState) gitConflictsView(c *ui.Context, id string, repo gitsync.Repository, locked, twoCol bool) {
	p := repo.Pending
	t := c.Theme()
	left := p.Remaining()
	stale := p.Stale(repo.Head)
	section := fmt.Sprintf(i18n.T("合并冲突（%d/%d 已解决）"), len(p.Conflicts)-left, len(p.Conflicts))
	if stale {
		section = i18n.T("分支提交已改变")
	} else if left == 0 {
		section = i18n.T("合并结果待应用")
	}
	heading := ui.Text(c, section).FontSize(15).FontWeight(600).Padding(16, 0, 0, 4)
	if gs.revealConflict == id {
		heading.ScrollIntoView()
		gs.revealConflict = ""
	}
	settingsGroup(c, "git-conflicts", func() {
		ui.Column(c.Key("actions")).Padding(12, 0).Gap(8).Children(func() {
			if stale {
				ui.Text(c, i18n.T("旧合并来自另一提交，重新拉取会先保留旧结果，再使用当前分支")).TextColor(t.TextMuted).FontSize(13)
			}
			ui.Row(c).Wrap().Gap(8).Children(func() {
				if stale {
					if chrome.PrimaryButton(c.Key("restart"), i18n.T("保留旧结果并重新拉取")).Disabled(locked).Clicked() {
						gs.runGit(id, "restart-merge", false)
					}
				} else {
					label := i18n.T("完成合并")
					if p.PushAfter {
						label = i18n.T("完成合并并推送")
					}
					if chrome.PrimaryButton(c.Key("finish"), label).Disabled(locked || left > 0).Clicked() {
						gs.runGit(id, "finish", false)
					}
					if chrome.Button(c.Key("abort"), i18n.T("取消合并")).Disabled(locked).Clicked() {
						gs.runGit(id, "cancel-merge", false)
					}
				}
			})
		})
		fileRows := func() {
			for _, cf := range p.Conflicts {
				row := ui.Row(c.Key(cf.Path)).Padding(8).Gap(8).AlignItems(ui.Center).Radius(controlRadius)
				if cf.Path == gs.reviewPath[id] {
					row.Background(t.SurfaceHover)
				}
				row.Children(func() {
					ink, icon, label, tone := t.Text, iconAlert, i18n.T("待解决"), ""
					if cf.Resolved {
						ink, icon, label, tone = t.Text, iconCheck, i18n.T("已解决"), "success"
					}
					ui.Icon(c, icon).FontSize(14).TextColor(ink)
					ui.Text(c, cf.Path).FontSize(14).FontWeight(600).TextColor(ink).Grow(1).MinWidth(0)
					settingsBadge(c, label, tone)
					if cf.Path != gs.reviewPath[id] {
						if chrome.Button(c.Key("view"), i18n.T("查看")).Disabled(locked).Clicked() {
							gs.viewGitConflict(id, cf.Path)
						}
					}
				})
			}
		}
		if len(p.Conflicts) > 4 {
			ui.Scroll(c.Key("files")).MaxHeight(184).PaddingEnd(scrollbarGutter + chrome.ChoiceGap).Gap(chrome.ChoiceGap).Children(fileRows)
		} else {
			ui.Column(c.Key("files")).Gap(chrome.ChoiceGap).Children(fileRows)
		}
		if f := gs.reviews[id][gs.reviewPath[id]]; f != nil {
			gs.gitConflictDetail(c.Key(f.path+"-detail"), id, f, locked || stale, twoCol)
		}
	})
}

func conflictExcerpt(c *ui.Context, label string, pieces []gitsync.ConflictSpan, exists bool) {
	t := c.Theme()
	ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(t.TextMuted)
		ui.Scroll(c.Key("excerpt")).MinHeight(40).MaxHeight(160).Padding(8, scrollbarGutter, 8, 8).Radius(controlRadius).Background(t.SurfaceHover).Children(func() {
			if !exists {
				ui.Text(c, i18n.T("此版本已删除文件")).TextColor(t.TextMuted)
				return
			}
			if len(pieces) == 0 {
				ui.Text(c, i18n.T("此处没有内容")).TextColor(t.TextMuted)
				return
			}
			spans := make([]ui.Span, 0, len(pieces))
			for _, p := range pieces {
				s := ui.Span{Text: p.Text, Color: t.Text}
				if p.Changed {
					if strings.TrimSpace(s.Text) == "" {
						s.Text = strings.NewReplacer("\r\n", "↵\n", "\n", "↵\n", "\r", "␍", "\t", "⇥", " ", "·").Replace(s.Text)
					}
					s.Color = t.Danger
					s.Weight = 600
					s.Underline = true
				}
				spans = append(spans, s)
			}
			ui.RichText(c.Key("words"), spans...).FontSize(14).FillWidth().Selectable()
		})
	})
}

func (gs *gitUIState) gitConflictDetail(c *ui.Context, id string, f *gitConflictFile, locked, twoCol bool) {
	t := c.Theme()
	v := &f.v
	ui.Column(c.Key("content")).Padding(12, 0).Gap(12).Children(func() {
		if v.Resolved {
			label := i18n.T("已保留所选完整文件")
			if v.IDs[0] == "" {
				label = i18n.T("已选择删除文件")
			}
			ui.Text(c, label).FontSize(13).TextColor(t.TextMuted)
			return
		}
		if len(v.Blocks) > 0 && !f.editing {
			ui.Row(c.Key("locations")).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, fmt.Sprintf(i18n.T("冲突 %d/%d · 合并稿第 %d 行"), f.at+1, len(v.Blocks), f.lines[f.at])).FontSize(14).FontWeight(600).TextColor(t.Text)
				if len(v.Blocks) > 1 {
					if chrome.Button(c.Key("prev"), i18n.T("上一处")).Disabled(f.at == 0).Clicked() {
						f.at--
					}
					if chrome.Button(c.Key("next"), i18n.T("下一处")).Disabled(f.at+1 == len(v.Blocks)).Clicked() {
						f.at++
					}
				}
			})
		}
		if v.Binary {
			ui.Text(c, i18n.T("此文件为二进制或内容过大，请选择完整版本")).TextColor(t.TextMuted).FontSize(13)
		}
		if len(v.Blocks) > 0 && !f.editing {
			b := v.Blocks[f.at]
			sides := func() {
				conflictExcerpt(c.Key("ours"), i18n.T("本地版本"), b.LocalSpans, v.LocalExists)
				conflictExcerpt(c.Key("theirs"), i18n.T("远端版本"), b.RemoteSpans, v.RemoteExists)
			}
			key := c.Key("sides" + strconv.Itoa(f.at))
			if twoCol {
				ui.Row(key).Gap(12).Children(sides)
			} else {
				ui.Column(key).Gap(8).Children(sides)
			}
			if v.LocalExists && v.RemoteExists {
				ui.Row(c.Key("block-choices")).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
					for _, choice := range []struct{ id, label string }{{"local", "此处用本地"}, {"remote", "此处用远端"}} {
						label := i18n.T(choice.label)
						if f.choices[f.at] == choice.id {
							label = "✓ " + label
						}
						if chrome.Button(c.Key(choice.id), label).Disabled(locked).Clicked() {
							f.choices[f.at] = choice.id
							f.updateLocations()
							if next := slices.Index(f.choices, ""); next >= 0 {
								f.at = next
							}
						}
					}
					editLabel := i18n.T("编辑此处")
					if f.choices[f.at] == "edit" {
						editLabel = "✓ " + editLabel
					}
					if chrome.Button(c.Key("manual"), editLabel).Disabled(locked).Clicked() {
						text, ok := f.edits[f.at]
						if !ok {
							text = b.Local
							if f.choices[f.at] == "remote" {
								text = b.Remote
							}
						}
						f.edit = text
						f.editing = true
					}
					if chrome.PrimaryButton(c.Key("apply"), i18n.T("采用所选片段")).Disabled(locked || slices.Contains(f.choices, "")).Clicked() {
						gs.runGit(id, "edit", false)
					}
				})
			}
		}
		if f.editing {
			ui.Text(c, i18n.T("编辑此处")).FontSize(13).FontWeight(600)
			ui.TextArea(c.Key("edit"), &f.edit).Height(84).Label(i18n.T("编辑此处")).Disabled(locked)
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if chrome.PrimaryButton(c, i18n.T("采用编辑内容")).Disabled(locked).Clicked() {
					if f.edits == nil {
						f.edits = map[int]string{}
					}
					f.edits[f.at] = f.edit
					f.choices[f.at] = "edit"
					f.editing = false
					f.updateLocations()
					if next := slices.Index(f.choices, ""); next >= 0 {
						f.at = next
					}
				}
				if chrome.Button(c, i18n.T("返回对照")).Clicked() {
					f.editing = false
				}
			})
			return
		}
		ui.Row(c.Key("whole-file")).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T("整份文件")).FontSize(12).TextColor(t.TextMuted)
			for _, choice := range []struct{ id, label string }{{"local", "采用本地版本"}, {"remote", "采用远端版本"}} {
				label := i18n.T(choice.label)
				if choice.id == "local" && !v.LocalExists {
					label = i18n.T("采用本地删除")
				}
				if choice.id == "remote" && !v.RemoteExists {
					label = i18n.T("采用远端删除")
				}
				if chrome.Button(c.Key(choice.id), label).Disabled(locked).Clicked() {
					gs.runGit(id, choice.id, false)
				}
			}
			if !v.Binary && len(v.Blocks) == 0 && v.LocalExists && v.RemoteExists && chrome.Button(c.Key("auto"), i18n.T("采用自动合并结果")).Disabled(locked).Clicked() {
				gs.runGit(id, "edit", false)
			}
		})
	})
}
