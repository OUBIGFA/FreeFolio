// Package prefs keeps FreeFolio's preferences beyond the spaces: how focus
// mode writes and the keyboard shortcuts rebound, in prefs.json beside
// spaces.json. The package has no dependency on the window.
package prefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/watermark"
)

// CurrentVersion is the version of prefs.json this FreeFolio writes.
// Version 4 adds SidebarWidth and KeepRunningOff, whose zero values are
// the defaults, so version 3 migrates unchanged. Version 5 adds
// StartAtHome, whose zero value is the default, so version 4 migrates
// unchanged.
// Version 6 adds document mind-map visibility and layout choices.
// Version 7 replaces legacy AI preferences with OneBot connections.
// Version 8 adds OneBotWidth; zero keeps the standard panel width.
// Version 9 adds GrayFolderIcons; zero keeps the space accent color.
// Version 10 adds each OneBot connection's KeyStrategy; empty is round
// robin, which a single key never notices, so version 9 migrates unchanged.
// Version 11 adds NoAutosave; zero keeps background autosave, so version 10
// migrates unchanged.
// Version 12 adds the ChatGPT first-use disclosure flag; existing connections
// and all other preferences migrate unchanged.
// Version 13 adds NoWideTables; zero keeps wide tables extending past the
// text column, so version 12 migrates unchanged.
// Version 14 adds Files.NoRememberPlace; zero keeps reopening a loose file
// where it was read to, so version 13 migrates unchanged.
// Version 15 adds AI.Whiteboard, the models new whiteboard AI nodes start
// with; zero leaves them unset, so version 14 migrates unchanged.
// Version 16 adds NoSpaceStarter; zero keeps creating the starter page in
// new blank spaces by default, so version 15 migrates unchanged.
// Version 17 adds independent font families, font lists and quick-note choices.
// Empty values preserve the previous font category and leave global capture off.
// Version 18 adds optional local resource directory.
// Version 19 adds ComfyUI local directory and server URL preferences;
// empty values leave managed ComfyUI unconfigured, so version 18 migrates
// unchanged.
// Version 20 adds page zoom, sidebar density and source preview layout; zero preserves defaults.
// Version 21 adds per-space note property types; an absent map keeps inference.
// Version 22 remembers explicitly linked loose files and optional drag behavior.
// Version 23 adds per-space search exclusions; absent entries exclude nothing.
// Version 24 adds ordered optional writing toolbar items.
// Version 25 adds plain-copy and no-default-heading preferences.
// Versions 26-30 add outline/minimap, per-note assets, common actions, new-space location and opt-in in-app reminders.
// Absent fields preserve earlier defaults.
// Version 31 adds font weights, list navigation and optional local backup plans.
// Absent weights use Regular; backups remain disabled until explicitly enabled.
// Version 32 adds opt-in home recents and the selected transcription method/model.
// Version 33 adds NoteListHidden so users can collapse the three-column note list
// back to two columns on wide windows; absent keeps the automatic three-column layout.
// Version 34 adds PropertiesCollapsed so collapsing note properties persists across restarts.
// Version 35 adds optional OneBot assistants. Older preferences start with none.
// Version 36 adds Files.NoWheelTabs; zero keeps the wheel over the file
// browser's title bar switching tabs, so version 35 migrates unchanged.
// Version 37 adds Watermark; zero leaves exports unmarked, so version 36
// migrates unchanged.
// Version 38 adds OneBot task rename preferences (NoAutoRename and
// RenameModel); zero values keep automatic naming with the conversation's
// model, so version 37 migrates unchanged.
// Version 39 adds AI.AutoCompact; zero keeps automatic threshold compaction
// disabled while preserving overflow fallback, so version 38 migrates unchanged.
// Version 40 adds AI.ImageModel, OneBot's own image model; older versions
// used the whiteboard's last image model, which seeds it once.
// Version 41 adds AIConnection.MediaProtocol, the protocol image and video
// models of a connection use; empty keeps them on the connection's protocol,
// so version 40 migrates unchanged.
// Version 42 adds AI.DefaultModel; nil keeps the model last chosen, so
// version 41 migrates unchanged.
// Version 43 adds FloatingSidebar and SidebarEdge; nil keeps the folded
// sidebar peeking from the window's edge and empty keeps it at the side
// SidebarLeft chooses, so version 42 migrates unchanged.
// Version 44 adds optional document reading settings and editor preferences.
// Version 45 adds AI.RunningSendMode ("ask" default, "steer", or "queue") for
// handling messages sent while OneBot is executing a turn; empty keeps "ask",
// so version 44 migrates unchanged.
// Version 46 adds sticky notes. Older preferences default to a fan layout,
// pinned notes and no global shortcut.
// Version 47 adds the OneBot model list size. Older preferences leave both
// dimensions at zero for automatic sizing.
// Version 48 adds OneBotLeft. Older preferences keep OneBot on the right.
// Version 49 adds OneBotOpen. Older preferences keep OneBot closed at startup.
// Version 50 adds OneBotPosition. Older preferences keep using OneBotLeft.
// Version 51 adds optional visual typesetting and wheel zoom preferences.
// Version 52 adds AI.PromptSuggestions; zero keeps opt-in follow-up prompt
// suggestions disabled, so version 51 migrates unchanged.
// Version 53 adds OneBotComposerHeight; zero keeps automatic 1-to-6-line sizing,
// so version 52 migrates unchanged.
// Version 54 stores property folds per document. The old global flag has
// no file identity, so it is ignored and unrecorded notes start expanded.
// Version 55 adds the style used for new tables only.
// Version 56 lets readers turn off sticky table headers.
// Version 57 adds the workspace toolbar edge and additional mind map layouts.
const CurrentVersion = 57

