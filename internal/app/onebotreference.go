package app

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/spacefs"
	"github.com/egoist/mygo/ui"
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
	menu.Submenu(i18n.T("参考其他空间（只读）"), func(sub *ui.Menu) {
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

var referenceRequest = regexp.MustCompile(`(?i)^(?:(?:请|帮我|请帮我|麻烦|让\s*onebot|请你)\s*)?(?:参考|参照|读取|查看|查找|搜索|检索|对照|查阅|借鉴|按照|仿照|(?:please\s+)?(?:read|search|check|consult|refer to|use)\b)\s*(?:一下|位于|来自|the\s+)?\s*`)

func (ob *qaState) referenceTools(current, question string) []agent.Tool {
	question = strings.TrimSpace(question)
	refs := make(map[string]*spacefs.FS)
	options := ob.referenceSpaces(current)
	for _, option := range options {
		marker := "@空间「" + option.label + "」"
		if strings.HasPrefix(question, marker) {
			refs[option.label] = ob.qaSpace(option.id)
		}
	}
	if prefix := referenceRequest.FindString(question); prefix != "" {
		target := strings.TrimPrefix(question, prefix)
		if hasSpacePrefix(target, "所有") || hasSpacePrefix(target, "全部") || strings.HasPrefix(strings.ToLower(target), "all spaces ") {
			question = "@spaces:*"
		} else {
			for _, option := range options {
				if !option.duplicate && hasSpacePrefix(target, option.label) {
					refs[option.label] = ob.qaSpace(option.id)
				}
			}
		}
	}
	for _, id := range ob.pathReferences(current, question) {
		for _, option := range options {
			if option.id == id {
				refs[option.label] = ob.qaSpace(option.id)
			}
		}
	}
	if question == "@spaces:*" || strings.HasPrefix(question, "@spaces:* ") {
		for _, option := range options {
			refs[option.label] = ob.qaSpace(option.id)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	return []agent.Tool{agent.ReferenceTool(refs)}
}

func hasSpacePrefix(target, name string) bool {
	name = strings.ToLower(name)
	target = strings.ToLower(target)
	for _, label := range []string{name, "「" + name + "」", "“" + name + "”"} {
		if rest, ok := strings.CutPrefix(target, label); ok {
			rest = strings.TrimLeft(rest, " \t")
			if strings.HasPrefix(rest, "空间") || rest == "space" || strings.HasPrefix(rest, "space ") {
				return true
			}
		}
	}
	return false
}

// pathReferences returns the other spaces whose files or folders the
// question names by full local path, in any pasted form. A path belongs to
// the deepest space holding it, so paths of the current space grant none.
func (ob *qaState) pathReferences(current, question string) []string {
	text := strings.ToLower(agent.PastedPath(question))
	owners := make(map[int]string)
	depths := make(map[int]int)
	for _, sp := range ob.host.spaces().Spaces {
		if sp.IsExternal() || sp.Root == "" {
			continue
		}
		root := strings.TrimSuffix(strings.ToLower(agent.PastedPath(sp.Root)), "/")
		for from := 0; ; {
			i := strings.Index(text[from:], root)
			if i < 0 {
				break
			}
			i += from
			from = i + 1
			end := i + len(root)
			// Text may run straight into a path, as in 参考E:\Notes, so only
			// ASCII name bytes count before one.
			if (i > 0 && text[i-1] < 0x80 && pathByte(text[i-1])) || (end < len(text) && pathByte(text[end]) && text[end] != '/') {
				continue
			}
			if len(root) > depths[i] {
				owners[i], depths[i] = sp.ID, len(root)
			}
		}
	}
	var ids []string
	for _, id := range owners {
		if id != current && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// pathByte reports whether b may continue a file name, so a space folder
// matches only whole, not inside a longer name.
func pathByte(b byte) bool {
	return b >= 0x80 || b == '/' || b == '_' || b == '-' || b == '.' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z'
}
