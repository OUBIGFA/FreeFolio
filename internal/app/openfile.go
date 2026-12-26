package app

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func resolveSystemPath(file string) (string, error) {
	full, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(full)
}

// openSystemFile handles file associations and command-line documents. The
// deepest existing folder space wins. Loose files stay in memory for this session;
// opening a file never converts it or copies the user's document.
func (a *App) openSystemFile(file string) bool {
	full, err := resolveSystemPath(file)
	if err != nil {
		a.notify("无法打开文件；%v", err)
		return false
	}
	info, err := os.Stat(full)
	if err == nil && info.Mode().IsRegular() && model3d.Previewable(full) {
		a.model3D.open(full, func() ([]byte, error) { return readBoardBytes(full, 256<<20) })
		return true
	}
	if err != nil || !info.Mode().IsRegular() || !vault.IsDocument(full) {
		a.notify("不支持打开此文件类型：%s", filepath.Base(full))
		return false
	}
	if !a.flushForTask() {
		return false
	}
	target, rel := a.owningSpace(full)
	if target == nil {
		return a.openLooseFile(full)
	}
	return a.openSpaceFile(target, rel)
}

// System opens and drops follow folder ownership even for favorites.
// Restore suspended workspace panes before changing spaces.
func (a *App) openSpaceFile(target *space.Space, rel string) bool {
	if !a.canEnter(target.Root) || !a.leaveFileMode() {
		return false
	}
	if target != a.state.ActiveSpace() && !a.switchSpaceOnly(target.ID) {
		return false
	}
	if !a.openAnywhere(target.ID, rel) {
		return false
	}
	a.focus = false
	if a.trashView.open {
		a.trashView.close()
	}
	return true
}

// owningSpace is the deepest folder space holding full, a resolved path,
// and full's path in it; nil when full lies outside every space.
func (a *App) owningSpace(full string) (*space.Space, string) {
	var target *space.Space
	var rel string
	depth := -1
	for _, sp := range a.state.Spaces {
		if sp.IsExternal() {
			continue
		}
		root, err := filepath.EvalSymlinks(sp.Root)
		if err != nil {
			continue
		}
		r, err := filepath.Rel(root, full)
		if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
			continue
		}
		if len(root) > depth {
			target, rel, depth = sp, filepath.ToSlash(r), len(root)
		}
	}
	return target, rel
}

// looseLaunchFiles resolves the documents of a launch's command line when
// each is a regular document outside every space, which openSystemFile
// opens in the file browser; otherwise it returns nil and the launch
// restores the space as usual, leaving the files to OnOpenFile.
func (a *App) looseLaunchFiles(args []string, dir string) []string {
	files := documentArguments(args, dir)
	for i, file := range files {
		full, err := resolveSystemPath(file)
		if err != nil {
			return nil
		}
		info, err := os.Stat(full)
		if err != nil || !info.Mode().IsRegular() || !vault.IsDocument(full) || model3d.Previewable(full) {
			return nil
		}
		if sp, _ := a.owningSpace(full); sp != nil {
			return nil
		}
		files[i] = full
	}
	return files
}

// documentArguments accepts arguments without argv[0], as MyGo forwards them.
func documentArguments(args []string, workingDir string) []string {
	var files []string
	for _, file := range args {
		// Desktop launchers may pass file URLs instead of native paths.
		if u, err := url.Parse(file); err == nil && u.Scheme == "file" {
			file = filepath.FromSlash(u.Path)
			if runtime.GOOS == "windows" {
				file = strings.TrimPrefix(file, `\`)
				if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
					file = `\\` + u.Host + `\` + file
				}
			}
		}
		if !vault.IsDocument(file) && !model3d.Previewable(file) {
			continue
		}
		if !filepath.IsAbs(file) {
			file = filepath.Join(workingDir, file)
		}
		files = append(files, file)
	}
	return files
}

// launchMode applies to this launch only, including a forwarded launch.
func launchMode(args []string) string {
	for i, arg := range args {
		switch arg {
		case "--source", "--rich", "--split":
			return strings.TrimPrefix(arg, "--")
		case "--preview":
			return "split"
		case "--mode":
			if i+1 < len(args) {
				return args[i+1]
			}
		}
		if mode, ok := strings.CutPrefix(arg, "--mode="); ok {
			return mode
		}
	}
	return ""
}
func (d *document) openMode(mode string) {
	if d == nil || d.ed == nil || d.loadErr != nil || !vault.IsMarkdown(d.rel) || d.isDatabase() || (mode != "source" && mode != "split" && mode != "rich") {
		return
	}
	if d.source != (mode != "rich") {
		d.toggleMode()
	}
	d.splitInitialized = true
	d.sourceSplit = mode == "split"
}
