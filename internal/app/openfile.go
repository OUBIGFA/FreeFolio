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

// openSystemFile handles file associations and command-line documents. The
// deepest existing folder space wins. Loose files stay in memory for this session;
// opening a file never converts it or copies the user's document.
func (a *App) openSystemFile(file string) bool {
	full, err := filepath.Abs(file)
	if err == nil {
		full, err = filepath.EvalSymlinks(full)
	}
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
	if target == nil {
		return a.openLooseFile(full)
	}
	// A system open follows folder ownership even from file mode or for a
	// favorite. Restore suspended workspace panes before changing spaces.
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
	if a.library.open {
		a.library.open, a.library.frames = false, 0
	}
	return true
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
