// Package chatarchive imports user-selected conversation exports as normal
// Markdown notes. Branches and message provenance survive without a service DB.
package chatarchive

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type Message struct {
	ID, Parent, Role, Time, Text string
	Attachments                  []string
}
type Conversation struct {
	ID, Title, Source string
	Messages          []Message
	Warnings          []string
	Assets            map[string][]byte
}
type Report struct {
	Created, Skipped int
	Files, Warnings  []string
}

func stringValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return time.Unix(int64(x), 0).UTC().Format(time.RFC3339)
	}
	return ""
}
func extract(v any) (string, []string) {
	var text []string
	var assets []string
	var visit func(any)
	visit = func(v any) {
		switch x := v.(type) {
		case string:
			text = append(text, x)
		case []any:
			for _, item := range x {
				visit(item)
			}
		case map[string]any:
			if a := stringValue(x["asset_pointer"]); a != "" {
				assets = append(assets, a)
			}
			if a := stringValue(x["text"]); a != "" {
				text = append(text, a)
			}
			if parts, ok := x["parts"]; ok {
				visit(parts)
			}
		}
	}
	visit(v)
	return strings.Join(text, "\n"), assets
}

func Parse(data []byte) ([]Conversation, error) {
	if len(data) > 64<<20 {
		return nil, errors.New("conversation JSON exceeds 64 MiB")
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	var list []any
	switch v := value.(type) {
	case []any:
		list = v
	case map[string]any:
		if all, ok := v["conversations"].([]any); ok {
			list = all
		} else {
			list = []any{v}
		}
	default:
		return nil, errors.New("unsupported conversation export")
	}
	var out []Conversation
	for _, raw := range list {
		v, ok := raw.(map[string]any)
		if !ok {
			return nil, errors.New("invalid conversation object")
		}
		c := Conversation{ID: stringValue(v["id"]), Title: stringValue(v["title"]), Source: stringValue(v["source"]), Assets: map[string][]byte{}}
		if c.ID == "" {
			c.ID = stringValue(v["conversation_id"])
		}
		if c.Title == "" {
			c.Title = "Conversation"
		}
		seen := map[string]bool{}
		add := func(m map[string]any, parent, fallback string) {
			id := stringValue(m["id"])
			if id == "" {
				id = fallback
			}
			if seen[id] {
				return
			}
			seen[id] = true
			role := stringValue(m["role"])
			if author, ok := m["author"].(map[string]any); ok {
				role = stringValue(author["role"])
			}
			if role == "" {
				role = "unknown"
			}
			text, assets := extract(m["content"])
			if text == "" {
				text = stringValue(m["text"])
			}
			stamp := stringValue(m["create_time"])
			if stamp == "" {
				stamp = stringValue(m["timestamp"])
			}
			c.Messages = append(c.Messages, Message{id, parent, role, stamp, text, assets})
			for _, asset := range assets {
				c.Warnings = append(c.Warnings, "Attachment requires export file: "+asset)
			}
		}
		if mapping, ok := v["mapping"].(map[string]any); ok {
			keys := make([]string, 0, len(mapping))
			for k := range mapping {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			// A parent-first traversal includes alternate replies instead of
			// selecting only current_node and silently losing other branches.
			visited := map[string]bool{}
			var visit func(string)
			visit = func(key string) {
				if visited[key] {
					return
				}
				visited[key] = true
				node, ok := mapping[key].(map[string]any)
				if !ok {
					return
				}
				parent := stringValue(node["parent"])
				if parent != "" {
					visit(parent)
				}
				if m, ok := node["message"].(map[string]any); ok {
					add(m, parent, key)
				}
			}
			for _, key := range keys {
				visit(key)
			}
			if c.Source == "" {
				c.Source = "ChatGPT export"
			}
		} else if messages, ok := v["messages"].([]any); ok {
			for i, raw := range messages {
				m, ok := raw.(map[string]any)
				if !ok {
					return nil, errors.New("invalid message")
				}
				add(m, stringValue(m["parent"]), fmt.Sprintf("message-%d", i+1))
			}
		} else {
			return nil, errors.New("conversation contains neither mapping nor messages")
		}
		if c.ID == "" {
			sum := sha256.Sum256([]byte(c.Title + fmt.Sprint(c.Messages)))
			c.ID = hex.EncodeToString(sum[:])
		}
		out = append(out, c)
	}
	return out, nil
}

func (c Conversation) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\nSource: %s\n\nConversation: `%s`\n", strings.ReplaceAll(c.Title, "\n", " "), c.Source, c.ID)
	for _, m := range c.Messages {
		fmt.Fprintf(&b, "\n## %s\n\nMessage: `%s` · parent: %s · %s\n\n%s\n", m.Role, m.ID, m.Parent, m.Time, m.Text)
		for _, asset := range m.Attachments {
			fmt.Fprintf(&b, "\nAttachment: %s\n", asset)
		}
	}
	if len(c.Warnings) > 0 {
		b.WriteString("\n## Import notes\n")
		for _, warning := range c.Warnings {
			b.WriteString("\n- " + warning)
		}
	}
	return b.String()
}

func Read(file string) ([]Conversation, error) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	if info.Size() > 256<<20 {
		return nil, errors.New("archive exceeds 256 MiB")
	}
	if strings.EqualFold(filepath.Ext(file), ".md") {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(data)
		return []Conversation{{ID: hex.EncodeToString(sum[:]), Title: strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)), Source: "Markdown export", Messages: []Message{{ID: "document", Role: "archive", Text: string(data)}}}}, nil
	}
	if !strings.EqualFold(filepath.Ext(file), ".zip") {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		return Parse(data)
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	var conversations []Conversation
	assets := map[string][]byte{}
	seen := map[string]bool{}
	var total uint64
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if !filepath.IsLocal(name) || strings.ContainsAny(name, "\\:\x00") || path.Clean(name) != name || f.Mode()&os.ModeSymlink != 0 || (!f.FileInfo().IsDir() && !f.Mode().IsRegular()) {
			return nil, fmt.Errorf("unsafe archive entry: %s", name)
		}
		if seen[strings.ToLower(name)] {
			return nil, fmt.Errorf("duplicate archive entry: %s", name)
		}
		seen[strings.ToLower(name)] = true
		if f.FileInfo().IsDir() {
			continue
		}
		if f.UncompressedSize64 > 64<<20 || total > 512<<20-f.UncompressedSize64 {
			return nil, errors.New("expanded archive exceeds limit")
		}
		total += f.UncompressedSize64
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(r, 64<<20+1))
		r.Close()
		if err != nil {
			return nil, err
		}
		if len(data) > 64<<20 {
			return nil, errors.New("archive entry exceeds limit")
		}
		if path.Base(name) == "conversations.json" {
			if conversations != nil {
				return nil, errors.New("multiple conversations.json files")
			}
			conversations, err = Parse(data)
			if err != nil {
				return nil, err
			}
		} else {
			assets[name] = data
		}
	}
	if len(conversations) == 0 {
		return nil, errors.New("conversations.json was not found")
	}
	for i := range conversations {
		c := &conversations[i]
		c.Warnings = nil
		for _, m := range c.Messages {
			for _, asset := range m.Attachments {
				target := strings.TrimPrefix(asset, "file-service://")
				data, ok := assets[target]
				if !ok {
					for name, b := range assets {
						if path.Base(name) == path.Base(target) {
							if ok {
								ok = false
								break
							}
							data, ok = b, true
						}
					}
				}
				if ok {
					c.Assets[asset] = data
				} else {
					c.Warnings = append(c.Warnings, "Missing attachment: "+asset)
				}
			}
		}
	}
	return conversations, nil
}

