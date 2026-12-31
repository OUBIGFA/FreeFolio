package editor

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/tex"
)

// The outline docks to the right of the writing surface. Narrow panes open
// it over the page without changing the user's saved docking preference.

const (
	// outlineWidth is the room the open outline takes.
	outlineWidth = 248
	// editorOverlayInset keeps corner-anchored overlays clear of the document card border.
	editorOverlayInset = 12
	// Leave space for the document's right-margin controls beside a docked outline.
	outlineMinWidth = 136
	outlineGutter   = 40
	// outlineRow is the height of an entry.
	outlineRow    = 28
	outlineRowGap = 4
	// outlineAll is how many headings the outline builds every row for;
	// a longer one builds those in view and outlineSpare on either side.
	outlineAll   = 36
	outlineSpare = 12
	// outlineIndent is how far each heading level steps in.
	outlineIndent = 12
	// The outline stays in place while its opacity changes.
	outlineSlide = ui.MotionFadeDuration
	// Even a jump across a very long document ends within this time.
	jumpDuration = ui.MotionJumpDuration
	// Layout compensation can round the restored scroll position by a fraction
	// of a DIP. Larger changes came from manual scrolling.
	outlineJumpTolerance = 0.01
)

type outlineMode int

const (
	outlineOff      outlineMode = iota // no outline: no headings, or no host
	outlineBeside                      // the outline takes room beside the page
	outlineFloating                    // too narrow: it floats over the page
)

type outlineState struct {
	folded    map[string]bool
	left      bool
	rowHeight float32
	open      bool // the host's choice, for outlineBeside
	set       func(bool)
	mode      outlineMode
	floating  bool    // the floating outline is showing
	width     float32 // panel width available inside this editor pane
	// buttonTop is where both the « and the ≡ buttons sit, so collapsing
	// and opening keep the pointer on the button.
	buttonTop float32
	scrollMax float32
	jump      outlineJump
	// pickedID keeps the outline highlight on a heading the user explicitly
	// clicked (even near the bottom where scrollMax prevents scrolling it to
	// the top) until the user scrolls manually or the heading disappears.
	pickedID      string
	pickedScrollY float32
	// list is where the entries are scrolled; dragging is the heading
	// being dragged, whose row is built while it is out of view so that
	// the drag goes on (outlineList).
	list     ui.ScrollState
	dragging string
	// listEnd is where the entries ended in the last frame, in window
	// coordinates, within the list's box: the backing over a cover reaches it.
	listEnd float32
	// panelHovered is whether the pointer was over the floating panel in
	// the last frame, which keeps the panel open as it leaves the rail.
	panelHovered bool
	// lastActiveID and followID keep the outline list near the section being
	// read without taking over a manual scroll through the list.
	lastActiveID string
	followID     string

	headingsDoc   *document.Document
	headingsRev   uint64
	headingsKnown bool
	headingsHas   bool
	mathCache     map[outlineMathKey]*outlineMathLayout
}

type outlineMathKey struct {
	text   string
	weight int
	mask   uint64
}

type outlineMathObj struct {
	index int
	box   tex.Box
	rect  ui.Rect
	scale float32
}

type outlineMathLayout struct {
	layout  *ui.TextLayout
	objects []outlineMathObj
}

// outlineJump scrolls the page to a heading picked in the outline.
type outlineJump struct {
	id       string
	last     float32
	velocity float64 // DIPs per second
	at, end  time.Time
}

func outlineJumpSample(from, to float32, velocity, t, remaining float64, viewport float32) (float32, float64) {
	delta := float64(to - from)
	// A tangent up to 3 times the distance is monotone. On reversal,
	// allow at most a small fraction of a screen for braking.
	tangent := velocity * remaining
	if tangent*delta < 0 {
		limit := float64(viewport) * 0.2
		tangent = min(limit, max(-limit, tangent))
	} else {
		tangent = math.Copysign(min(math.Abs(tangent), 3*math.Abs(delta)), delta)
	}
	next := float64(from) + delta*t*t*(3-2*t) + tangent*t*(1-t)*(1-t)
	// This is the derivative of the normalized segment above, divided by
	// its remaining wall time. Keeping the exact derivative makes each
	// rebuilt remainder join the preceding frame with continuous velocity.
	nextVelocity := (1 - t) * (6*t*delta + (1-3*t)*tangent) / remaining
	return float32(next), nextVelocity
}

