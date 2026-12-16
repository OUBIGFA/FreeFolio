package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/solar"
	"github.com/egoist/mygo/ui"
)

// Icons are Solar Icons by 480 Design, CC BY 4.0, from package solar
// (see third_party/solar-icons). Glyphs Solar has no counterpart for are
// Lucide's (https://lucide.dev), ISC License, drawn at Solar's 1.5 stroke,
// Copyright (c) for portions of Lucide are held by Cole Bemis 2013-2022 as
// part of Feather (MIT). All other copyright (c) for Lucide are held by
// Lucide Contributors 2022.

func lucide(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var (
	iconLocked     = solar.Must("lock")
	iconWindowBack = solar.Must("window-frame")
	iconSidebar    = solar.Must("panel-left")
	iconSort       = solar.Must("sort-vertical")
	iconBack       = solar.Must("arrow-left")
	iconFileImport = solar.Must("file-download")
	iconPageWidth  = solar.Must("move-horizontal")
	iconForward    = solar.Must("arrow-right")
	iconReload     = solar.Must("restart")
	iconCloudSync  = solar.Must("refresh")
	iconDocSync    = solar.Must("restart-circle")
	iconFolder     = solar.Must("folder")
	iconFolderOpen = solar.Must("folder-open")
	iconFile       = solar.Must("file-text")
	iconFileSimple = solar.Must("file")
	iconEye        = solar.Must("eye")
	iconEyeOff     = solar.Must("eye-closed")
	iconCopy       = solar.Must("copy")
	iconFilePlus   = solar.Must("file-add")
	iconBoardPlus  = lucide(`<path d="M2 3h20"/><path d="M21 3v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V3"/><path d="m7 21 5-5 5 5"/><path d="M12 6.5v6"/><path d="M9 9.5h6"/>`)
	iconPlus       = solar.Must("add")
	iconFolderPlus = solar.Must("add-folder")
	iconSearch     = solar.Must("magnifier")
	iconX          = solar.Must("close")
	iconWhiteboard = lucide(`<path d="M2 3h20"/><path d="M21 3v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V3"/><path d="m7 21 5-5 5 5"/>`)
	iconPencil     = solar.Must("pen")
	iconPin        = solar.Must("pin")
	iconStar       = solar.Must("star")
	iconPlugins    = solar.Must("widget")
	iconMinus      = solar.Must("minus")
	iconUndo       = solar.Must("undo-left")
	iconAlert      = solar.Must("danger-triangle")
	iconCheck      = solar.Must("check")
	iconDownload   = solar.Must("download-minimalistic")
	iconInfo       = solar.Must("info-circle")
	iconLightbulb  = solar.Must("lightbulb")
	iconEllipsis   = solar.Must("menu-dots")
	iconMinimize   = solar.Must("minimize")
	iconHistory    = solar.Must("history")
	iconCommand    = solar.Must("command")
	iconTrash      = solar.Must("trash-bin-minimalistic")
	iconLink       = solar.Must("link")
	iconMove       = solar.Must("move")
	iconHash       = solar.Must("hashtag")
	iconImage      = solar.Must("gallery")
	iconEraser     = solar.Must("eraser")
	iconGitBranch  = solar.Must("git-branch")
)

// iconSpaces follows the square.on.square outline used by Cra's Spaces
// library page. Only the exposed edges of the rear square are drawn, so the
// overlap stays clear on translucent themes without an opaque fill.
var iconSpaces = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
<path d="M7 17H4.5A2.5 2.5 0 0 1 2 14.5v-10A2.5 2.5 0 0 1 4.5 2h10A2.5 2.5 0 0 1 17 4.5V7"/>
<rect x="7" y="7" width="15" height="15" rx="2.5"/>
</svg>`))

// Icons of the space's color editor.
var (
	iconSparkles     = solar.Must("sparkles")
	iconChevronDown  = solar.Must("alt-arrow-down")
	iconChevronRight = solar.Must("alt-arrow-right")
	iconPalette      = solar.Must("palette")
)

// settingsIcons are the glyphs of the settings' tabs, by Lucide name.
var settingsIcons = map[string]*ui.SVG{
	"pencil":   iconPencil,
	"palette":  iconPalette,
	"folder":   iconFolder,
	"cloud":    solar.Must("cloud"),
	"git":      iconGitBranch,
	"refresh":  iconReload,
	"settings": solar.Must("settings"),
	"layers":   symbolIcon("layers"),
	"files":    solar.Must("documents"),
	"keyboard": solar.Must("keyboard"),
	"code":     iconCode,
	"ask":      iconAsk,
	"info":     iconInfo,
}

var iconChevronsUpDown = lucide(`<path d="m7 15 5 5 5-5"/><path d="m7 9 5-5 5 5"/>`)
var iconFileArchive = lucide(`<path d="M10 12v-1"/><path d="M10 18v-2"/><path d="M10 7V6"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M15.5 22H18a2 2 0 0 0 2-2V7l-5-5H6a2 2 0 0 0-2 2v16a2 2 0 0 0 .274 1.01"/><circle cx="10" cy="20" r="2"/>`)
var iconCode = lucide(`<path d="m16 18 6-6-6-6"/><path d="m8 6-6 6 6 6"/>`)
var iconChevronUp = lucide(`<path d="m18 15-6-6-6 6"/>`)
var iconLock = lucide(`<rect width="18" height="11" x="3" y="11" rx="2" ry="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>`)
var iconUnlock = lucide(`<rect width="18" height="11" x="3" y="11" rx="2" ry="2"/><path d="M7 11V7a5 5 0 0 1 9.9-1"/>`)
var iconColumns2 = lucide(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M12 3v18"/>`)

// The note list's collapse and expand, Lucide's chevron-first and
// chevron-last: the bar is the edge the list folds toward.
var (
	iconChevronFirst = lucide(`<path d="m17 18-6-6 6-6"/><path d="M7 6v12"/>`)
	iconChevronLast  = lucide(`<path d="m7 18 6-6-6-6"/><path d="M17 6v12"/>`)
)

var iconPanelLeftClose = lucide(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M9 3v18"/><path d="m16 15-3-3 3-3"/>`)
var iconPanelLeftOpen = lucide(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M9 3v18"/><path d="m14 9 3 3-3 3"/>`)
var iconPanelRightClose = lucide(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M15 3v18"/><path d="m8 9 3 3-3 3"/>`)
var iconPanelTopClose = lucide(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M3 9h18"/><path d="m9 16 3-3 3 3"/>`)
var iconPanelTopOpen = lucide(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M3 9h18"/><path d="m15 14-3 3-3-3"/>`)
var iconPanelBottomClose = lucide(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M3 15h18"/><path d="m15 8-3 3-3-3"/>`)
var iconPanelBottomOpen = lucide(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M3 15h18"/><path d="m9 10 3-3 3 3"/>`)
var iconPanelRightOpen = lucide(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M15 3v18"/><path d="m10 15-3-3 3-3"/>`)
var iconArrowLeftRight = lucide(`<path d="M8 3 4 7l4 4"/><path d="M4 7h16"/><path d="m16 21 4-4-4-4"/><path d="M20 17H4"/>`)
var iconDatabase = lucide(`<ellipse cx="12" cy="5" rx="9" ry="3"/><path d="M3 5V19A9 3 0 0 0 21 19V5"/><path d="M3 12A9 3 0 0 0 21 12"/>`)
var iconMaximize2 = lucide(`<polyline points="15 3 21 3 21 9"/><polyline points="9 21 3 21 3 15"/><line x1="21" x2="14" y1="3" y2="10"/><line x1="3" x2="10" y1="21" y2="14"/>`)