// Import preserves older archives. Identical imports are skipped; changed
// exports become another numbered note, including when the old note was edited.
func Import(root string, items []Conversation) (Report, error) {
	var report Report
	dir, err := vault.Resolve(root, "AI Conversations")
	if err != nil {
		return report, err
	}
	if err = os.MkdirAll(dir, 0755); err != nil {
		return report, err
	}
	for _, c := range items {
		body := c.Markdown()
		sum := sha256.Sum256([]byte(body))
		fingerprint := hex.EncodeToString(sum[:])
		identity := sha256.Sum256([]byte(c.ID))
		short := hex.EncodeToString(identity[:6])
		stem := vault.SanitizeName(c.Title)
		if stem == "" {
			stem = "Conversation"
		}
		stem += " " + short
		found := false
		entries, err := os.ReadDir(dir)
		if err != nil {
			return report, err
		}
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), stem) || !strings.HasSuffix(entry.Name(), ".md") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				return report, err
			}
			if strings.Contains(string(raw), "chat_archive_hash: "+fingerprint+"\n") {
				found = true
				break
			}
		}
		if found {
			report.Skipped++
			continue
		}
		assetDir := stem + " " + fingerprint[:8] + ".assets"
		for ref, data := range c.Assets {
			h := sha256.Sum256(data)
			name := hex.EncodeToString(h[:12]) + path.Ext(strings.TrimPrefix(ref, "file-service://"))
			full, err := vault.Resolve(dir, path.Join(assetDir, name))
			if err != nil {
				return report, err
			}
			if err = fsutil.CreateFileAtomic(full, data, 0644); err != nil {
				if !errors.Is(err, os.ErrExist) {
					return report, err
				}
				old, readErr := os.ReadFile(full)
				if readErr != nil {
					return report, readErr
				}
				if sha256.Sum256(old) != h {
					return report, errors.New("existing conversation attachment differs")
				}
			}
			body = strings.ReplaceAll(body, "Attachment: "+ref, "Attachment: ["+name+"](<"+assetDir+"/"+name+">)")
		}
		body = "---\nchat_archive_hash: " + fingerprint + "\n---\n\n" + body
		for n := 1; ; n++ {
			name := stem + ".md"
			if n > 1 {
				name = fmt.Sprintf("%s (%d).md", stem, n)
			}
			full, err := vault.Resolve(dir, name)
			if err != nil {
				return report, err
			}
			if err = fsutil.CreateFileAtomic(full, []byte(body), 0644); errors.Is(err, os.ErrExist) {
				continue
			} else if err != nil {
				return report, err
			}
			report.Files = append(report.Files, path.Join("AI Conversations", name))
			report.Created++
			break
		}
		report.Warnings = append(report.Warnings, c.Warnings...)
	}
	return report, nil
}
