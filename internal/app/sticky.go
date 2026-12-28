package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo"
)

// Keep the files ordinary Markdown. The top rail is just a view of this
// directory, never a second store of the user's notes.
const stickyFolder = "Sticky Notes"
const stickyHotkey = "CmdOrCtrl+Alt+Space"

type stickyHost interface {
	spaces() *space.State
	preferences() *prefs.Prefs
	savePrefsAsync()
	backgroundResult(func() func())
	notify(string, ...any)
	refreshTree()
	window() *mygo.Window
	interfaceFont() string
	paperIsDark() bool
	makeWindowWith(mygo.WindowOptions, func(*ui.Context), func() bool) windowHandle
	openInWindow(*space.Space, string)
	residentDocument(string, string) *document
	backToMain(*docWindow)
}

type stickyFeature struct {
	host        stickyHost
	shelf       *stickyShelf
	registered  bool
	shortcutErr string
}

type stickyCard struct {
	rel, preview string
	mod          time.Time
}

type stickyShelf struct {
	win                     windowHandle
	spaceID                 string
	cards                   []stickyCard
	selected                int
	generation              int
	loading, folded, pinned bool
	hoverStart              time.Time
	wheel                   float32
	peek                    bool
	err                     string
}

func isStickyPath(rel string) bool {
	return path.Dir(rel) == stickyFolder && strings.EqualFold(path.Ext(rel), ".md") && vault.IsMarkdown(rel)
}

func (s *stickyFeature) pinned(sp *space.Space, rel string) bool {
	return !s.host.preferences().StickyUnpinned[sp.ID+"/"+rel]
}

func (s *stickyFeature) setPin(w *docWindow) {
	w.pinned = !w.pinned
	w.win.SetAlwaysOnTop(w.pinned)
	p := s.host.preferences()
	key := w.doc.space.ID + "/" + w.doc.rel
	if w.pinned {
		delete(p.StickyUnpinned, key)
	} else {
		if p.StickyUnpinned == nil {
			p.StickyUnpinned = make(map[string]bool)
		}
		p.StickyUnpinned[key] = true
	}
	s.host.savePrefsAsync()
}

func (s *stickyFeature) moved(id, from, to string) {
	if !isStickyPath(from) {
		return
	}
	m := s.host.preferences().StickyUnpinned
	if m[id+"/"+from] {
		delete(m, id+"/"+from)
		if isStickyPath(to) {
			m[id+"/"+to] = true
		}
		s.host.savePrefsAsync()
	}
	if r := s.shelf; r != nil && r.spaceID == id {
		s.load(r)
	}
}

func (s *stickyFeature) add() { s.create(s.host.spaces().ActiveSpace(), "") }

func (s *stickyFeature) create(sp *space.Space, title string) {
	if sp == nil || sp.IsExternal() {
		s.host.notify("请先选择一个空间再新建便签")
		return
	}
	if strings.TrimSpace(title) == "" {
		title = "Note " + time.Now().Format("2006-01-02 15-04-05")
	}
	// Never create a database document from a user-entered name ending in .db.
	if !vault.IsMarkdown(title + ".md") {
		title += " Note"
	}
	id, root := sp.ID, sp.Root
	s.host.backgroundResult(func() func() {
		rel, err := vault.CreateFile(root, stickyFolder, title, ".md", "")
		return func() {
			if err != nil {
				s.host.notify("无法新建便签，%v", err)
				return
			}
			current := s.host.spaces().Get(id)
			if current == nil || current.Root != root {
				s.host.notify("便签已保存到原空间")
				return
			}
			if current == s.host.spaces().ActiveSpace() {
				s.host.refreshTree()
			}
			if r := s.shelf; r != nil && r.spaceID == id {
				r.selected = 0
				s.load(r)
			}
			s.host.openInWindow(current, rel)
		}
	})
}

// On Windows Panel creates an owned tool window before the first show.
// SkipTaskbar alone waits for Explorer to create a taskbar button first.
func stickyWindowOptions(title string, width, height int) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title: title, Width: width, Height: height, Frameless: true,
		Panel: runtime.GOOS == "windows", SkipTaskbar: true, AlwaysOnTop: true,
	}
}

func (s *stickyFeature) noteOptions(w *docWindow, n int) mygo.WindowOptions {
	opts := stickyWindowOptions(docName(w.doc.title()), 364, 302)
	opts.MinWidth, opts.MinHeight, opts.AlwaysOnTop = 288, 190, w.pinned
	if s.host.window() != nil {
		area := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
		offset := 26 * (n % 7)
		opts.Position = &mygo.Point{X: area.X + max(0, area.Width-opts.Width-32-offset), Y: area.Y + min(max(0, area.Height-opts.Height), 76+offset)}
	}
	return opts
}

func stickyButton(c *ui.Context, key string, icon *ui.SVG, label string) bool {
	return iconButton(c, key, icon, label, label, false).Clicked()
}

