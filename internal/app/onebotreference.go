package app

import (
	"fmt"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/spacefs"
)

type referenceSpace struct {
	id, label string
	duplicate bool
}

func (ob *qaState) referenceSpaces(current string) []referenceSpace {
	spaces := ob.host.spaces().Spaces
	counts := make(map[string]int)
	for _, other := range spaces {
		counts[strings.ToLower(other.Name)]++
	}
	var options []referenceSpace
	for index, other := range spaces {
		if other.ID == current || other.IsExternal() || other.Root == "" {
			continue
		}
		option := referenceSpace{id: other.ID, label: other.Name, duplicate: counts[strings.ToLower(other.Name)] > 1}
		if option.duplicate {
			option.label = fmt.Sprintf("%s · %d", other.Name, index+1)
		}
		options = append(options, option)
	}
	return options
}

func (ob *qaState) referenceMenu(menu *ui.Menu, current string) {
	options := ob.referenceSpaces(current)
	if len(options) == 0 || ob.qaSettings().Capabilities.Tools == agent.Unsupported {
		return
	}
	menu.Submenu(i18n.T("参考其他空间"), func(sub *ui.Menu) {
		if sub.Item(i18n.T("所有空间")).Chosen() {
			ob.input = "@spaces:* " + ob.input
		}
		sub.Separator()
		for _, option := range options {
			if sub.Item(option.label).Chosen() {
				ob.input = "@空间「" + option.label + "」 " + ob.input
			}
		}
	})
}

// referenceTools reach every other space of the turn: reading them, and
// with writable, changing their files by full local path through the edit
// tools, as the turn's own space.
func (ob *qaState) referenceTools(current string, writable bool) []agent.Tool {
	refs := make(map[string]*spacefs.FS)
	for _, option := range ob.referenceSpaces(current) {
		if fs := ob.qaSpace(option.id); fs != nil {
			refs[option.label] = fs
		}
	}
	if len(refs) == 0 {
		return nil
	}
	return []agent.Tool{agent.ReferenceTool(refs, writable)}
}

// otherSpaceRoots are the folders of the spaces other than current, whose
// files a space-wide turn may change by full local path.
func (ob *qaState) otherSpaceRoots(current string) []string {
	var roots []string
	for _, option := range ob.referenceSpaces(current) {
		if sp := ob.qaSpaceByID(option.id); sp != nil {
			roots = append(roots, sp.Root)
		}
	}
	return roots
}
