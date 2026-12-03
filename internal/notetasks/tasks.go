// Package notetasks keeps task metadata in ordinary Markdown text. Tasks remain
// part of their source note; the overview never owns a second copy of the task.
package notetasks

import (
	"errors"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"regexp"
	"strings"
	"time"
)

type Metadata struct {
	Due, Repeat, Reminder string
	Today                 bool
}
type Item struct {
	ID, Text, Raw string
	Ordinal       int
	Checked       bool
	Metadata      Metadata
}

var fields = regexp.MustCompile(` \[(due|repeat|remind|today):: ([^\]\r\n]+)\]`)

func parse(text string) (string, Metadata) {
	var m Metadata
	for _, field := range fields.FindAllStringSubmatch(text, -1) {
		switch field[1] {
		case "due":
			m.Due = field[2]
		case "repeat":
			m.Repeat = field[2]
		case "remind":
			m.Reminder = field[2]
		case "today":
			m.Today = field[2] == "true"
		}
	}
	return strings.TrimSpace(fields.ReplaceAllString(text, "")), m
}
func Collect(doc *document.Document) []Item {
	var items []Item
	var walk func([]*document.Block)
	walk = func(blocks []*document.Block) {
		for _, b := range blocks {
			if b.Kind == "task" {
				text, m := parse(b.Text())
				items = append(items, Item{b.ID, text, b.Text(), len(items), b.Checked, m})
			}
			walk(b.Children)
		}
	}
	walk(doc.Blocks)
	return items
}
func (m Metadata) Validate() error {
	if m.Due != "" {
		if _, e := time.Parse("2006-01-02", m.Due); e != nil {
			return errors.New("invalid due date, use YYYY-MM-DD")
		}
	}
	if m.Reminder != "" {
		if _, e := time.ParseInLocation("2006-01-02T15:04", m.Reminder, time.Local); e != nil {
			return errors.New("invalid reminder, use YYYY-MM-DDTHH:MM")
		}
	}
	if m.Repeat != "" && m.Repeat != "daily" && m.Repeat != "weekly" && m.Repeat != "monthly" {
		return errors.New("invalid recurrence")
	}
	if m.Repeat != "" && m.Due == "" {
		return errors.New("recurring tasks require a due date")
	}
	return nil
}
func suffix(m Metadata) string {
	text := ""
	for _, field := range []struct{ key, value string }{{"due", m.Due}, {"repeat", m.Repeat}, {"remind", m.Reminder}} {
		if field.value != "" {
			text += " [" + field.key + ":: " + field.value + "]"
		}
	}
	if m.Today {
		text += " [today:: true]"
	}
	return text
}

// Update checks both position and previous text, then changes one undoable
// transaction. Completing a repeat creates one next occurrence beside it.
func Update(e *document.Engine, expected Item, m Metadata, checked bool, now time.Time) error {
	if err := m.Validate(); err != nil {
		return err
	}
	items := Collect(e.Doc)
	if expected.Ordinal >= len(items) || expected.Ordinal < 0 {
		return errors.New("task no longer exists")
	}
	current := items[expected.Ordinal]
	if current.Raw != expected.Raw || current.Checked != expected.Checked {
		return errors.New("task changed, refresh the task list")
	}
	e.Edit(func() {
		var walk func(*[]*document.Block)
		walk = func(blocks *[]*document.Block) {
			for i, b := range *blocks {
				if b.ID == current.ID {
					for n := range b.Runs {
						b.Runs[n].Text = fields.ReplaceAllString(b.Runs[n].Text, "")
					}
					if len(b.Runs) == 0 {
						b.Runs = []document.Run{{Text: current.Text}}
					}
					b.Runs[len(b.Runs)-1].Text += suffix(m)
					b.Checked = checked
					if checked && !current.Checked && m.Repeat != "" {
						next := b.Clone()
						var renew func(*document.Block)
						renew = func(block *document.Block) {
							block.ID = document.NewID()
							for _, child := range block.Children {
								renew(child)
							}
						}
						renew(next)
						next.Checked = false
						date, _ := time.Parse("2006-01-02", m.Due)
						for {
							switch m.Repeat {
							case "daily":
								date = date.AddDate(0, 0, 1)
							case "weekly":
								date = date.AddDate(0, 0, 7)
							case "monthly":
								year, month, _ := date.Date()
								day := date.Day()
								first := time.Date(year, month+1, 1, 0, 0, 0, 0, date.Location())
								end := first.AddDate(0, 1, -1).Day()
								date = first.AddDate(0, 0, min(day, end)-1)
							}
							if date.Format("2006-01-02") > now.Format("2006-01-02") {
								break
							}
						}
						m.Due = date.Format("2006-01-02")
						m.Reminder = ""
						m.Today = false
						for n := range next.Runs {
							next.Runs[n].Text = fields.ReplaceAllString(next.Runs[n].Text, "")
						}
						next.Runs[len(next.Runs)-1].Text += suffix(m)
						*blocks = append(*blocks, nil)
						copy((*blocks)[i+2:], (*blocks)[i+1:])
						(*blocks)[i+1] = next
					}
					return
				}
				walk(&b.Children)
			}
		}
		walk(&e.Doc.Blocks)
	})
	return nil
}
