package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Tool output overflow retention and paginated read-back adapted from OpenCode
// (anomalyco/opencode, MIT, packages/core/src/tool-output.ts).

const (
	ToolReadOutput          = "read_tool_output"
	toolOutputRetention     = 7 * 24 * time.Hour
	toolOutputDefaultLines  = 200
	toolOutputMaxLines      = 500
	toolOutputCleanupWindow = time.Hour
)

var (
	toolOutputCleanupMu   sync.Mutex
	toolOutputLastCleanup = map[string]time.Time{}
)

func isValidToolOutputID(id string) bool {
	if !strings.HasPrefix(id, "tool_") || len(id) < 13 || len(id) > 64 {
		return false
	}
	for i := len("tool_"); i < len(id); i++ {
		ch := id[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}
	return true
}

func newToolOutputID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("tool_%016x", time.Now().UnixNano())
	}
	return "tool_" + hex.EncodeToString(b[:])
}

// spillToolOutput saves an oversized tool result to dir and returns the
// truncated preview together with instructions to paginate via read_tool_output.
// If dir is empty or writing fails, it falls back to UTF-8 truncation safely.
func spillToolOutput(dir, out string, limit int) string {
	head := truncateUTF8(out, limit)
	if dir == "" {
		return head + "\n(result cut; ask for less)"
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return head + "\n(result cut; ask for less)"
	}
	id := newToolOutputID()
	target := filepath.Join(dir, id+".txt")
	if err := writeFilePrivateAtomic(target, []byte(out)); err != nil {
		return head + "\n(result cut; ask for less)"
	}
	maybeCleanupToolOutputs(dir, time.Now())

	totalLines := strings.Count(out, "\n") + 1
	shownLines := strings.Count(head, "\n") + 1
	nextOffset := shownLines + 1
	if nextOffset > totalLines {
		nextOffset = totalLines
	}
	return fmt.Sprintf(
		"%s\n\n[Output truncated: showing %d of %d bytes (%d total lines). Full output saved as %q. Call %s(id=%q, offset=%d, limit=%d) to read further lines or pass a query to filter.]",
		head, len(head), len(out), totalLines, id, ToolReadOutput, id, nextOffset, toolOutputDefaultLines,
	)
}

func writeFilePrivateAtomic(target string, data []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".tool-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpName, 0o600)
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	ok = true
	return nil
}

func maybeCleanupToolOutputs(dir string, now time.Time) {
	toolOutputCleanupMu.Lock()
	if last, ok := toolOutputLastCleanup[dir]; ok && now.Sub(last) < toolOutputCleanupWindow {
		toolOutputCleanupMu.Unlock()
		return
	}
	toolOutputLastCleanup[dir] = now
	toolOutputCleanupMu.Unlock()
	_ = cleanupToolOutputs(dir, now, toolOutputRetention)
}

func cleanupToolOutputs(dir string, now time.Time, retention time.Duration) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	cutoff := now.Add(-retention)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".txt") {
			continue
		}
		id := strings.TrimSuffix(name, ".txt")
		if !isValidToolOutputID(id) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
	return nil
}

// ReadToolOutputSpec returns the tool specification for reading spilled tool outputs.
func ReadToolOutputSpec() ToolSpec {
	return ToolSpec{
		Name:        ToolReadOutput,
		Description: "Read paginated lines or search inside a previously truncated tool output saved by ID.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "description": "The saved tool output ID reported in the truncation notice, e.g. tool_..."},
				"offset": {"type": "integer", "description": "1-based starting line number (default 1)"},
				"limit": {"type": "integer", "description": "Maximum lines to return (default 200, max 500)"},
				"query": {"type": "string", "description": "Optional case-insensitive substring to filter matching lines before paginating"}
			},
			"required": ["id"]
		}`),
	}
}

func readToolOutputTool(dir string, byteLimit int) Tool {
	return Tool{
		Spec: ReadToolOutputSpec(),
		Run: func(_ context.Context, raw json.RawMessage) (string, error) {
			var args struct {
				ID     string `json:"id"`
				Offset int    `json:"offset"`
				Limit  int    `json:"limit"`
				Query  string `json:"query"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			id := strings.TrimSpace(args.ID)
			if !isValidToolOutputID(id) {
				return "", errors.New("invalid tool output id")
			}
			data, err := os.ReadFile(filepath.Join(dir, id+".txt"))
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return "", fmt.Errorf("saved tool output %q not found or expired", id)
				}
				return "", err
			}
			lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			offset := args.Offset
			if offset < 1 {
				offset = 1
			}
			limit := args.Limit
			if limit <= 0 {
				limit = toolOutputDefaultLines
			}
			if limit > toolOutputMaxLines {
				limit = toolOutputMaxLines
			}
			query := strings.ToLower(strings.TrimSpace(args.Query))
			type numberedLine struct {
				num  int
				text string
			}
			var matched []numberedLine
			if query != "" {
				for i, line := range lines {
					if strings.Contains(strings.ToLower(line), query) {
						matched = append(matched, numberedLine{num: i + 1, text: line})
					}
				}
			} else {
				matched = make([]numberedLine, len(lines))
				for i, line := range lines {
					matched[i] = numberedLine{num: i + 1, text: line}
				}
			}
			if len(matched) == 0 {
				return fmt.Sprintf("No lines matched %q in %s (%d total lines).", args.Query, id, len(lines)), nil
			}
			startIdx := offset - 1
			if startIdx >= len(matched) {
				return fmt.Sprintf("Offset %d is past end of %s (%d matching lines).", offset, id, len(matched)), nil
			}
			endIdx := min(startIdx+limit, len(matched))
			var b strings.Builder
			budget := byteLimit
			if budget <= 0 {
				budget = maxToolResult
			}
			actualEnd := startIdx
			for i := startIdx; i < endIdx; i++ {
				entry := fmt.Sprintf("%d: %s\n", matched[i].num, matched[i].text)
				if b.Len() > 0 && b.Len()+len(entry) > budget-256 {
					break
				}
				b.WriteString(entry)
				actualEnd = i + 1
			}
			if actualEnd < len(matched) {
				fmt.Fprintf(&b, "[Showing %d-%d of %d lines; call %s(id=%q, offset=%d, limit=%d) for more]",
					startIdx+1, actualEnd, len(matched), ToolReadOutput, id, actualEnd+1, limit)
			} else {
				fmt.Fprintf(&b, "[End of output (%d total lines)]", len(matched))
			}
			return b.String(), nil
		},
	}
}
