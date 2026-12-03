package noteimport

import (
	"archive/tar"
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"golang.org/x/net/html"
	"io"
	"mime"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

func openJEX(name string, size int64) (*source, error) {
	if size > 256<<20 {
		return nil, errors.New("import archive exceeds 256 MiB")
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	s := &source{root: filepath.Dir(name), memory: map[string][]byte{}}
	tr := tar.NewReader(f)
	total := int64(0)
	seen := map[string]bool{}
	for {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		n := strings.TrimSuffix(h.Name, "/")
		if !safeName(n) || seen[strings.ToLower(n)] {
			return nil, fmt.Errorf("unsafe or duplicate JEX path: %s", n)
		}
		seen[strings.ToLower(n)] = true
		if h.Typeflag == tar.TypeDir {
			continue
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA {
			return nil, errors.New("JEX contains a non-regular entry")
		}
		total += h.Size
		if h.Size < 0 || h.Size > 64<<20 || total > 512<<20 {
			return nil, errors.New("expanded import archive exceeds safety limit")
		}
		b, e := io.ReadAll(io.LimitReader(tr, 64<<20+1))
		if e != nil {
			return nil, e
		}
		s.memory[n] = b
		s.files = append(s.files, n)
	}
	slices.Sort(s.files)
	return s, nil
}

type enNote struct {
	Title     string   `xml:"title"`
	Content   string   `xml:"content"`
	Created   string   `xml:"created"`
	Updated   string   `xml:"updated"`
	Tags      []string `xml:"tag"`
	SourceURL string   `xml:"note-attributes>source-url"`
	Resources []struct {
		Data string `xml:"data"`
		MIME string `xml:"mime"`
		Name string `xml:"resource-attributes>file-name"`
	} `xml:"resource"`
}

func metadata(title, created, updated string, tags []string) string {
	quote := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	var out strings.Builder
	out.WriteString("---\n")
	fmt.Fprintf(&out, "title: %s\n", quote(title))
	for _, pair := range []struct{ key, value string }{{"created", created}, {"updated", updated}} {
		key, value := pair.key, pair.value
		if value != "" {
			if t, e := time.Parse("20060102T150405Z", value); e == nil {
				value = t.Format(time.RFC3339)
			}
			fmt.Fprintf(&out, "%s: %s\n", key, quote(value))
		}
	}
	if len(tags) > 0 {
		b, _ := json.Marshal(tags)
		fmt.Fprintf(&out, "tags: %s\n", b)
	}
	out.WriteString("---\n\n")
	return out.String()
}

func convertENEX(raw []byte, write func(string, []byte) error, report *Report) error {
	var export struct {
		Notes []enNote `xml:"note"`
	}
	if err := xml.Unmarshal(raw, &export); err != nil {
		return err
	}
	if len(export.Notes) == 0 {
		return errors.New("ENEX contains no notes")
	}
	used := map[string]bool{}
	for _, note := range export.Notes {
		title := cleanTitle(note.Title)
		name := title + ".md"
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s (%d).md", title, n)
		}
		used[strings.ToLower(name)] = true
		assets := map[string]string{}
		for _, resource := range note.Resources {
			data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(resource.Data), ""))
			if err != nil {
				return err
			}
			hash := md5.Sum(data)
			id := hex.EncodeToString(hash[:])
			file := cleanTitle(resource.Name)
			if resource.Name == "" {
				exts, _ := mime.ExtensionsByType(resource.MIME)
				ext := ".bin"
				if len(exts) > 0 {
					ext = exts[0]
				}
				file = id + ext
			}
			rel := path.Join("assets", id+"-"+file)
			assets[id] = rel
			if !used[strings.ToLower(rel)] {
				if err := write(rel, data); err != nil {
					return err
				}
				used[strings.ToLower(rel)] = true
				report.Attachments++
			}
		}
		body, err := htmlMarkdown(note.Content, assets)
		if err != nil {
			return err
		}
		header := metadata(note.Title, note.Created, note.Updated, note.Tags)
		if note.SourceURL != "" {
			value, _ := json.Marshal(note.SourceURL)
			header = strings.TrimSuffix(header, "---\n\n") + "source: " + string(value) + "\n---\n\n"
		}
		if strings.Contains(body, "[Missing attachment:") {
			report.issue(name, "missing", "ENEX references an attachment absent from its resources")
		}
		if err := write(name, []byte(header+body)); err != nil {
			return err
		}
		report.Documents++
	}
	return nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
func hasClass(n *html.Node, class string) bool {
	return slices.Contains(strings.Fields(attr(n, "class")), class)
}
func findHTML(n *html.Node, pred func(*html.Node) bool) *html.Node {
	if pred(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findHTML(c, pred); found != nil {
			return found
		}
	}
	return nil
}
func htmlText(n *html.Node) string {
	if n == nil {
		return ""
	}
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(htmlText(c))
	}
	return b.String()
}
func htmlMarkdown(source string, assets map[string]string) (string, error) {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return "", err
	}
	var convert func(*html.Node) string
	convert = func(n *html.Node) string {
		if n.Type == html.TextNode {
			return n.Data
		}
		if slices.Contains([]string{"script", "style", "noscript", "nav", "footer"}, n.Data) {
			return ""
		}
		var text strings.Builder
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			text.WriteString(convert(c))
		}
		body := text.String()
		switch n.Data {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			return "\n\n" + strings.Repeat("#", int(n.Data[1]-'0')) + " " + strings.TrimSpace(body) + "\n\n"
		case "p", "div", "section", "article", "en-note":
			return "\n\n" + strings.TrimSpace(body) + "\n\n"
		case "br":
			return "\n"
		case "b", "strong":
			return "**" + body + "**"
		case "i", "em":
			return "*" + body + "*"
		case "s", "del":
			return "~~" + body + "~~"
		case "pre":
			return "\n\n```\n" + htmlText(n) + "\n```\n\n"
		case "code":
			if n.Parent != nil && n.Parent.Data == "pre" {
				return body
			}
			return "`" + body + "`"
		case "li":
			return "\n- " + strings.TrimSpace(body)
		case "blockquote":
			return "\n\n> " + strings.ReplaceAll(strings.TrimSpace(body), "\n", "\n> ") + "\n\n"
		case "a":
			link := attr(n, "href")
			if strings.Contains(link, ":") && !strings.HasPrefix(link, "https:") && !strings.HasPrefix(link, "http:") && !strings.HasPrefix(link, "mailto:") {
				return body
			}
			if strings.HasSuffix(link, ".html") {
				link = strings.TrimSuffix(link, ".html") + ".md"
			}
			return "[" + body + "](" + link + ")"
		case "img":
			return "![" + attr(n, "alt") + "](" + attr(n, "src") + ")"
		case "en-todo":
			if attr(n, "checked") == "true" {
				return "\n- [x] " + body
			}
			return "\n- [ ] " + body
		case "en-media":
			rel := assets[attr(n, "hash")]
			if rel == "" {
				return "[Missing attachment: " + attr(n, "hash") + "]" + body
			}
			prefix := ""
			if strings.HasPrefix(attr(n, "type"), "image/") {
				prefix = "!"
			}
			return prefix + "[" + path.Base(rel) + "](" + rel + ")" + body
		case "table":
			var b strings.Builder
			var rows func(*html.Node)
			rows = func(r *html.Node) {
				if r.Data == "tr" {
					var cells []string
					for c := r.FirstChild; c != nil; c = c.NextSibling {
						if c.Data == "td" || c.Data == "th" {
							cells = append(cells, strings.ReplaceAll(strings.TrimSpace(convert(c)), "\n", "<br>"))
						}
					}
					if len(cells) > 0 {
						first := b.Len() == 0
						b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
						if first {
							b.WriteString("|" + strings.Repeat(" --- |", len(cells)) + "\n")
						}
					}
					return
				}
				for c := r.FirstChild; c != nil; c = c.NextSibling {
					rows(c)
				}
			}
			rows(n)
			return "\n\n" + b.String() + "\n"
		}
		return body
	}
	return strings.TrimSpace(convert(doc)) + "\n", nil
}