// FloatingSidebar is where the pinned floating sidebar is, as the user left
// it: its left and top in the window, its note list beside it not counted,
// and its height; a zero height is where it peeks out. Its width is the
// docked sidebar's. A smaller window keeps it inside without changing
// these, so the larger one puts it back.
type FloatingSidebar struct {
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
	Height float32 `json:"height"`
}

// ComfyUIPrefs configures an optional local ComfyUI installation or running
// server URL reused by FreeFolio for GPU-accelerated workflows.
type ComfyUIPrefs struct {
	Dir string `json:"dir,omitempty"`
	URL string `json:"url,omitempty"`
}

// Page zoom bounds and discrete keyboard/menu step (10%).
const (
	MinPageZoom     float32 = 0.50
	MaxPageZoom     float32 = 2.00
	DefaultPageZoom float32 = 1.00
	PageZoomStep    float32 = 0.10
)

// Appearances are the values of Prefs.Appearance, in the order the
// settings offer them.
var Appearances = []string{"", "light", "dark"}

// ReadingState holds the local reading preferences for one document.
type ReadingState struct {
	Fraction            float32 `json:"fraction,omitempty"`
	Page                int     `json:"page,omitempty"`
	Zoom                float32 `json:"zoom,omitempty"`
	Locked              bool    `json:"locked,omitempty"`
	Block               int     `json:"block,omitempty"`
	PDFZoom             float32 `json:"pdfZoom,omitempty"`
	PropertiesCollapsed bool    `json:"propertiesCollapsed,omitempty"`
}

