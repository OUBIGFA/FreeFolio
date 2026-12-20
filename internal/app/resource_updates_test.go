package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
)

func TestCheckResourceUpdatesEmptyDirectory(t *testing.T) {
	app, tester := newTestApp(t)
	app.openSettings(tabResources)
	tester.Frame()
	if err := tester.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("已下载的资源暂无兼容更新") || app.resources.resourcesDownloading() || app.resources.comfyManager().Running() {
		t.Fatal("checking an empty directory should finish without downloading or starting ComfyUI")
	}
}

func TestBobResourceUpdateReal(t *testing.T) {
	dir := os.Getenv("FREEFOLIO_UPDATE_TEST_ROOT")
	if dir == "" {
		t.Skip("set FREEFOLIO_UPDATE_TEST_ROOT for the official Bob release check")
	}
	app, tester := newTestApp(t)
	root := app.resources.resourceDirectory()
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	legacy := "bob-0.1.9-linux-x86_64"
	data, err := os.ReadFile(filepath.Join(dir, legacy))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, legacy), data, 0600); err != nil {
		t.Fatal(err)
	}
	var backup string
	app.trashFile = func(name string) error {
		backup = filepath.Join(t.TempDir(), "previous")
		return os.Rename(name, backup)
	}
	tester.SetSize(1450, 1250)
	app.openSettings(tabResources)
	tester.Frame()
	if !tester.HasText("Bob 0.1.9") || !app.resources.installed["bob"] {
		t.Fatal("old Bob installation was not recognized")
	}
	if err = tester.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if app.resources.checkErr != nil {
		t.Fatal(app.resources.checkErr)
	}
	update, ok := app.resources.updates["bob"]
	if !ok || update.Version == "" {
		t.Fatal("missing new Bob release")
	}
	if os.Getenv("FREEFOLIO_SNAPSHOT") != "" {
		directory := snapshotDir(t, "")
		savePNG(t, filepath.Join(directory, "bob-update.png"), tester)
		i18n.SetLanguage("en")
		defer i18n.SetLanguage("zh-Hans")
		tester.SetSize(680, 1250)
		tester.SetDark(true)
		settle(tester)
		savePNG(t, filepath.Join(directory, "bob-update-narrow.png"), tester)
		i18n.SetLanguage("zh-Hans")
		tester.SetSize(1450, 1250)
		settle(tester)
	}
	if err = tester.Click("Bob 0.1.9 · 更新到 " + update.Version); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if job := app.resources.downloads["bob"]; job == nil || job.err != nil || job.busy != "" {
		t.Fatalf("install failed: %+v", job)
	}
	if !tester.HasText("Bob "+update.Version) || backup == "" || len(app.resources.updates) != 0 {
		t.Fatal("installed state not refreshed")
	}
	for _, restart := range []bool{false, true} {
		if restart {
			newRoot := t.TempDir()
			app.resources.setResourceDirectory(newRoot)
			if app.resources.resourceDirectory() != newRoot {
				t.Fatalf("migration failed: %v", app.resources.err)
			}
			root = newRoot
			if err = localresource.LoadVersions(root, app.cfg.ConfigDir); err != nil {
				t.Fatal(err)
			}
		}
		version, err := localresource.BobVersion(context.Background(), root)
		if err != nil || !strings.Contains(version, update.Version) {
			t.Fatalf("wrong runtime after update: %s %v", version, err)
		}
		result, err := localresource.BobEval(context.Background(), root, localresource.BobEvalRequest{Script: "part = box(1,1,1)", ModelFormat: "glb"})
		if err != nil || !result.Report.OK || len(result.ModelBytes) == 0 {
			t.Fatalf("updated engine failed: %v %+v", err, result.Report)
		}
	}
}