func (e *Editor) stopOutlineJump() {
	if e.outlineState.jump.id != "" {
		e.outlineState.pickedID = ""
		e.outlineState.jump = outlineJump{}
	}
}

// hasHeadings reports whether the outline has more than the page title to
// list.
func (e *Editor) hasHeadings() bool {
	s := &e.outlineState
	rev := e.Revision()
	if s.headingsKnown && s.headingsDoc == e.Doc {
		if s.headingsRev == rev {
			return s.headingsHas
		}
		if change, ok := e.TextChangeSince(s.headingsRev); ok {
			if leaf, exists := e.Engine.LeafByID(change.ID); exists && leaf.Block.Kind != "heading" {
				s.headingsRev = rev
				return s.headingsHas
			}
		}
	}
	has := false
	for i, b := range e.Doc.Blocks {
		if i > 0 && b.Kind == "heading" && b.Text() != "" {
			has = true
			break
		}
	}
	s.headingsDoc, s.headingsRev, s.headingsKnown, s.headingsHas = e.Doc, rev, true, has
	return has
}

// hasBookmarks reports whether the outline has bookmarks to list.
func (e *Editor) hasBookmarks() bool {
	if len(e.bookmarks.marks) == 0 || e.bookmarks.toggle == nil {
		return false
	}
	for _, b := range e.Doc.Blocks {
		if _, ok := e.bookmarks.marks[b.ID]; ok {
			return true
		}
	}
	return false
}

// fitOutline uses the clear right margin of the visible content. Wide blocks
// can extend past the writing column; then only a temporary overlay fits.
func (e *Editor) fitOutline(o Options) {
	s := &e.outlineState
	s.open, s.set = o.Outline, o.SetOutline
	s.left = o.OutlineLeft
	s.rowHeight = 28
	if o.OutlineDensity == "compact" {
		s.rowHeight = 24
	}
	if o.OutlineDensity == "comfortable" {
		s.rowHeight = 36
	}
	width := o.OutlineWidth
	if width == 0 {
		width = outlineWidth
	}
	width = min(400, max(160, width))
	s.mode = outlineOff
	if s.set == nil || !(e.hasHeadings() || e.hasBookmarks()) {
		s.floating, s.panelHovered = false, false
		return
	}
	margin := (o.Width - pageColumn(o.Width, o.Column)) / 2
	// Query the existing viewport indexes after layout and scroll updates, so
	// offscreen tables neither close the outline nor require a document scan.
	for i := range e.visibleRows(0) {
		r := e.indexedRow(i).rect
		if s.left {
			margin = min(margin, r.X)
		} else {
			margin = min(margin, o.Width-r.X-r.W)
		}
	}
	for i := range e.visibleDecorations(0) {
		r := e.indexedDecoration(i).rect
		if s.left {
			margin = min(margin, r.X)
		} else {
			margin = min(margin, o.Width-r.X-r.W)
		}
	}
	available := margin - outlineGutter
	s.mode = outlineFloating
	s.width = min(width, o.Width)
	if available >= outlineMinWidth {
		s.mode = outlineBeside
		s.width = min(width, available)
		s.floating, s.panelHovered = false, false
	}
	s.buttonTop = pageTop + 12
	if margin < 96 {
		s.buttonTop = editorOverlayInset
	}
}

// OutlineOpen reports whether the outline shows.
func (e *Editor) OutlineOpen() bool {
	s := &e.outlineState
	return s.mode == outlineBeside && s.open || s.mode == outlineFloating && s.floating
}

// ToggleOutline opens or collapses the outline: beside the page it is the
// reader's lasting choice, over a narrow page it shows until dismissed.
func (e *Editor) ToggleOutline() {
	s := &e.outlineState
	switch s.mode {
	case outlineBeside:
		if s.set != nil {
			s.set(!s.open)
			s.open = !s.open
		}
	case outlineFloating:
		s.floating = !s.floating
	}
}