// Prefs are the preferences.
type Prefs struct {
	DefaultDocumentZoom      float32                      `json:"defaultDocumentZoom,omitempty"`
	Reading                  map[string]ReadingState      `json:"reading,omitempty"`
	SidebarFolded            bool                         `json:"sidebarFolded,omitempty"`
	SourceSplit              bool                         `json:"sourceSplit,omitempty"`
	HideBacklinks            bool                         `json:"hideBacklinks,omitempty"`
	DecodePastedURLs         bool                         `json:"decodePastedURLs,omitempty"`
	NoCodeAutoFormat         bool                         `json:"noCodeAutoFormat,omitempty"`
	LatinFont                string                       `json:"latinFont,omitempty"`
	AnswerSize               int                          `json:"answerSize,omitempty"`
	SendWithCtrl             bool                         `json:"sendWithCtrl,omitempty"`
	NoFollowAnswer           bool                         `json:"noFollowAnswer,omitempty"`
	ShowRecentDocuments      bool                         `json:"showRecentDocuments,omitempty"`
	TranscriptionOnline      bool                         `json:"transcriptionOnline,omitempty"`
	TranscriptionModel       string                       `json:"transcriptionModel,omitempty"`
	TaskReminders            bool                         `json:"taskReminders,omitempty"`
	NewSpaceParent           string                       `json:"newSpaceParent,omitempty"`
	WorkflowEntries          []string                     `json:"workflowEntries,omitempty"`
	WorkflowEntriesSet       bool                         `json:"workflowEntriesSet,omitempty"`
	CopyPlainText            bool                         `json:"copyPlainText,omitempty"`
	NoDefaultTitle           bool                         `json:"noDefaultTitle,omitempty"`
	DefaultTableStyle        string                       `json:"defaultTableStyle,omitempty"`
	ToolbarItems             []string                     `json:"toolbarItems,omitempty"`
	SearchExcluded           map[string][]string          `json:"searchExcluded,omitempty"`
	LooseAttachmentReadRoots []string                     `json:"looseAttachmentReadRoots,omitempty"`
	LooseOriginalFiles       []string                     `json:"looseOriginalFiles,omitempty"`
	PropertyTypes            map[string]map[string]string `json:"propertyTypes,omitempty"`
	PageZoom                 float32                      `json:"pageZoom,omitempty"`
	ResourceDir              string                       `json:"resourceDir,omitempty"`
	ComfyUI                  ComfyUIPrefs                 `json:"comfyUI,omitzero"`
	BodyFont                 string                       `json:"bodyFont,omitempty"`
	InterfaceFont            string                       `json:"interfaceFont,omitempty"`
	BodyFontWeight           int                          `json:"bodyFontWeight,omitempty"`
	InterfaceFontWeight      int                          `json:"interfaceFontWeight,omitempty"`
	FavoriteFonts            []string                     `json:"favoriteFonts,omitempty"`
	RecentBodyFonts          []string                     `json:"recentBodyFonts,omitempty"`
	RecentInterfaceFonts     []string                     `json:"recentInterfaceFonts,omitempty"`
	QuickNoteEnabled         bool                         `json:"quickNoteEnabled,omitempty"`
	QuickNoteShortcut        string                       `json:"quickNoteShortcut,omitempty"`
	QuickNoteSpace           string                       `json:"quickNoteSpace,omitempty"`
	QuickNoteFolder          string                       `json:"quickNoteFolder,omitempty"`
	StickyShortcutEnabled    bool                         `json:"stickyShortcutEnabled,omitempty"`
	StickyStrip              bool                         `json:"stickyStrip,omitempty"`
	StickyUnpinned           map[string]bool              `json:"stickyUnpinned,omitempty"`
	MindMapOpen              bool                         `json:"mindMapOpen,omitempty"`
	MindMapLayout            string                       `json:"mindMapLayout,omitempty"`
	// SidebarLeft opts out of the default right-hand workspace sidebar.
	SidebarLeft bool `json:"sidebarLeft,omitempty"`
	// SidebarEdge lays the sidebar across the window, "top" under the title
	// bar or "bottom" at its foot; empty keeps it at SidebarLeft's side.
	SidebarEdge string `json:"sidebarEdge,omitempty"`
	// WorkspaceToolbarTop moves the shared toolbar for left/right sidebars.
	WorkspaceToolbarTop bool `json:"workspaceToolbarTop,omitempty"`
	// GrayFolderIcons renders sidebar folder icons in a uniform light gray
	// instead of the active space's accent color.
	GrayFolderIcons bool `json:"grayFolderIcons,omitempty"`
	// SidebarWidth is the docked sidebar's width as dragged; 0 is the
	// standard width.
	SidebarWidth float32 `json:"sidebarWidth,omitempty"`
	// SidebarBarHeight remembers the horizontal sidebar dropdown panel's
	// height when dragged; 0 sizes it automatically to fit the window.
	SidebarBarHeight float32 `json:"sidebarBarHeight,omitempty"`
	// FloatingSidebar pins the folded sidebar open as a floating panel;
	// nil lets it peek out from the window's edge.
	FloatingSidebar *FloatingSidebar `json:"floatingSidebar,omitempty"`
	NoteListWidth   float32          `json:"noteListWidth,omitempty"`
	NoteListHidden  bool             `json:"noteListHidden,omitempty"`
	NoteListCompact bool             `json:"noteListCompact,omitempty"`
	BackupDirectory string           `json:"backupDirectory,omitempty"`
	BackupSpace     string           `json:"backupSpace,omitempty"`
	BackupDays      int              `json:"backupDays,omitempty"`
	BackupKeep      int              `json:"backupKeep,omitempty"`
	BackupEncrypted bool             `json:"backupEncrypted,omitempty"`
	BackupNext      string           `json:"backupNext,omitempty"`
	OneBotLeft      bool             `json:"oneBotLeft,omitempty"`
	// OneBotPosition is "left", "right", "top" or "bottom". An empty value
	// keeps the legacy OneBotLeft preference for older files.
	OneBotPosition string `json:"oneBotPosition,omitempty"`
	// OneBotOpen remembers the shared panel state across spaces and launches.
	OneBotOpen bool `json:"oneBotOpen,omitempty"`
	// OneBotWidth remembers the user's preferred panel width. Window-size
	// limits are applied by the view without overwriting this preference.
	OneBotWidth float32 `json:"oneBotWidth,omitempty"`
	// OneBotComposerHeight remembers the user's preferred OneBot input
	// area height; zero lets the input grow automatically with its text.
	OneBotComposerHeight  float32 `json:"oneBotComposerHeight,omitempty"`
	OneBotModelListWidth  float32 `json:"oneBotModelListWidth,omitempty"`
	OneBotModelListHeight float32 `json:"oneBotModelListHeight,omitempty"`
	// KeepRunningOff quits FreeFolio when its window closes instead of
	// hiding it in the notification area, which the zero value keeps.
	KeepRunningOff bool `json:"keepRunningOff,omitempty"`
	// StartAtHome opens the space's home page when FreeFolio starts,
	// instead of the document last read, at the place it was read to,
	// which the zero value keeps. A window back from the tray stays as it
	// was left.
	StartAtHome bool `json:"startAtHome,omitempty"`
	// NoSpaceStarter skips creating the starter example page when a new
	// blank space is created; the zero value enables the starter by default.
	NoSpaceStarter bool    `json:"noSpaceStarter,omitempty"`
	Version        int     `json:"version"`
	FontSize       float32 `json:"fontSize,omitempty"`
	LineHeight     float32 `json:"lineHeight,omitempty"`
	NoAutoPair     bool    `json:"noAutoPair,omitempty"`
	// NoAutosave turns background saving off: edits stay in memory until
	// saved with the save shortcut or confirmed when a document closes.
	NoAutosave bool `json:"noAutosave,omitempty"`
	// AutoSpace puts a space between Chinese and Latin text as it is typed.
	ColorPresets  [4][2]string `json:"colorPresets,omitzero"`
	AutoSpace     bool         `json:"autoSpace,omitempty"`
	VisualSpacing bool         `json:"visualSpacing,omitempty"`
	FirstIndent   bool         `json:"firstIndent,omitempty"`
	JustifyText   bool         `json:"justifyText,omitempty"`
	SmartWrap     bool         `json:"smartWrap,omitempty"`
	NoWheelZoom   bool         `json:"noWheelZoom,omitempty"`
	// CodeNoWrap disables soft wrapping in code blocks by default so long
	// lines scroll horizontally instead.
	CodeNoWrap bool `json:"codeNoWrap,omitempty"`
	// NoWideTables keeps wide tables inside the text column instead of
	// extending them into the page's margins, which the zero value allows.
	NoWideTables bool `json:"noWideTables,omitempty"`
	// NoStickyTableHeaders lets header rows scroll out of view with the table.
	NoStickyTableHeaders bool `json:"noStickyTableHeaders,omitempty"`
	// RecentCommands are the command bar's commands used last, latest
	// first, which it lists first.
	RecentCommands []string `json:"recentCommands,omitempty"`
	// Language is the interface's language, "zh-Hans" or "en"; "" follows
	// the system.
	Language string `json:"language,omitempty"`
	// Appearance is the interface's light or dark look, one of Appearances:
	// "" follows the system (the default), "light" or "dark" keep one.
	// Absent from older files, it reads as following the system, as they did.
	Appearance string `json:"appearance,omitempty"`
	// Font is the body text's typeface, one of Fonts ("" the system's);
	// Page the text column's width, one of Pages ("" the standard 820);
	// SidebarDensity the sidebar file tree row density, one of SidebarDensities
	// ("" the standard 32 DIP row height).
	Font           string `json:"font,omitempty"`
	Page           string `json:"page,omitempty"`
	SidebarDensity string `json:"sidebarDensity,omitempty"`
	// Typewriter keeps the line being written in the middle of the page.
	Typewriter bool `json:"typewriter,omitempty"`
	// DrawAnnotations lets the hand-drawn marks in view draw themselves,
	// one after another, when a document opens.
	DrawAnnotations bool `json:"drawAnnotations,omitempty"`
	// NoDim keeps the other paragraphs bright in focus mode, which fades
	// them by default.
	NoDim bool `json:"noDim,omitempty"`
	// OutlineClosed collapses the outline right of the page, which is open
	// by default.
	OutlineClosed      bool    `json:"outlineClosed,omitempty"`
	OutlineLeft        bool    `json:"outlineLeft,omitempty"`
	OutlineWidth       float32 `json:"outlineWidth,omitempty"`
	OutlineDensity     string  `json:"outlineDensity,omitempty"`
	Minimap            bool    `json:"minimap,omitempty"`
	SourceSplitSwapped bool    `json:"sourceSplitSwapped,omitempty"`
	// Keys rebind commands, by their IDs, to shortcuts written as
	// "Cmd+Shift+K"; a command left out keeps its default.
	Keys map[string]string `json:"keys,omitempty"`
	// NoAutoUpdate leaves new versions to the user: a background check
	// then only says one is out, instead of downloading it.
	NoAutoUpdate bool `json:"noAutoUpdate,omitempty"`
	// PendingUpdate is the version FreeFolio restarted to install; the launch
	// that runs it says FreeFolio was updated, then clears it.
	PendingUpdate string `json:"pendingUpdate,omitempty"`
	// TourSeen is set once the tour of the window was finished or skipped.
	// Until then every launch shows it: the first of a new installation,
	// and the first after an update from a version that had no tour.
	TourSeen bool `json:"tourSeen,omitempty"`
	// AI is the model the space's questions are asked of. Its API key is
	// not here but in a separate local file managed by Secrets.
	AI AI `json:"ai,omitzero"`
	// Files are the file browser's choices, the mode of loose files opened
	// outside any space.
	Files Files `json:"files,omitzero"`
	// Watermark marks exported pictures; off unless the user turns it on.
	Watermark watermark.Settings `json:"watermark,omitzero"`
}

