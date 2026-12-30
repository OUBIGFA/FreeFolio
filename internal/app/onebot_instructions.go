package app

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/space"
	"go.yaml.in/yaml/v3"
)

// Space-level persistent instructions and custom slash command templates
// adapted from OpenCode (anomalyco/opencode, MIT, instruction-discovery.ts)
// and FreeHand (microsoft/FreeHand, MIT, usercommands.py).

const (
	oneBotMaxInstructionBytes = 32 << 10
	oneBotMaxCommandBytes     = 32 << 10
	oneBotMaxCustomCommands   = 64
)

// oneBotCustomCommand is a Markdown prompt template discovered from the user's
// config directory or the active space's .freefolio/commands/ folder.
type oneBotCustomCommand struct {
	Name        string
	Description string
	Body        string
	Scope       string // "space" or "global"
}

// loadSpaceInstructions reads optional persistent OneBot instructions from
// <space>/.freefolio/instructions.md. External file-browser spaces are skipped.
func loadSpaceInstructions(sp *space.Space) string {
	if sp == nil || sp.IsExternal() || strings.TrimSpace(sp.Root) == "" {
		return ""
	}
	candidates := []string{
		filepath.Join(sp.Root, ".freefolio", "instructions.md"),
		filepath.Join(sp.Root, ".freefolio", "INSTRUCTIONS.md"),
	}
	for _, p := range candidates {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() || info.Size() == 0 {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if len(data) > oneBotMaxInstructionBytes {
			data = trimUTF8Bytes(data, oneBotMaxInstructionBytes)
		}
		if text := strings.TrimSpace(string(data)); text != "" {
			return text
		}
	}
	return ""
}

func trimUTF8Bytes(data []byte, limit int) []byte {
	if len(data) <= limit {
		return data
	}
	for limit > 0 && !utf8.RuneStart(data[limit]) {
		limit--
	}
	return data[:limit]
}

// loadOneBotCustomCommands loads Markdown slash command templates from
// <configDir>/onebot/commands/*.md and <space>/.freefolio/commands/*.md.
// Space commands override global commands with the same lowercased name.
func loadOneBotCustomCommands(configDir string, sp *space.Space) []oneBotCustomCommand {
	byName := map[string]oneBotCustomCommand{}
	loadDir := func(dir, scope string) {
		if strings.TrimSpace(dir) == "" {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			fileName := entry.Name()
			if !strings.HasSuffix(strings.ToLower(fileName), ".md") {
				continue
			}
			info, err := entry.Info()
			if err != nil || info.Size() == 0 || info.Size() > oneBotMaxCommandBytes {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, fileName))
			if err != nil {
				continue
			}
			stem := strings.TrimSuffix(fileName, filepath.Ext(fileName))
			cmd, ok := parseOneBotCustomCommand(stem, string(data), scope)
			if !ok {
				continue
			}
			key := strings.ToLower(cmd.Name)
			byName[key] = cmd
			if len(byName) >= oneBotMaxCustomCommands {
				return
			}
		}
	}
	if strings.TrimSpace(configDir) != "" {
		loadDir(filepath.Join(configDir, "onebot", "commands"), "global")
	}
	if sp != nil && !sp.IsExternal() && strings.TrimSpace(sp.Root) != "" {
		loadDir(filepath.Join(sp.Root, ".freefolio", "commands"), "space")
	}
	out := make([]oneBotCustomCommand, 0, len(byName))
	for _, cmd := range byName {
		out = append(out, cmd)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func parseOneBotCustomCommand(defaultName, raw, scope string) (oneBotCustomCommand, bool) {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	var meta struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	body := text
	if strings.HasPrefix(text, "---\n") {
		rest := text[len("---\n"):]
		if end := strings.Index(rest, "\n---"); end >= 0 {
			fm := rest[:end]
			after := rest[end+len("\n---"):]
			if after == "" || strings.HasPrefix(after, "\n") {
				_ = yaml.Unmarshal([]byte(fm), &meta)
				body = strings.TrimPrefix(after, "\n")
			}
		}
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return oneBotCustomCommand{}, false
	}
	name := sanitizeSlashCommandName(meta.Name)
	if name == "" {
		name = sanitizeSlashCommandName(defaultName)
	}
	if name == "" || isBuiltInOneBotSlash(name) {
		return oneBotCustomCommand{}, false
	}
	desc := strings.TrimSpace(meta.Description)
	if desc == "" {
		for _, line := range strings.Split(body, "\n") {
			if s := strings.TrimSpace(strings.TrimLeft(line, "#-* ")); s != "" {
				desc = collapseSingleLine(s, 48)
				break
			}
		}
	}
	return oneBotCustomCommand{
		Name:        name,
		Description: desc,
		Body:        body,
		Scope:       scope,
	}, true
}

func sanitizeSlashCommandName(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "/"))
	if s == "" || strings.ContainsAny(s, " \t\r\n/\\") {
		return ""
	}
	return s
}

func isBuiltInOneBotSlash(name string) bool {
	switch strings.ToLower(name) {
	case "plan", "compact", "clear", "new", "export", "board":
		return true
	default:
		return false
	}
}

// expandCustomCommandTemplate fills $ARGUMENTS (or $1..$9) with user arguments.
// When the template has no placeholder and arguments are supplied, they are
// appended after a blank line so user context is never dropped.
func expandCustomCommandTemplate(body, rawArgs string) string {
	args := strings.TrimSpace(rawArgs)
	hasPlaceholder := strings.Contains(body, "$ARGUMENTS")
	out := strings.ReplaceAll(body, "$ARGUMENTS", args)
	fields := strings.Fields(args)
	for i := 1; i <= 9; i++ {
		tok := "$" + string(rune('0'+i))
		if strings.Contains(out, tok) {
			hasPlaceholder = true
			val := ""
			if i-1 < len(fields) {
				val = fields[i-1]
			}
			out = strings.ReplaceAll(out, tok, val)
		}
	}
	if !hasPlaceholder && args != "" {
		out = strings.TrimRight(out, "\n") + "\n\n" + args
	}
	return strings.TrimSpace(out)
}

func (ob *qaState) refreshOneBotCustomCommands(sp *space.Space) {
	if sp == nil {
		ob.customCommands = nil
		ob.customCommandsSpace = ""
		return
	}
	ob.customCommands = loadOneBotCustomCommands(ob.host.appConfig().ConfigDir, sp)
	ob.customCommandsSpace = sp.ID
}

// resolveCustomSlashCommand checks whether input invokes a custom /command
// template and returns the expanded prompt if matched.
func (ob *qaState) resolveCustomSlashCommand(sp *space.Space, input string) (string, bool) {
	trimmed := strings.TrimSpace(input)
	if !strings.HasPrefix(trimmed, "/") {
		return "", false
	}
	rest := strings.TrimPrefix(trimmed, "/")
	name := rest
	args := ""
	if idx := strings.IndexAny(rest, " \t\n"); idx >= 0 {
		name = rest[:idx]
		args = strings.TrimSpace(rest[idx+1:])
	}
	if name == "" || isBuiltInOneBotSlash(name) {
		return "", false
	}
	ob.refreshOneBotCustomCommands(sp)
	for _, cmd := range ob.customCommands {
		if strings.EqualFold(cmd.Name, name) {
			return expandCustomCommandTemplate(cmd.Body, args), true
		}
	}
	return "", false
}