func (s *stickyFeature) noteBar(c *ui.Context, w *docWindow) {
	d := w.doc
	t := c.Theme()
	accent := spaceAccent(d.space.Color, t.Dark)
	ui.Row(c.Key("sticky-bar")).Height(38).Shrink(0).PaddingX(10).Gap(4).Background(t.Background.Mix(accent, 0.09)).AlignItems(ui.Center).DragWindow().Children(func() {
		if stickyButton(c, "add", iconPlus, i18n.T("新建便签")) {
			s.create(d.space, "")
		}
		if stickyButton(c, "shelf", iconSticky, i18n.T("空间便签")) {
			s.showFor(d.space)
		}
		ui.Text(c, d.space.Name).TextColor(t.Text).FontWeight(600).FontSize(12.5).SingleLine().MinWidth(0).Grow(1).Tooltip(d.title())
		if d.dirty() {
			ui.Box(c).Size(6, 6).Radius(3).Background(accent).Tooltip(i18n.T("未保存"))
		}
		if viewerPinButton(c, "pin", w.pinned).Clicked() {
			s.setPin(w)
		}
		if stickyButton(c, "main", iconWindowBack, i18n.T("在主窗口中打开")) {
			s.host.backToMain(w)
		}
		if stickyButton(c, "close", iconX, i18n.T("关闭窗口")) {
			w.win.Close()
		}
	})
}

func (s *stickyFeature) configureShortcut() {
	win := s.host.window()
	if win == nil {
		return
	}
	if s.registered {
		mygo.GlobalShortcut.Unregister(stickyHotkey)
		s.registered = false
	}
	s.shortcutErr = ""
	if !s.host.preferences().StickyShortcutEnabled {
		return
	}
	if err := mygo.GlobalShortcut.RegisterWith(stickyHotkey, mygo.GlobalShortcutOptions{Description: i18n.T("空间便签")}, func() { windowUpdate(win)(s.show) }); err != nil {
		s.shortcutErr = err.Error()
		s.host.notify("无法注册便签快捷键，%v", err)
		return
	}
	s.registered = true
}

func (s *stickyFeature) settings(c *ui.Context) {
	settingsSection(c, i18n.T("空间便签"))
	settingsGroup(c, "sticky", func() {
		key := "Ctrl+Alt+Space"
		if runtime.GOOS == "darwin" {
			key = "Cmd+Option+Space"
		}
		toggleRow(c, "sticky-key", i18n.T("启用全局便签快捷键"), fmt.Sprintf(i18n.T("FreeFolio 运行时，按 %s 打开便签栏，按 N 新建便签"), key), &s.host.preferences().StickyShortcutEnabled, func() { s.configureShortcut(); s.host.savePrefsAsync() })
		if s.shortcutErr != "" {
			ui.Text(c, s.shortcutErr).TextColor(c.Theme().Danger).Padding(12, 24)
		}
	})
}

func stickyPreview(text string) string {
	if len(text) > 1024 {
		text = text[:1024]
	}
	return strings.TrimSpace(strings.ToValidUTF8(text, ""))
}

func readStickyCards(root string) ([]stickyCard, error) {
	dir, err := vault.Resolve(root, stickyFolder)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cards []stickyCard
	for _, entry := range entries {
		rel := path.Join(stickyFolder, entry.Name())
		if !entry.Type().IsRegular() || !isStickyPath(rel) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		cards = append(cards, stickyCard{rel: rel, mod: info.ModTime()})
	}
	sort.SliceStable(cards, func(i, j int) bool { return cards[i].mod.After(cards[j].mod) })
	return cards, nil
}

// Read only a short preview of the visible cards, even in a large space.
func readStickyPreview(root, rel string) string {
	file, err := vault.Resolve(root, rel)
	if err != nil {
		return ""
	}
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf, _ := io.ReadAll(io.LimitReader(f, 1024))
	return stickyPreview(string(buf))
}

func (s *stickyFeature) load(r *stickyShelf) {
	sp := s.host.spaces().Get(r.spaceID)
	if sp == nil {
		r.err = i18n.T("空间已移除")
		return
	}
	root := sp.Root
	r.generation++
	gen := r.generation
	r.loading, r.err = true, ""
	s.host.backgroundResult(func() func() {
		cards, err := readStickyCards(root)
		return func() {
			if r != s.shelf || gen != r.generation {
				return
			}
			r.loading = false
			if err != nil {
				r.err = err.Error()
				r.redraw()
				return
			}
			r.cards = cards
			s.selectCard(r, r.selected)
		}
	})
}

func (r *stickyShelf) redraw() {
	if win, ok := r.win.(*mygo.Window); ok {
		windowUpdate(win)(func() {})
	}
}

func (s *stickyFeature) selectCard(r *stickyShelf, i int) {
	n := len(r.cards)
	if n == 0 {
		r.selected = 0
		r.redraw()
		return
	}
	r.selected = (i%n + n) % n
	r.redraw()
	sp := s.host.spaces().Get(r.spaceID)
	if sp == nil {
		return
	}
	root := sp.Root
	start := max(0, min(n-5, r.selected-2))
	end := min(n, start+5)
	rows := append([]stickyCard(nil), r.cards[start:end]...)
	gen := r.generation
	s.host.backgroundResult(func() func() {
		for j := range rows {
			rows[j].preview = readStickyPreview(root, rows[j].rel)
		}
		return func() {
			if r != s.shelf || gen != r.generation {
				return
			}
			for j, card := range rows {
				if d := s.host.residentDocument(r.spaceID, card.rel); d != nil && d.loadErr == nil && d.dirty() {
					card.preview = stickyPreview(d.text())
				}
				r.cards[start+j] = card
			}
			r.redraw()
		}
	})
}