// Files are named so that their zero values are the defaults: the browser
// closes with its last tab, a double click closes a tab, and every tab
// shows its close button.
type Files struct {
	LinkOnDrop        bool   `json:"linkOnDrop,omitempty"`
	SharedAttachments string `json:"sharedAttachments,omitempty"`
	BesideNote        bool   `json:"attachmentsBesideNote,omitempty"`
	PerDocAssets      bool   `json:"perDocAssets,omitempty"`
	// KeepOpen leaves an empty browser when the last tab closes instead of
	// closing the window.
	KeepOpen bool `json:"keepOpen,omitempty"`
	// NoDoubleClickClose stops a double click on a tab from closing it.
	NoDoubleClickClose bool `json:"noDoubleClickClose,omitempty"`
	// HideTabClose hides the close button on every tab.
	HideTabClose bool `json:"hideTabClose,omitempty"`
	// TabAfterCurrent places a newly opened file right of the current tab
	// rather than at the end.
	TabAfterCurrent bool `json:"tabAfterCurrent,omitempty"`
	// ReadOnly opens files locked against editing until unlocked.
	ReadOnly bool `json:"readOnly,omitempty"`
	// NoRememberPlace opens a file at its top rather than where it was
	// read to the last time.
	NoRememberPlace bool `json:"noRememberPlace,omitempty"`
	// NoWheelTabs keeps the wheel over the title bar from switching tabs.
	NoWheelTabs bool `json:"noWheelTabs,omitempty"`
}