// jumpTo keeps the current velocity across clicks. Nearby sections need
// less travel time. Beyond three screens the deadline stays fixed.
func (e *Editor) jumpTo(c *ui.Context, id string, y float32) {
	e.scrollGlide.active = false
	e.scrollTrip = scrollTrip{}
	s := &e.outlineState
	to := min(max(0, y-24), s.scrollMax)
	s.pickedID, s.pickedScrollY = id, to
	distance := abs32(to - e.Scroll.Y)
	if c.Preferences().ReduceMotion || distance < 0.5 {
		e.Scroll.Y = to
		s.jump = outlineJump{}
		c.After(0)
		return
	}
	if abs32(s.jump.last-e.Scroll.Y) > outlineJumpTolerance {
		s.jump = outlineJump{}
	}
	if s.jump.id == id {
		return
	}
	fraction := min(1, distance/max(1, 3*e.viewport))
	d := ui.MotionControlDuration + time.Duration(float32(jumpDuration-ui.MotionControlDuration)*fraction)
	now := c.Now()
	s.jump = outlineJump{id: id, last: e.Scroll.Y, velocity: s.jump.velocity, at: now, end: now.Add(d)}
	c.AnimationFrame()
}

// stepJump samples the remaining cubic Hermite segment with a resting
// endpoint. Rebuilding only the remainder lets shaping move the target
// without replaying elapsed time or moving the current frame.
func (e *Editor) stepJump(c *ui.Context) {
	s := &e.outlineState
	j := &s.jump
	if j.id == "" {
		return
	}
	hi, ok := e.handleIDs[j.id]
	if !ok || abs32(e.Scroll.Y-j.last) > outlineJumpTolerance {
		e.stopOutlineJump()
		return
	}
	to := min(max(0, e.indexedHandle(hi).top-24), s.scrollMax)
	s.pickedScrollY = to
	now := c.Now()
	if !now.Before(j.end) || c.Preferences().ReduceMotion {
		e.Scroll.Y = to
		s.jump = outlineJump{}
		return
	}
	if now.After(j.at) {
		remaining := j.end.Sub(j.at).Seconds()
		t := now.Sub(j.at).Seconds() / remaining
		next, velocity := outlineJumpSample(j.last, to, j.velocity, t, remaining, e.viewport)
		e.Scroll.Y = min(s.scrollMax, max(0, next))
		j.velocity = velocity
		j.last, j.at = e.Scroll.Y, now
	}
	c.AnimationFrame()
}

// The arrow points where the outline goes: toward its dock edge to fold
// it, toward the page to unfold it.
func (e *Editor) outlineToggleIcon(open bool) *ui.SVG {
	if e.outlineState.left == open {
		return iconChevronRight
	}
	return iconChevronLeft
}

// The outline is anchored to the pane, independently of document scrolling.
func (e *Editor) outlineView(c *ui.Context, pane ui.Element) {
	s := &e.outlineState
	if s.mode == outlineOff {
		return
	}
	e.headingBreadcrumb(c)
	if s.mode == outlineFloating {
		e.floatingOutline(c, pane)
		return
	}
	t := c.Theme()
	// Keep the full scrollbar hit area clear, including while the outline fades.
	// An overlay in this lane steals hover and presses from the page scroll.
	barWidth := (ui.ScrollbarStyle{}).Resolve(t).TrackWidth
	target := float32(0)
	if e.OutlineOpen() {
		target = 1
	}
	shown := pane.AnimateTo("outline-open", target, ui.MotionFade)
	// Over a cover the outline stands on a backing of the page's color, so
	// its entries stay legible on any picture; past the cover it blends in.
	covered := e.header.coverRect.H > 0
	if shown < 1 {
		open := ui.ButtonBase(c.Key("outline-open")).Absolute().Right(barWidth+24).Top(s.buttonTop).Size(28, 28).Radius(8).Center().
			Label(i18n.T("展开目录")).Tooltip(i18n.T("展开目录")).KeepFocus().Cursor(ui.CursorPointer).Opacity(1 - shown)
		if s.left {
			open.Left(barWidth + 24)
		}
		color := t.Text.Alpha(.55)
		switch {
		case open.Hovered():
			open.Background(t.Background.Mix(t.Text, .06))
			color = t.Text.Alpha(.85)
		case covered:
			open.Background(t.Background)
		}
		open.Children(func() { ui.Icon(c, e.outlineToggleIcon(true)).FontSize(18).TextColor(color) })
		if open.Clicked() {
			e.ToggleOutline()
		}
	}
	if shown <= 0 {
		return
	}
	// The page position buttons stand at the margin's foot, under the
	// outline's list.
	bottom := float32(16)
	if e.scrollEndsShown() {
		bottom += scrollEndsH + 16
	}
	if top := s.buttonTop - 8; covered && s.listEnd > 0 {
		backing := ui.Box(c.Key("outline-backing")).Absolute().Right(barWidth + 4).Top(top).Width(s.width - 12).
			Height(max(0, s.listEnd-pane.LayoutBounds().Y-top)).Radius(12).Background(t.Background).Opacity(shown)
		if s.left {
			backing.Left(barWidth + 8)
		}
	}
	panel := ui.Column(c.Key("outline")).Absolute().Right(barWidth).Top(0).Width(s.width).Height(e.viewport).
		Padding(s.buttonTop, scrollbarGutter, bottom, 20).Gap(12).Opacity(shown)
	if s.left {
		panel.Left(barWidth)
	}
	panel.Children(func() {
		close := ui.ButtonBase(c.Key("outline-close")).Size(28, 28).Radius(8).Center().AlignSelf(ui.End).
			Margin(0, scrollbarGutter, 0, 0).
			Label(i18n.T("收起目录")).Tooltip(i18n.T("收起目录")).KeepFocus().Cursor(ui.CursorPointer)
		color := t.Text.Alpha(.55)
		if close.Hovered() {
			close.Background(t.Text.Alpha(.06))
			color = t.Accent
		}
		close.Children(func() { ui.Icon(c, e.outlineToggleIcon(false)).FontSize(18).TextColor(color) })
		if close.Clicked() {
			e.ToggleOutline()
		}
		e.outlineList(c)
	})
}