func convertHTMLFile(file string, data []byte, write func(string, []byte) error, report *Report) error {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if findHTML(doc, func(n *html.Node) bool {
		return n.Data == "iframe" || n.Data == "video" || n.Data == "audio" || n.Data == "canvas"
	}) != nil {
		report.issue(file, "conversion", "Embedded media or interactive content needs review in the original export")
	}
	var memos []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && hasClass(n, "memo") {
			memos = append(memos, n)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if len(memos) > 0 {
		for i, memo := range memos {
			content := findHTML(memo, func(n *html.Node) bool { return hasClass(n, "content") })
			if content == nil {
				report.issue(file, "skipped", "Memo has no content")
				continue
			}
			date := strings.TrimSpace(htmlText(findHTML(memo, func(n *html.Node) bool { return hasClass(n, "time") })))
			var htmlBody bytes.Buffer
			html.Render(&htmlBody, content)
			body, e := htmlMarkdown(htmlBody.String(), nil)
			if e != nil {
				return e
			}
			var tags []string
			for _, word := range strings.Fields(htmlText(content)) {
				if strings.HasPrefix(word, "#") {
					tags = append(tags, strings.TrimPrefix(word, "#"))
				}
			}
			title := fmt.Sprintf("Memo %04d", i+1)
			if date != "" {
				title = cleanTitle(date)
			}
			name := fmt.Sprintf("%04d-%s.md", i+1, title)
			if e := write(name, []byte(metadata(title, date, "", tags)+body)); e != nil {
				return e
			}
			report.Documents++
		}
		return nil
	}
	body, err := htmlMarkdown(string(data), nil)
	if err != nil {
		return err
	}
	name := strings.TrimSuffix(file, path.Ext(file)) + ".md"
	if err := write(name, []byte(body)); err != nil {
		return err
	}
	report.Documents++
	return nil
}

var joplinField = regexp.MustCompile(`(?m)^([a-z_]+): (.*)$`)

type joplinRecord struct {
	title, body string
	meta        map[string]string
}

func parseJoplin(raw []byte) joplinRecord {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	r := joplinRecord{meta: map[string]string{}}
	cut := strings.LastIndex(text, "\n\nid: ")
	if cut < 0 {
		return r
	}
	head := text[:cut]
	footer := text[cut+2:]
	for _, m := range joplinField.FindAllStringSubmatch(footer, -1) {
		r.meta[m[1]] = m[2]
	}
	r.title, r.body, _ = strings.Cut(head, "\n")
	r.body = strings.TrimSpace(r.body)
	return r
}

func convertJoplin(s *source, write func(string, []byte) error, report *Report) error {
	records := map[string]joplinRecord{}
	order := []string{}
	for _, file := range s.files {
		if path.Ext(file) != ".md" {
			continue
		}
		raw, e := s.read(file)
		if e != nil {
			return e
		}
		r := parseJoplin(raw)
		if r.meta["id"] != "" {
			records[r.meta["id"]] = r
			order = append(order, r.meta["id"])
		}
	}
	paths := map[string]string{}
	used := map[string]bool{}
	var folder func(string, map[string]bool) string
	folder = func(id string, seen map[string]bool) string {
		r, ok := records[id]
		if !ok || seen[id] {
			return ""
		}
		seen[id] = true
		return path.Join(folder(r.meta["parent_id"], seen), cleanTitle(r.title))
	}
	for _, id := range order {
		r := records[id]
		if r.meta["type_"] == "1" {
			base := path.Join(folder(r.meta["parent_id"], map[string]bool{}), cleanTitle(r.title))
			name := base + ".md"
			for n := 2; used[strings.ToLower(name)]; n++ {
				name = fmt.Sprintf("%s (%d).md", base, n)
			}
			paths[id] = name
			used[strings.ToLower(name)] = true
		}
	}
	for _, file := range s.files {
		if strings.HasPrefix(file, "resources/") {
			data, e := s.read(file)
			if e != nil {
				return e
			}
			if e = write(file, data); e != nil {
				return e
			}
			id := strings.TrimSuffix(path.Base(file), path.Ext(file))
			paths[id] = file
			report.Attachments++
		}
	}
	for _, id := range order {
		r := records[id]
		if r.meta["type_"] != "1" {
			continue
		}
		if r.meta["encryption_applied"] == "1" {
			return fmt.Errorf("encrypted Joplin note must be decrypted before export: %s", r.title)
		}
		body := r.body
		if r.meta["is_todo"] == "1" {
			checked := " "
			if r.meta["todo_completed"] != "" && r.meta["todo_completed"] != "0" {
				checked = "x"
			}
			body = "- [" + checked + "] " + r.title + "\n\n" + body
		}
		for target, to := range paths {
			body = strings.ReplaceAll(body, ":/"+target, relative(paths[id], to))
		}
		var tags []string
		for _, link := range records {
			if link.meta["type_"] == "6" && link.meta["note_id"] == id {
				tags = append(tags, records[link.meta["tag_id"]].title)
			}
		}
		if e := write(paths[id], []byte(metadata(r.title, r.meta["created_time"], r.meta["updated_time"], tags)+body+"\n")); e != nil {
			return e
		}
		report.Documents++
	}
	return nil
}

func convertKnownFormats(s *source, write func(string, []byte) error, report *Report) (bool, error) {
	if s.memory != nil {
		return true, convertJoplin(s, write, report)
	}
	hasSpecial := false
	for _, file := range s.files {
		ext := strings.ToLower(path.Ext(file))
		if ext == ".enex" || ext == ".html" {
			hasSpecial = true
		}
	}
	if !hasSpecial {
		return false, nil
	}
	for _, file := range s.files {
		if strings.EqualFold(path.Ext(file), ".sy") {
			return false, nil
		}
	}
	for _, file := range s.files {
		hidden := false
		for _, part := range strings.Split(file, "/") {
			if strings.HasPrefix(part, ".") && part != ".assets" || part == "credentials" || part == "_temp" {
				hidden = true
			}
		}
		if hidden {
			continue
		}
		if slices.Contains([]string{".exe", ".dll", ".app"}, strings.ToLower(path.Ext(file))) {
			report.issue(file, "skipped", "Executable is not a note attachment")
			continue
		}
		data, err := s.read(file)
		if err != nil {
			return true, err
		}
		switch strings.ToLower(path.Ext(file)) {
		case ".enex":
			err = convertENEX(data, write, report)
		case ".html":
			err = convertHTMLFile(file, data, write, report)
		default:
			err = write(file, data)
			if path.Ext(file) == ".md" {
				report.Documents++
			} else {
				report.Attachments++
			}
		}
		if err != nil {
			return true, err
		}
	}
	return true, nil
}