// Store reads and writes prefs.json.
type Store struct{ Path string }

// Load reads the preferences; none yet are the defaults. A newer version
// is refused rather than overwritten.
func (s Store) Load() (*Prefs, error) {
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return &Prefs{Version: CurrentVersion}, nil
	}
	if err != nil {
		return nil, err
	}
	var stored struct {
		Prefs
		MindMapBothSides bool `json:"mindMapBothSides"`
	}
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("prefs: %w", err)
	}
	p := &stored.Prefs
	if p.Version > CurrentVersion || p.Version < 1 {
		return nil, fmt.Errorf("prefs: unsupported version %d", p.Version)
	}
	if p.Version == 1 {
		// Version 1 had no side preference. Preserve all its other choices.
		p.SidebarLeft = false
	}
	// Version 2 had no file browser choices; their zero values are the
	// defaults, so it migrates unchanged.
	if ref, ok := p.AI.Whiteboard["image"]; ok && p.Version < 40 && p.AI.ImageModel == nil {
		p.AI.ImageModel = &AIModelRef{Connection: ref.Connection, Model: ref.Model}
	}
	if p.Version < 55 {
		p.DefaultTableStyle = ""
	}
	if p.Version < 56 {
		p.NoStickyTableHeaders = false
	}
	if p.Version < 57 {
		p.WorkspaceToolbarTop = false
		p.MindMapLayout = ""
		if stored.MindMapBothSides {
			p.MindMapLayout = "both"
		}
	}
	p.Version = CurrentVersion
	if err := p.AI.Validate(); err != nil {
		return nil, err
	}
	p.normalizeReading()
	return p, nil
}