// Over a narrow page the outline is a rail at the page's right edge: a
// short line per heading, stepped in by level, the section being read in
// the accent color. Hovering the rail opens the outline as a small panel
// as tall as its entries, on a hairline border without a heavy shadow; a
// click on the rail keeps it open until a press outside or Escape.
const (
	railStepMax   = 10 // the most room a heading's line takes on the rail
	railStepMin   = 4
	railLineMax   = 16 // the line of a top-level heading
	railLineMin   = 6
	railWidth     = 28
	floatPanelMax = 0.6 // of the view's height
)

func (e *Editor) floatingOutline(c *ui.Context, pane ui.Element) {
	s := &e.outlineState
	t := c.Theme()
	right := max(float32(6), (ui.ScrollbarStyle{}).Resolve(t).TrackWidth)
	n := len(e.outline)
	active := e.activeOutline()
	top := e.outlineTopLevel()
	// The rail takes at most half the view; a longer outline shows the
	// lines around the section being read.
	railMax := max(80, e.viewport*0.5)
	step := min(float32(railStepMax), max(railStepMin, railMax/float32(max(n, 1))))
	count := min(n, max(1, int(railMax/step)))
	from := min(max(0, active-count/2), n-count)
	rail := ui.ButtonBase(c.Key("outline-open")).Absolute().Right(right).Top(s.buttonTop).
		Width(railWidth).Height(float32(count)*step + 12).
		Label(i18n.T("展开目录")).KeepFocus().Cursor(ui.CursorPointer).Expanded(s.floating)
	if s.left {
		rail.Left(right)
	}
	railHovered := rail.Hovered()
	rail.Draw(func(p *ui.Painter, r ui.Rect) {
		for i := range count {
			item := e.indexedOutline(from + i)
			w := max(float32(railLineMin), railLineMax-float32(min(item.level-top, 4))*3)
			color := t.Text.Alpha(.22)
			if railHovered {
				color = t.Text.Alpha(.38)
			}
			if from+i == active {
				color = t.Accent
			}
			y := r.Y + 6 + float32(i)*step + step/2 - 1
			p.Fill(ui.Rect{X: r.X + r.W - 6 - w, Y: y, W: w, H: 2}, color, 1)
		}
	})
	if rail.Clicked() {
		s.floating = !s.floating
	}
	open := s.floating || railHovered || s.panelHovered
	shown := pane.AnimateTo("outline-float", boolFloat(open), ui.MotionFade)
	if shown <= 0 {
		s.panelHovered = false
		return
	}
	// As tall as its entries, within floatPanelMax of the view: the list
	// scrolls past that.
	panel := ui.Column(c.Key("outline")).Absolute().Right(right).Top(max(float32(editorOverlayInset), s.buttonTop-6)).
		Width(max(80, s.width-right-6)).MaxHeight(max(120, e.viewport*floatPanelMax)).Padding(8, 4, 8, 8).Radius(12).
		Background(e.page.Popover).Border(1, t.Text.Alpha(.12)).KeepFocus().
		Role(ui.RoleDialog).Label(i18n.T("目录")).Opacity(shown)
	panel.Children(func() { e.outlineList(c) })
	if s.left {
		panel.Left(right)
	}
	s.panelHovered = panel.Hovered()
	if s.floating && !railHovered && panel.PressedOutside() || s.floating && c.Shortcut(0, ui.KeyEscape) {
		s.floating = false
	}
}

