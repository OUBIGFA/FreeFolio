package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/gitsync"
)

func TestGitMergeWorkflow(t *testing.T) {
	a, mainUI := newTestApp(t)
	gs := &a.gitSync
	gs.initGitSync()
	gs.loaded = true
	id, root := a.state.Active, root(a)
	gs.selected = id
	remote, other := t.TempDir(), t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_SSH_COMMAND", "'"+filepath.ToSlash(exe)+"' -test.run=^TestSidebarSyncGitTransport$ --")
	t.Setenv("FREEFOLIO_TEST_SSH_REMOTE", remote)
	t.Setenv("GIT_SSH_VARIANT", "simple")
	for _, role := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+role+"_NAME", "Fixture")
		t.Setenv("GIT_"+role+"_EMAIL", "fixture@example.test")
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s (%v)", args, out, err)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(dir, path, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const path = "README.md"
	// Both conflicts are on one unusually long Markdown line. The rest of
	// the line and a remote-only edit must survive without filling the review.
	middle := strings.Repeat("跨语言协作安排保持原样，", 80)
	base := "# 发布安排\n" + strings.Repeat("会议记录无需展开，", 220) + "周一发布中文说明，" + middle + "工作截至四点\n甲\n乙\n丙\n丁\nend\n"
	git(remote, "init", "--bare", "-b", "main")
	git(root, "init", "-b", "main")
	write(root, path, base)
	git(root, "add", ".")
	git(root, "commit", "-m", "base")
	url := "git@github.com:example/notes.git"
	git(root, "remote", "add", "origin", url)
	git(root, "push", "-u", "origin", "main")
	git(other, "clone", "-b", "main", remote, ".")
	write(other, path, strings.NewReplacer("周一发布中文", "周五发布中英文", "四点", "八点", "end", "remote end").Replace(base))
	git(other, "commit", "-am", "remote")
	git(other, "push")
	write(root, path, strings.NewReplacer("周一", "周三", "四点", "六点").Replace(base))
	cfg := gs.gitSpaceConfig(id)
	cfg.Enabled = true
	cfg.Binding = gitsync.Binding{Root: root, URL: url, Remote: "origin", Branch: "main"}
	if !gs.saveGitSync() {
		t.Fatal(gs.message)
	}
	// gitTick normally handles editor guards on the UI thread. The isolated
	// test has no open editor for the fixture paths being updated.
	wait := func() {
		t.Helper()
		if !gs.busy {
			t.Fatal("no Git worker", gs.message)
		}
		timeout := time.After(75 * time.Second)
		for {
			select {
			case r := <-gs.guard:
				for _, p := range r.paths {
					if a.residentDocument(id, p) != nil {
						t.Fatalf("unexpected open document: %s", p)
					}
				}
				r.reply <- nil
			case apply := <-gs.done:
				gs.busy = false
				apply()
				return
			case <-timeout:
				gs.cancel()
				t.Fatal("Git worker timed out")
			}
		}
	}
	settle(mainUI)
	if err := mainUI.Click("立即同步"); err != nil {
		t.Fatal(err)
	}
	mainUI.Frame()
	if err := mainUI.ChooseMenuItem("GitHub"); err != nil {
		t.Fatal(err)
	}
	wait()
	if !a.settingsOpen || a.settingsTab != tabGit || !gs.failed || gs.repos[id].Pending == nil || !gs.repos[id].Pending.PushAfter || gs.reviewPath[id] != path {
		t.Fatal("sidebar did not locate pending file", gs.message, gs.reviewPath[id])
	}
	tt := ui.NewTester(func(c *ui.Context) { ui.Scroll(c).Fill().Children(func() { gs.settingsGitSync(c) }) }, 960, 1300)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Frame()
	}
	if !tt.HasText("冲突 1/2 · 合并稿第 2 行") {
		t.Fatal(tt.Texts())
	}
	for _, part := range []string{"三", "五", "英", "发布中"} {
		if !tt.HasText(part) {
			t.Fatalf("missing separately rendered words %q: %v", part, tt.Texts())
		}
	}
	if strings.Contains(strings.Join(tt.Texts(), ""), middle) {
		t.Fatal("unchanged paragraph leaked into review")
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		a.openSettings(tabGit)
		for _, s := range []struct {
			name string
			w, h int
			dark bool
		}{{"light", 1180, 820, false}, {"dark", 1180, 820, true}, {"narrow", 640, 760, false}} {
			mainUI.SetSize(s.w, s.h)
			mainUI.SetDark(s.dark)
			mainUI.Frame()
			mainUI.Advance(time.Second)
			savePNG(t, filepath.Join(dir, "git-conflict-"+s.name+".png"), mainUI)
		}
	}
	click("此处用本地")
	if !tt.HasText("冲突 2/2 · 合并稿第 2 行") {
		t.Fatal(tt.Texts())
	}
	click("此处用远端")
	click("采用所选片段")
	wait()
	tt.Frame()
	if gs.failed || !tt.HasText("合并结果待应用") {
		t.Fatal("failed to save choices", gs.message, tt.Texts())
	}
	// A new remote commit rejects the resumed push. The next normal sync
	// must keep the local merge, fetch the new file and push both histories.
	write(other, "later.md", "later\n")
	git(other, "add", "later.md")
	git(other, "commit", "-m", "later")
	git(other, "push")
	click("完成合并并推送")
	wait()
	tt.Frame()
	if !gs.failed || !strings.Contains(gs.message, "已在本地完成合并，推送失败") || gs.repos[id].Pending != nil {
		t.Fatal("push failure lost its phase", gs.message)
	}
	gs.runGitAction(id, "sync", false, true)
	wait()
	if gs.failed || git(root, "rev-parse", "HEAD") != git(remote, "rev-parse", "main") || gs.repos[id].Ahead != 0 || gs.repos[id].Behind != 0 {
		t.Fatal("retry did not synchronize", gs.message)
	}
	want := strings.TrimSpace(strings.NewReplacer("周一", "周三", "四点", "八点", "end", "remote end").Replace(base))
	if got := git(remote, "show", "main:"+path); got != want {
		t.Fatalf("pushed %q, want %q", got, want)
	}
}