// Marshal validates, normalizes, and encodes preferences as JSON.
func Marshal(p *Prefs) ([]byte, error) {
	if err := p.AI.Validate(); err != nil {
		return nil, err
	}
	p.normalizeReading()
	p.Version = CurrentVersion
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Save writes the preferences.
func (s Store) Save(p *Prefs) error {
	data, err := Marshal(p)
	if err != nil {
		return err
	}
	return s.SaveRaw(data)
}

// SaveRaw atomically writes pre-marshaled preference bytes.
func (s Store) SaveRaw(data []byte) error {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.Path, data, 0o644)
}

func (p *Prefs) ReadingSize() float32 {
	if p.FontSize >= 12 && p.FontSize <= 28 {
		return p.FontSize
	}
	return 16
}
func (p *Prefs) ReadingLine() float32 {
	if p.LineHeight >= 1.2 && p.LineHeight <= 2.2 {
		return p.LineHeight
	}
	return 26.0 / 16
}

// NormalizePageZoom clamps zoom to [MinPageZoom, MaxPageZoom] rounded to whole
// percents, returning DefaultPageZoom for invalid or non-positive values.
func NormalizePageZoom(z float32) float32 {
	if math.IsNaN(float64(z)) || math.IsInf(float64(z), 0) || z <= 0 {
		return DefaultPageZoom
	}
	pct := math.Round(float64(z) * 100)
	if pct < float64(MinPageZoom*100) {
		pct = float64(MinPageZoom * 100)
	}
	if pct > float64(MaxPageZoom*100) {
		pct = float64(MaxPageZoom * 100)
	}
	return float32(pct / 100)
}

// StepPageZoom moves cur up (delta > 0) or down (delta < 0) in PageZoomStep
// (10%) stops within [MinPageZoom, MaxPageZoom].
func StepPageZoom(cur float32, delta int) float32 {
	z := NormalizePageZoom(cur)
	if delta == 0 {
		return z
	}
	pct := int(math.Round(float64(z) * 100))
	step := int(math.Round(float64(PageZoomStep) * 100))
	minPct := int(math.Round(float64(MinPageZoom) * 100))
	maxPct := int(math.Round(float64(MaxPageZoom) * 100))
	if delta > 0 {
		next := ((pct / step) + 1) * step
		if delta > 1 {
			next += (delta - 1) * step
		}
		if next > maxPct {
			next = maxPct
		}
		return float32(next) / 100
	}
	next := ((pct - 1) / step) * step
	if delta < -1 {
		next += (delta + 1) * step
	}
	if next < minPct {
		next = minPct
	}
	return float32(next) / 100
}