func boolFloat(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// activeOutline is the entry of the section being read, or of the
// heading the user explicitly selected in the outline.
func (e *Editor) activeOutline() int {
	active := max(0, sort.Search(len(e.outline), func(i int) bool { return e.indexedOutline(i).y > e.Scroll.Y+96 })-1)
	if e.outlineState.jump.id != "" {
		// A jump marks where it goes at once, not each heading it passes.
		for i, item := range e.outline {
			if item.id == e.outlineState.jump.id {
				return i
			}
		}
		return active
	}
	if e.outlineState.pickedID != "" {
		if d := e.Scroll.Y - e.outlineState.pickedScrollY; d > 1 || d < -1 {
			e.outlineState.pickedID = ""
			return active
		}
		for i, item := range e.outline {
			if item.id == e.outlineState.pickedID {
				return i
			}
		}
		e.outlineState.pickedID = ""
	}
	return active
}

// headingBreadcrumb keeps the current section and its parent reachable when the
// heading has scrolled off the page. It sits inside the editor pane with
// symmetric corner clearance and stays clear of the outline and scrollbar.
func (e *Editor) headingBreadcrumb(c *ui.Context) {
	// Keep the path stable instead of flashing every intermediate heading.
	y := e.Scroll.Y
	if e.outlineState.jump.id != "" {
		y = e.outlineState.pickedScrollY
	}
	if len(e.outline) < 2 || y < 48 || e.width < 260 {
		return
	}
	i := sort.Search(len(e.outline), func(i int) bool { return e.indexedOutline(i).y >= y }) - 1
	if i < 0 {
		return
	}
	current := *e.indexedOutline(i)
	t := c.Theme()
	barWidth := (ui.ScrollbarStyle{}).Resolve(t).TrackWidth
	opposite := barWidth + editorOverlayInset
	if e.outlineState.mode == outlineBeside && e.OutlineOpen() {
		opposite = max(opposite, barWidth+e.outlineState.width+editorOverlayInset)
	} else if e.outlineState.mode == outlineFloating {
		opposite = max(opposite, max(float32(6), barWidth)+railWidth+editorOverlayInset)
	}
	anchorInset := float32(editorOverlayInset)
	if e.outlineState.left {
		anchorInset = barWidth + editorOverlayInset
	}
	maxW := max(120, e.width-anchorInset-opposite)
	row := ui.Row(c.Key("heading-path")).Absolute().Top(editorOverlayInset).MaxWidth(maxW).
		Height(28).Padding(2, 3).Radius(8).AlignItems(ui.Center).
		Background(e.page.Popover).Border(1, e.page.CodeBorder).Clip()
	if e.outlineState.left {
		row.Right(anchorInset)
	} else {
		row.Left(anchorInset)
	}
	row.Children(func() {
		add := func(item outlineItem) {
			b := ui.ButtonBase(c.Key(item.id)).PaddingX(7).Height(22).Radius(6).MinWidth(0).Shrink(1).
				AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(item.text).KeepFocus()
			tooltipIfTruncated(b, item.text)
			ink := t.TextMuted
			if b.Hovered() {
				b.Background(e.page.Hover)
				ink = t.Text
			}
			b.Children(func() {
				ui.Text(c, e.outlineHeadingLabel(item)).FontSize(13).SingleLine().TextColor(ink)
			})
			if b.Clicked() {
				e.jumpTo(c, item.id, item.y)
			}
		}
		for j := i - 1; j >= 0; j-- {
			if e.outline[j].level < current.level {
				add(*e.indexedOutline(j))
				ui.Text(c, "›").FontSize(12).TextColor(t.TextMuted).NoWrap().Shrink(0)
				break
			}
		}
		add(current)
	})
}

// outlineTopLevel is the level of the outline's highest heading, from
// which the entries step in.
func (e *Editor) outlineTopLevel() int {
	top := 6
	for _, item := range e.outline {
		top = min(top, item.level)
	}
	return top
}

// outlineList lists the entries: the section being read in the accent
// color, a click scrolling to it, a heading dragged onto another moving
// its section before it.
func (e *Editor) outlineList(c *ui.Context) {
	t := c.Theme()
	title := ""
	if len(e.Doc.Blocks) > 0 {
		title = e.Doc.Blocks[0].ID
	}
	active := e.activeOutline()
	top := e.outlineTopLevel()
	// Only the rows near what the list shows are built: a long page has
	// thousands of headings, and building each one every frame was most of
	// a frame. Spacers keep the rows out of view taking their room.
	s := &e.outlineState
	var visible []int
	count := len(e.outline)
	if len(s.folded) > 0 {
		skip := 0
		for i, item := range e.outline {
			if skip != 0 && item.level > skip {
				continue
			}
			skip = 0
			visible = append(visible, i)
			if s.folded[item.id] {
				skip = item.level
			}
		}
		count = len(visible)
	}
	original := func(i int) int {
		if visible != nil {
			return visible[i]
		}
		return i
	}
	rowStep := s.rowHeight + outlineRowGap
	activeID := ""
	if active >= 0 && active < len(e.outline) {
		activeID = e.outline[active].id
	}
	if s.lastActiveID == "" {
		s.lastActiveID = activeID
	} else if activeID != "" && activeID != s.lastActiveID {
		s.followID = activeID
		s.lastActiveID = activeID
	}
	scroll := ui.Scroll(c.Key("outline-scroll")).Grow(1).MinHeight(0).PaddingEnd(scrollbarGutter + outlineRowGap).Gap(outlineRowGap).TrackScroll(&s.list)
	if s.followID == activeID && activeID != "" {
		activePos := -1
		for i := 0; i < count; i++ {
			if original(i) == active {
				activePos = i
				break
			}
		}
		box := scroll.LayoutBounds()
		// Wait until the scroll container has reported its viewport and content
		// range. The next frame then applies the pending follow request.
		if activePos >= 0 && box.H > 0 && (count <= outlineAll || s.list.MaxY > 0) {
			y := min(max(s.list.Y, 0), s.list.MaxY)
			top := float32(activePos) * rowStep
			bottom := top + s.rowHeight
			if top < y {
				y = top
			} else if bottom > y+box.H {
				y = bottom - box.H
			}
			y = min(max(y, 0), s.list.MaxY)
			if abs32(y-s.list.Y) > 0.5 {
				s.list.Y = y
				c.After(0)
			}
			s.followID = ""
		}
	}
	from, to := 0, count
	if count > outlineAll {
		// Y may be set past the end (the container clamps it as it lays
		// out); MaxY is how far the last frame let it go.
		y := max(0, min(s.list.Y, s.list.MaxY))
		from = min(count, max(0, int(y/rowStep)-outlineSpare))
		to = min(count, from+int(e.viewport/rowStep)+2*outlineSpare)
	}
	dragAt := -1
	if s.dragging != "" {
		for i := range count {
			if e.outline[original(i)].id == s.dragging {
				dragAt = i
				break
			}
		}
	}
	dragging := ""
	var tail ui.Element
	scroll.Children(func() {
		// Keep the offscreen drag source at its original keyed position, with
		// spacers for everything between it and the visible rows.
		cursor := 0
		rows := func(a, z int) {
			if a >= z {
				return
			}
			if a > cursor {
				ui.Box(c.Key("outline-gap:" + strconv.Itoa(cursor))).Height(float32(a-cursor)*rowStep - outlineRowGap)
			}
			for i := a; i < z; i++ {
				idx := original(i)
				item := *e.indexedOutline(idx)
				on := idx == active
				row := ui.ButtonBase(c.Key("outline:"+item.id)).Height(s.rowHeight).Radius(8).Justify(ui.Start).
					Padding(0, 12, 0, 8+float32(min(item.level-top, 4))*outlineIndent).
					Label(i18n.T("跳到 ") + item.text).KeepFocus().Cursor(ui.CursorPointer)
				tooltipIfTruncated(row, item.text)
				if item.id != title {
					row.Drag(outlineDrag{item.id})
				}
				level := row.AnimateTo("selected", boolFloat(on), ui.MotionFeedback)
				if level > 0 || row.Hovered() {
					fill := t.Accent.Alpha(.08 * level)
					if row.Hovered() {
						fill = t.Text.Alpha(.05).Mix(t.Accent.Alpha(.08), level)
					}
					row.Background(fill)
				}
				// A section dragged onto a heading goes before it.
				dragged, over := ui.DragOver[outlineDrag](row)
				over = over && dragged.id != item.id && item.id != title
				if d, ok := ui.Drop[outlineDrag](row); ok && d.id != item.id && item.id != title {
					e.Engine.MoveSection(d.id, item.id)
				}
				if row.Dragging() {
					row.Opacity(.4)
					dragging = item.id
				}
				if over {
					row.Draw(func(p *ui.Painter, r ui.Rect) {
						p.Fill(ui.Rect{X: r.X, Y: r.Y - 3, W: r.W, H: 2}, t.Accent, 1)
					})
				}
				color, weight := t.Text.Alpha(.72), 400
				if on {
					color, weight = t.Accent, 500
				}
				row.Children(func() {
					ui.Row(c).Grow(1).MinWidth(0).Justify(ui.Start).AlignItems(ui.Center).Children(func() {
						if om := e.outlineMathRow(item, weight); om != nil {
							ui.Box(c.Key("outline-math:" + item.id)).Height(s.rowHeight).MinWidth(0).Shrink(1).Grow(1).
								Draw(func(p *ui.Painter, r ui.Rect) { e.paintOutlineMath(p, r, om, color, weight, t) })
						} else {
							ui.Text(c, e.outlineHeadingLabel(item)).FontSize(14).FontWeight(weight).TextColor(color).SingleLine().MinWidth(0).Shrink(1)
						}
					})
					// Keep all heading labels aligned by depth, with disclosure at the end.
					if idx+1 < len(e.outline) && e.outline[idx+1].level > item.level {
						folded := s.folded[item.id]
						icon, tip := iconChevron, i18n.T("折叠子章节")
						if folded {
							icon, tip = iconChevronRight, i18n.T("展开子章节")
						}
						toggle := ui.ButtonBase(c.Key("fold:" + item.id)).Width(22).Shrink(0).Height(s.rowHeight).Center().KeepFocus().Label(tip)
						if folded || row.Hovered() || toggle.Hovered() || toggle.FocusVisible() || row.FocusVisible() {
							toggle.Children(func() { ui.Icon(c, icon).FontSize(14).TextColor(t.TextMuted) })
						}
						if toggle.Clicked() {
							if s.folded == nil {
								s.folded = map[string]bool{}
							}
							if folded {
								delete(s.folded, item.id)
							} else {
								s.folded[item.id] = true
							}
							c.After(0)
						}
					}
				})
				if row.Clicked() {
					e.jumpTo(c, item.id, item.y)
				}
			}
			cursor = z
		}
		if dragAt >= 0 && dragAt < from {
			rows(dragAt, dragAt+1)
		}
		rows(from, to)
		if dragAt >= to {
			rows(dragAt, dragAt+1)
		}
		if cursor < count {
			ui.Box(c.Key("outline-gap:" + strconv.Itoa(cursor))).Height(float32(count-cursor)*rowStep - outlineRowGap)
		}
		// Below the last heading: the end of the document.
		end := ui.Box(c.Key("outline-end")).Height(16)
		_, over := ui.DragOver[outlineDrag](end)
		if d, ok := ui.Drop[outlineDrag](end); ok {
			e.Engine.MoveSection(d.id, "")
		}
		if over {
			end.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(ui.Rect{X: r.X, Y: r.Y + 1, W: r.W, H: 2}, t.Accent, 1)
			})
		}
		e.bookmarkSection(c)
		tail = ui.Box(c.Key("outline-tail"))
	})
	s.dragging = dragging
	box := scroll.LayoutBounds()
	if end := min(tail.LayoutBounds().Y, box.Y+box.H); end != s.listEnd {
		s.listEnd = end
		c.After(0)
	}
}