// Zoom returns the document page zoom factor (1.0 when unset).
func (p *Prefs) Zoom() float32 {
	if p == nil {
		return DefaultPageZoom
	}
	return NormalizePageZoom(p.PageZoom)
}

// Fonts are the typefaces body text may be set in, Pages the widths
// of the text column, and SidebarDensities the sidebar row densities,
// by the names prefs.json keeps them under.
var (
	Fonts            = []string{"", "serif", "kai", "mono"}
	Pages            = []string{"narrow", "", "wide", "full"}
	SidebarDensities = []string{"compact", "", "comfortable"}
)

// fontFamilies are the family lists of Fonts: the first a system has sets
// the text, Latin before CJK so each script gets a face of its kind.
var fontFamilies = map[string]string{
	"serif": "Georgia, Songti SC, STSong, Noto Serif CJK SC, Source Han Serif SC, SimSun, serif",
	"kai":   "Kaiti SC, STKaiti, KaiTi, Noto Serif CJK SC, serif",
	"mono":  "monospace",
}

// BodyFamily is the family list body text is set in, "" for the system's.
func (p *Prefs) BodyFamily() string {
	if p.BodyFont != "" {
		return p.BodyFont
	}
	return fontFamilies[p.Font]
}

// Column is the width of the text column: 680 narrow, 1040 wide, -1 (the
// editor's FullColumn) to span the page, 0 for the standard 820.
func (p *Prefs) Column() float32 {
	switch p.Page {
	case "narrow":
		return 680
	case "wide":
		return 1040
	case "full":
		return -1
	}
	return 0
}

// FullWidth reports whether the text column spans the page (upstream 8e9fecf).
func (p *Prefs) FullWidth() bool { return p.Page == "full" }

// SidebarRowHeight returns the sidebar file tree row height in DIPs:
// 28 compact, 32 standard (default), 40 comfortable.
func (p *Prefs) SidebarRowHeight() float32 {
	if p == nil {
		return 32
	}
	switch p.SidebarDensity {
	case "compact":
		return 28
	case "comfortable":
		return 40
	default:
		return 32
	}
}

func (p *Prefs) normalizeReading() {
	if p.BodyFontWeight < 0 || p.BodyFontWeight > 1000 {
		p.BodyFontWeight = 0
	}
	if p.InterfaceFontWeight < 0 || p.InterfaceFontWeight > 1000 {
		p.InterfaceFontWeight = 0
	}
	if p.BackupDays != 0 && p.BackupDays != 1 && p.BackupDays != 7 && p.BackupDays != 30 {
		p.BackupDays = 0
	}
	if p.BackupKeep < 0 || p.BackupKeep > 100 {
		p.BackupKeep = 10
	}
	if p.Language != "zh-Hans" && p.Language != "en" {
		p.Language = ""
	}
	if _, ok := fontFamilies[p.Font]; !ok {
		p.Font = ""
	}
	if p.Page != "narrow" && p.Page != "wide" && p.Page != "full" {
		p.Page = ""
	}
	if p.SidebarDensity != "compact" && p.SidebarDensity != "comfortable" {
		p.SidebarDensity = ""
	}
	if p.OutlineDensity != "compact" && p.OutlineDensity != "comfortable" {
		p.OutlineDensity = ""
	}
	if p.OutlineWidth != 0 && !(p.OutlineWidth >= 160 && p.OutlineWidth <= 400) {
		p.OutlineWidth = 0
	}
	if !(p.FontSize >= 12 && p.FontSize <= 28) {
		p.FontSize = 0
	}
	if !(p.LineHeight >= 1.2 && p.LineHeight <= 2.2) {
		p.LineHeight = 0
	}
	if p.PageZoom != 0 {
		z := NormalizePageZoom(p.PageZoom)
		if z == DefaultPageZoom {
			p.PageZoom = 0
		} else {
			p.PageZoom = z
		}
	}
}