func (e *Editor) outlineMathRow(item outlineItem, weight int) *outlineMathLayout {
	if !strings.ContainsRune(item.text, '$') {
		return nil
	}
	leaf, hasLeaf := e.Engine.LeafByID(item.id)
	var all []inlineToken
	if hasLeaf {
		all = inlineTokensInBlock(leaf.Block, item.text)
	} else {
		all = inlineTokens(item.text)
	}
	if len(all) == 0 {
		return nil
	}
	var tokens []inlineToken
	var mask uint64
	cand := 0
	for _, tok := range all {
		if tok.note != "" {
			continue
		}
		allowed := true
		if hasLeaf {
			allowed = tokenAllowed(leaf.Block, document.Len(item.text[:tok.start]), document.Len(item.text[:tok.end]))
		}
		if allowed {
			tokens = append(tokens, tok)
			if cand < 64 {
				mask |= 1 << cand
			}
		}
		cand++
	}
	if len(tokens) == 0 {
		return nil
	}
	useCache := cand <= 64
	key := outlineMathKey{text: item.text, weight: weight, mask: mask}
	if useCache {
		if cached, ok := e.outlineState.mathCache[key]; ok {
			return cached
		}
	}

	font := ui.Font{Family: "system-ui", Size: 14, Weight: weight}
	mathFontSize := float32(14 * 1.05)
	maxMathH := float32(outlineRow - 4)

	var spans []ui.Span
	var objs []outlineMathObj
	pos, visIdx := 0, 0
	for _, tok := range tokens {
		box, err := tex.LayoutInline(tok.source, mathFontSize, e.mathMeasurer())
		if err != nil {
			continue
		}
		if tok.start > pos {
			seg := item.text[pos:tok.start]
			spans = append(spans, ui.Span{Text: seg})
			visIdx += document.Len(seg)
		}
		scale := float32(1)
		if h := box.Ascent + box.Descent; h > maxMathH && h > 0 {
			scale = maxMathH / h
		}
		spans = append(spans, ui.Span{
			Text:          "\ufffc",
			ObjectWidth:   box.W*scale + 3,
			ObjectHeight:  box.Ascent * scale,
			ObjectDescent: box.Descent * scale,
		})
		objs = append(objs, outlineMathObj{index: visIdx, box: box, scale: scale})
		visIdx++
		pos = tok.end
	}
	var out *outlineMathLayout
	if len(objs) > 0 {
		if pos < len(item.text) {
			spans = append(spans, ui.Span{Text: item.text[pos:]})
		}
		tl := ui.ShapeRichText(spans, font, 0)
		for _, ro := range tl.Objects() {
			for i := range objs {
				if ro.Index == objs[i].index {
					objs[i].rect = ro.Rect
					break
				}
			}
		}
		out = &outlineMathLayout{layout: tl, objects: objs}
	}
	if useCache {
		if e.outlineState.mathCache == nil {
			e.outlineState.mathCache = map[outlineMathKey]*outlineMathLayout{}
		} else if len(e.outlineState.mathCache) >= 256 {
			clear(e.outlineState.mathCache)
		}
		e.outlineState.mathCache[key] = out
	}
	return out
}

func (e *Editor) paintOutlineMath(p *ui.Painter, r ui.Rect, om *outlineMathLayout, color ui.Color, weight int, theme *ui.Theme) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	tw, th := om.layout.Size()
	y := r.Y + (r.H-th)/2
	clip := r
	var ellipsis *ui.TextLayout
	if tw > r.W {
		ellipsis = ui.ShapeText("…", ui.Font{Family: "system-ui", Size: 14, Weight: weight}, 0)
		ew, _ := ellipsis.Size()
		clip.W = max(0, r.W-ew-2)
	}
	p.Clip(clip, 0, func() {
		p.TextLayout(om.layout, r.X, y, color)
		ft := *theme
		ft.Text = color
		for _, o := range om.objects {
			e.paintFormulaScaled(p, o.box, r.X+o.rect.X+1.5, y+o.rect.Y+o.box.Ascent*o.scale, o.scale, &ft)
		}
	})
	if ellipsis != nil {
		ew, eh := ellipsis.Size()
		p.Clip(r, 0, func() {
			p.TextLayout(ellipsis, r.X+r.W-ew, r.Y+(r.H-eh)/2, color)
		})
	}
}
