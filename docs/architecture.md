# Architecture

FreeFolio is one Go binary. The project follows [MyGo main](https://github.com/egoist/mygo/tree/main)
and pins the reviewed development commit in [go.mod](../go.mod). On Windows,
MyGo can draw the first frame on the CPU while it initializes the GPU.
FreeFolio uses the pre-scaled PNGs in the application icon for the first
view, window and tray. It resizes the original only for missing sizes.

`internal/chrome/ui` mounts each window once. It maps keyed controls and
visible list rows to MyGo signals, translates editor positions between
UTF-16 units and runes, and refreshes the view after input or a window
update. It reapplies the window theme only when its values change. Themed
panels and their buttons with color transitions use local defaults so a
window refresh cannot restart a fade from the window palette. Explicit
fills, including transparent backgrounds, still take precedence. The
frame loop stops when no work remains.

```
cmd/freefolio ──▶ internal/app ──▶ internal/space    spaces and spaces.json
                   │      ├──▶ internal/vault    documents and import files in a space folder
                   │      ├──▶ internal/document rich document model, codec and transactions
                   │      ├──▶ internal/editor   native layout, input and interchange
                   │      └──▶ internal/fuzzy    command bar ranking
                   ▼
            github.com/egoist/mygo (mygo, ui)
```

The domain packages never import MyGo, so they test without a window and can
serve the CLI or the MCP server. Only the UI tier imports
MyGo: `cmd/freefolio`, `internal/app`, `internal/chrome`, `internal/editor` (with `dbview`), the
`internal/mindmap` widget, the `internal/solar` icons and `resources`. The
dependency direction is cmd → app → editor → domain packages; only
`cmd/freefolio` imports `internal/app`, and domain packages never import the
editor. `internal/layering_test.go` enforces these rules together with "no
cgo" and "no MyGo rich text editor", so a change that crosses a layer fails
`go test ./...`.

## Startup cache

The startup note list uses `internal/search`'s persisted snapshot before the
first frame. Cache versions 5 and 6 store document bodies followed by contiguous
metadata and a trailing metadata offset. Large snapshots load previews, tags,
links and dates without reading body payloads or rebuilding previews. Full-text
queries still read bodies on demand with a generation check. Versions 4 and 5
remain readable. The first background refresh reindexes Markdown and native
notes to recover explicit property tags that older versions discarded. It
reuses unchanged entries for other formats. The file is replaced atomically. Invalid bounds or trailing data
cause a normal rebuild. `TestCacheRestoreReadsOnlyMetadata` bounds actual bytes
read so a warm disk cache cannot hide startup I/O regressions.

Opening a file waits for the antivirus to scan all of it whenever its verdict
went stale, after each signature update and after a restart: a 50 MB cache took
3.6–6.6 s, though its list metadata is 0.6 MB. Each write therefore also writes
`search-cache.list`, the header and metadata alone with the cache's metadata
offset, and a large cache loads from it without opening the cache (2 ms for that
cache); bodies are still read from the cache under its generation check, so a
stale list file only shows older metadata until the background refresh. A cache
without a list file gains one on its first load. As a guard the first frame
waits at most `startupSearchWait` (150 ms); past it the window shows the list
loading and the deferred refresh takes the same read (`searchState.pending`).
`lifecycle.log` records such a read.

## Document navigation

`internal/app/navigation_open.go` follows [MyGo's asynchronous data model](https://github.com/egoist/mygo/blob/6715609093eda73660d50b97f92e28e16ab9a4f3/docs/ui/data.md).
The worker reads the target through the vault and prepares the editor. The
window applies only the current request, using the existing save, history and
split checks. A matching file event during loading triggers a fresh read.
Reading positions and navigation settings use the existing ordered background
writes. Explicit saves and shutdown wait for these writes.

The window keeps up to two immutable Markdown parses for files of at most
1 MiB each. Reuse requires an exact match of space, path and freshly read
contents. Every editor gets its own copy. The cache holds no editor, undo
stack or bitmap. `BenchmarkNavigateLargeNote` measures window-thread work
and time until the editor is ready, excluding rendering.

## Interface text

`i18n.T` takes the Chinese message. Its English lives in one catalog per
feature area, `internal/i18n/en_<area>.go` (`common`, `app`, `editor`,
`database`, `whiteboard`, `whiteboardai`, `onebot`, `sync`); a message used by
several areas goes in `en_common.go`. Separate files keep parallel changes
from editing the same lines. `internal/i18n/catalog_test.go` parses the
sources and requires an English entry for every message passed to `i18n.T`
or to a helper that hands a parameter to it (`notify` and labels), no entry
that no code shows any more, no duplicate across catalogs, no final period,
and the same format verbs in both languages.

## Splitting App

`App` is the composition root: it owns the window, the spaces, the open
documents and the layout, and holds one field per feature panel. A panel
keeps its feature's state and methods in a type of its own and reaches the
window only through a narrow host interface declared beside it, which `App`
implements:

| Panel (App field) | Type and host | Files |
| --- | --- | --- |
| Version history (`versions`) | `versionsPanel`, `versionsHost` | `versions.go` |
| GitHub sync (`gitSync`) | `gitUIState`, `gitSyncHost` | `gitsync.go`, `gitsync_view.go` |
| Cloud sync (`cloud`) | `cloudState`, `cloudHost` | `cloudsync.go` |
| Self-update (`updates`) | `updateState`, `updateHost` | `update*.go`, `updateview.go` |
| Optional resources (`resources`) | `resourceState`, `resourcesHost` | `optionalresources.go`, `resource_download.go` |
| ChatGPT connection (`chatgpt`) | `chatGPTState`, `chatGPTHost` | `chatgpt.go`, `chatgptview.go` |
| Fonts (`fonts`) | `fontState`, `fontsHost` | `fonts.go` |
| OneBot (`qa`) | `qaState`, `oneBotHost` | `qa*.go`, `onebot*.go` |
| Databases (`databases`) | `databaseFeature`, `databaseHost` | `database.go`, `database_load.go` |
| Whiteboard AI (`boardAI`) | `whiteboardAIFeature`, `whiteboardAIHost` | `whiteboardai.go`, `whiteboard_model_availability.go`, `whiteboard_enhancements.go` |
| Whiteboard image windows (`boardImages`) | `boardImageFeature`, `boardImageHost` | `boardimage*.go` |
| 3D preview windows (`model3D`) | `model3DFeature`, `model3DHost` | `model3dview.go`; domain decoding/rendering in `internal/model3d` |
| MDZip (`mdzFiles`) | `mdzFeature`, `mdzHost` | `mdz.go` |
| Recently deleted (`trashView`) | `trashPanel`, `trashHost` | `trash.go` |
| PDF pages (`pdfPages`) | `pdfPagesState`, `pdfPagesHost` | `pdfpages.go` |
| PDF export (`pdfExports`) | `pdfExportFeature`, `pdfExportHost` | `pdfexport.go` |
| Bookmarks (`bookmarks`) | `bookmarkFeature`, `bookmarksHost` | `bookmarks.go` |
| Local attachments (`attachments`) | `attachmentFeature`, `attachmentHost` | `attachment_locations.go`, `localize_pictures.go` |
| Sidebar copy and paste (`clipboard`) | `copyFeature`, `copyHost` | `copy.go` |
| Markdown source mode (`sourceMode`) | `sourceFeature`, `sourceHost` | `source.go` |
| Wiki links and tags (`links`) | `linkFeature`, `linksHost` | `links.go` |
| Page zoom (`zoom`) | `pageZoomFeature`, `pageZoomHost` | `pagezoom.go` |

Rules for panels:

- A panel reads App state only through its host. Accessors for App fields
  (`appConfig`, `spaces`, `activeDocument`, …) and questions one feature asks
  another (`cloudBusy`, `gitBusy`, `documentSaved`, …) live in
  `host.go`; a panel never writes App fields.
- When another host needs a panel's method, `host.go` adds a one-line App
  delegator rather than handing out the panel.
- `wirePanels` in `host.go` gives every panel its host; both App
  constructors call it, and `TestEveryPanelHasItsHost` fails when a new panel
  is not wired. A panel that resets its own state keeps its host
  (`*v = versionsPanel{host: v.host, …}`).
- The tour, the local Agent control, the sidebar, splits and the command bar
  remain on App: they drive the whole window rather than one feature.

## The UI layer

`internal/app` follows MyGo's immediate mode: `App` is the state, and
`App.View(c)` rebuilds the window from it every frame.

On KDE Wayland with alpha compositing, the main and detached document
windows request client decorations before mapping (`windowframe_linux.go`,
GTK reached through purego, no cgo). FreeFolio draws the rounded frame and
places minimize, maximize and close at the top right (`windowbuttons.go`);
`App.titleBar` adds their width to the system title bar room, so every top
bar keeps clear of them the way it keeps clear of native controls. Alt or
F10 opens the native menu without a permanent menu row. Other sessions keep
their window frame. Check the outer corners with a desktop capture; in-app
snapshots cannot show the compositor's decorations.

| File | Role |
| --- | --- |
| `app.go` | State, first run, window options, actions (open, new, switch space, pin, trash) |
| `view.go` | Window layout, shortcuts, sidebar folding and peeking, toolbar and address, the card, writing surface |
| `sidebar.go` | Space header, pinned rows, folder tree, drag/drop, space bar |
| `icons.go` | Interface icons (Solar via `internal/solar`, a few Lucide glyphs) |
| `palette.go` | Command bar: actions, fuzzy ranking, keyboard navigation |
| `dialogs.go`, `spacedraft.go`, `spaceeditor.go`, `spaceicons.go` | Space drafts and anchored property editors |
| `favorites.go`, `trash.go` | Global favorite tiles and recently deleted |
| `openfile.go` | System file-open routing into the deepest registered folder or an in-memory file session |
| `relocate.go` | Document moves with attachments, undo states and snapshots |
| `pdfexport.go` | Cancellable, page-by-page PDF export and printing |
| `filedrop.go` | Documents dragged in from the file manager: import into a space, or tabs in the file browser |
| `pagewidth.go` | Page width choices, including full width, and the corner button |
| `pdfviewer.go`, `pdfmarks.go`, `pdfpages.go` | PDF reader, annotation saves and page operations |
| `document.go` | The open rich document and read-only export preview: dirty tracking, autosave, images, links |
| `split.go`, `splitview.go`, `splitstore.go` | Document pane lifecycle, native split cards and dividers, saved layout |
| `copy.go` | Sidebar copy, paste and duplicate with attachments, undoable through the system trash |
| `host.go` | Panel hosts: App accessors, cross-feature questions and `wirePanels` |
| `versions.go` | Version history window (`versionsPanel` behind `versionsHost`) |
| `theme.go` | Design tokens: the space-tinted theme and chrome colors |

### Window

A hidden title bar with the traffic lights over the sidebar, and the
sidebar vibrancy material washed with the space's color. The document sits
in a rounded card, as Arc's web content does.

### Split documents

Each Space remembers one group of up to four panes. `splitGroup` owns each
pane's document, navigation history and size share; `App.doc/history/at` are
aliases for the focused pane so existing commands target it. Rendering uses
explicit document pointers, never temporary swaps of the active document.

The file browser has its own transient split group. Its title-bar split button
sits before the document mind map; returning to spaces restores the suspended
space group without persisting loose file paths into the space configuration.
Each editor retains its own caret, selection, scroll, composition and undo.
A document already visible is focused instead of receiving a second writer.

Cra's layout provides independent rounded cards, a 2 DIP active outline,
10 DIP gaps, 200 DIP minimum lengths where space permits, six-point equal-pair
snapping, and draggable/keyboard-accessible dividers. The toolbar adds an empty
pane showing the space or file-browser home without opening search, flips orientation, reorders, separates and closes
panes. Sidebar document drops select the nearest edge; the file stays put.
Sidebar documents retain their existing rows, folder hierarchy, pins and
favorites; splitting adds no sidebar group. Opening an unrelated document
suspends the group; opening one of its documents or returning to the Space
restores it. Links and history stay in a pane.

All retained editors participate in saving, conflict detection, path changes
and link rewrites. File watches include suspended groups. Save failures keep
the group intact and reveal the affected document. `search.Index.WithLive`
provides an immutable overlay of open edits for search, tags and backlinks.
`space.Split` stores only pane paths, size shares, orientation, active pane and
whether the group was shown in `spaces.json`; missing files reopen as empty
panes. Editor undo history remains in memory only.

### Editing

The primary file is a standard `.md` Markdown document, edited and autosaved
directly in place. Rich FreeFolio attributes that exceed basic CommonMark—page
icons, covers and word goals (YAML frontmatter), text colors, highlights and
hand-drawn annotations (`<mark>` / `<span>` with CSS fallbacks and `data-*`
attributes), callouts with custom emoji (`> [!NOTE]` alerts), disclosures
(`<details>`), resized or aligned figures, rich tables (`<table>` with widths,
spans and cell backgrounds) and multi-column layouts (`<div class="freefolio-columns">`, legacy `arcmd-columns` still read)—
round-trip losslessly through `internal/editor/markdown.go` while degrading
cleanly in other Markdown readers. Unmodified top-level blocks retain their
original author Markdown bytes via `ImportSource` chunk matching. Legacy
`.arcmd` JSON files (with format marker, version and stable block IDs) remain
supported in place for backwards compatibility. `internal/document` contains
the model, validation, cloning, structural editing and one shared undo history.
It uses the standard library and can be tested without the UI toolkit.

Text blocks contain runs with bold, italic, underline, strike, code and link
attributes. Tables contain rows and cells. Column groups contain column
containers and their child blocks. UTF-16 ranges form the native text-service
view of the tree. A transaction changes the model and selection atomically.
Nested operations form one undo step. IDs survive ordinary edits and history,
and duplicates and pasted structures receive fresh IDs.

`internal/editor` adapts MyGo's native text-input client, shapes styled runs,
and draws the editor. Text layout is cached by block ID, runs, metrics and
width. Selection moves reuse layout geometry. Tables share the document's
input and undo path. Their column widths are stored in the model. Narrow
windows stack columns vertically. Toolbars, slash commands and block gestures
invoke the same engine operations as the command palette.

The engine indexes leaf IDs and keeps UTF-16 and UTF-8 lengths in two Fenwick
trees. Text edits update lengths in logarithmic time; absolute positions are
resolved on demand instead of rewriting every following leaf. Input range
conversion and word navigation read only intersecting leaves. Word selection,
movement and deletion share `internal/wordboundary` (UAX #29 and pinned ICU CJK
data). Pairing, mixed-script spacing and Markdown prefix decisions live in the
UI-independent `internal/editrules` package. A flattened
display string is materialized only for consumers that need the whole value.
The writing surface supplies its accessibility value through MyGo's lazy
`Access` callback, including preedit for ordinary documents and a bounded
selection window for long documents. Visible blocks additionally expose heading,
list, image, table and cell semantics using the same layout and stable IDs. MyGo
keeps that callback's node type internal; a small generic bridge infers
the type and sets its exported `Value` field through reflection, without unsafe
access or a toolkit fork.

Consecutive text-only revisions reshape the affected top-level block and
resolve retained rows' text positions lazily. A heading also updates its
outline label; a table rebuilds its own geometry with the shared merged-cell
layouter. Height changes translate following geometry without reshaping
unrelated blocks. Virtualized layouts apply lazy suffix offsets; the ordinary
layout retains its linear geometry fallback. Unchanged-height edits skip it. Columns, structural edits and missed revisions
use the complete-layout fallback. Spatial bounding trees select visible rows
and decorations in paint order and prune caret hit-test candidates, including
columns and merged cells. Height changes refit the actual translated float32
rectangles so hit tests retain the previous tie and rounding behavior. Long
outlines remain virtualized during dragging while retaining the keyed source
row outside the viewport.

Find uses a Unicode-aware KMP matcher with the existing case-folding and
nonoverlapping-match rules. Text-only edits rescan one leaf and adjust later
matches; query or structural changes rebuild matches. Footnote references
are cached by block ID and reparsed only for the edited leaf; reference changes
recompute numbering, while formatting and structural changes rebuild the
index. Text-only undo owns affected runs; bounded history evicts old entries
without shifting the entire history slice. Structural history shares private
immutable blocks, while public snapshots remain independent mutable copies. A
32 MiB conservative history allowance supplements the 200-entry limit. Structural
transactions validate before publication and roll back errors or panics. Optional
in-memory committed-change logs replay source-checked edits without depending on
clock or random IDs. See [editor upgrade](editor-upgrade.md) for exact scope.
These caches do not alter the saved
format or the committed-text contract.

IME preedit edits a temporary model. Candidate updates within a leaf use the
same local text and layout path, without creating history or advancing the
committed version. Composition start and commit still retain full snapshots.
The save path and dirty-state cache read the committed snapshot until the
composition commits as one transaction. Clipboard data includes a
validated native fragment plus Markdown, semantic HTML and a Markdown text
alternative (verbatim selections keep their source). Whole selected tables and
columns retain their structure. Markdown pastes recognize headings, lists,
tables and code while literal editing contexts preserve source.

Markdown serialization and parsing live in `internal/editor/markdown.go`.
Existing `.md`, `.markdown` and `.mdx` files open in memory and save edits
directly back to the original file in place, never creating sidecar `.arcmd`
duplicates. Unedited blocks preserve the author's original Markdown formatting
from `ImportSource`.

Legacy `.arcmd` decode rejects unknown versions, fields, block types and invalid IDs or
table shapes. The app displays a read error and disables editing for that file.
Exports create a separate `.md` with a unique name. Unsupported imported HTML
and extensions are opaque text blocks. The editor supports merged table cells,
cell backgrounds, and structured HTML clipboard imports. Block formulas use
`internal/tex` for layout with embedded KaTeX fonts. Following Textus, formulas
are centered without a background at rest; focusing one reveals a bordered
source panel and a separate live preview with reserved space below. Complete
`$$` or `\[...\]` clipboard formulas import as math, and a copied math block
retains its type. Typing `$$` then Enter opens a math block; Enter on a closing
`$$` line returns to a paragraph. Inline `$...$` formulas use the same fonts in
text style. A retained layout wrapper maps model UTF-16 ranges to native object
positions for selection, caret placement, search and print output. Clicking a
formula reveals source until the caret leaves. Escaped dollars retain a literal
mark. This is native
Go rendering of the supported TeX subset, not the KaTeX JavaScript engine.

Autosave waits 700 ms using the frame clock. Writes use atomic replacement.
New files use atomic exclusive publication to avoid import/export collisions.
Switching documents, switching Spaces and closing the window flush first.

### Spaces

A space is a folder plus a name, glyph and color, kept in
`<config>/FreeFolio/spaces.json` with the order, the active space, pins and the
last open document of each. The same file keeps bookmarks: places marked in
documents by top-level block ID, with an excerpt that finds the block again
in a Markdown file read afresh. They live outside the document so marking a
place never edits or converts it. Switching a space swaps the document list, the
theme's accent and the chrome tint, and reopens the space's last document.

Registry version 18 adds `Space.NoteListFolder`: an empty value selects all
folders, `.` selects the root, and other values select a relative folder.
All folder entry points save it through the existing navigation save queue.
The first list frame restores it independently of the open document. Migration
from older registries derives it once from `LastOpen`; subsequent loads retain
explicit choices. Folder rename and deletion use the existing registry updates.

### Moving documents and links

`relocate.go` moves files and folders with their local image and cover resources.
Shared source attachments remain available. Conflicting destination pictures
receive distinct names, and URLs are rebased in current content, composition,
undo/redo states and saved versions for both `.md` and legacy `.arcmd`
documents. A resource failure rolls back the file move. Existing broken image
references are not repaired by moving a document.

Local image paths resolve relative to the document. New images default to the
note’s `assets/` folder. On main after v0.1.4, users can also select a shared
folder outside the space for new attachments. Covers stay inside the space.
See [attachment locations](attachment-locations.md). GIFs show their first frame.

`editor/images.go` owns image layout, recovery cards, focus targets and the
image preview. Figures follow Textus: natural size, centered in the column,
rounded corners and a soft shadow. Alt text remains in the model and is shown
in a failed-image card or while explicitly editing the description. Recovery
cards distinguish missing files, unreadable files, decode failures and unsupported
references, wrapping their actions on narrow panes. `imageactions.go` binds the
file picker to the original document and stable block ID; a replacement retains
the description and is one undo transaction. File-manager actions locate the
nearest existing parent when a picture is missing. Printing omits recovery
actions and limits a tall picture to the page height.

History transfer merges timestamp collisions without overwriting snapshots.
Source history is removed only after the destination has been populated. Links
resolve relative to their source document's space, then the saved space order.
Rename captures that resolution first, so another space's same-named document
keeps its links. Unopened native documents receive conflict-checked saves.

### System file opening

MyGo's `OnOpenFile` handles installed file associations and Dock drops. One
instance runs per configuration folder (`ClaimInstance`, `instance.go`): a later
launch hands its command line to the running window over the authenticated
loopback IPC, and otherwise waits on `instance.lock`, retrying the handoff. An
instance refuses handoffs from the start of a quit and releases the lock once its
own shutdown is done, not when Windows has destroyed the process, which a GPU
driver thread can hold up for a minute; MyGo's `RequestSingleInstanceLock` is not
used, as its socket takes launches until the event loop stops and its lock lasts
until the process is gone. `lifecycle.log` in the configuration folder records
each quit's steps and any wait of a launch. Packaged and development
runs register supported document extensions with `SetOpenFileExtensions`, so
MyGo delivers file events even for formats absent from the association manifest.
The installer registers `.excalidraw` as an editable whiteboard; compound
`.excalidraw.svg` files open directly without claiming ordinary SVG files.
The deepest matching Space owns an opened file, including favorites and opens
from file mode; files outside all registered folders open in file mode in the
same window. Opening a space document restores the suspended workspace first.
Only selected paths are held in memory. Search, recently deleted and the space
registry exclude them. The shared editor reads and saves at the original path.
Save As writes the committed model to the chosen destination and replaces the
current file tab; outside file mode it routes the destination by folder ownership.
Returning to the workspace restores the previous panes.
Loading an old configuration detaches its external collection without touching
the referenced files.

### PDF export and printing

An isolated editor snapshots the document and paginates it on A4 paper. The UI
renders one page at a time; native runs encode and write it on a worker before
scheduling the next page. The progress dialog allows cancellation, which removes
its temporary output. A completed export is published under an exclusive,
numbered filename, never over an existing PDF. Printing opens a unique temporary
PDF in the system viewer.

`internal/pdf.Writer` streams JPEG pages and retains only object offsets and a
Unicode alphabet. An invisible Unicode text layer uses the editor's cluster
positions for selection, copying and search; formula artwork and image pixels
remain raster content. This is not a tagged PDF or a fully vector export.

### PDF reading and editing

Spaces, file tabs and separate windows share `editor.PDFView`. The reader
uses `internal/pdfdoc` for geometry, text, outlines and system rendering
(PDFKit on macOS, Poppler on Linux, WinRT on Windows). The text writer and
source mode exclude PDFs. `readFile` returns a modification-time and size stamp.

The viewer stores pending gestures in normalized page coordinates with the
temporary view rotation. `internal/pdfedit` maps them through the page rotation
and crop box, appends standard annotations with appearance streams, and keeps
the original content and links. The page organizer retains page references and
materializes inherited attributes before rebuilding the page tree. Moving uses
the first destination page in the result. Reversing exchanges selected slots.
Blank pages inherit the selected page's geometry.

Pending annotations participate in dirty checks and the normal save-on-leave
policy. Explicit saves use the document's background save channel. The timed
text autosave skips PDFs. Annotation and page arrangement writes reject signed
documents and validate the result with pdfcpu. In-place edits recheck the stamp
before atomic replacement. The undo action checks the new stamp and pending
edits before restoring the previous bytes.

### Reading and inline editing

Document version 6 adds `Style.Script` (`sup`/`sub`), `Style.NoMath` for literal
Markdown dollars, `Block.ImageWidth`, and footnote blocks with `NoteLabel`.
Versions 1–5 migrate in memory; older versions claiming newer attributes are
rejected. Footnote definitions keep styled text, references stay lossless in
runs, and numbering follows first reference order. Jump/return remembers the
originating reference. Scripts use native inline objects per grapheme because
MyGo 0.7.4 measures baseline shifts but its glyph painter omits the displacement.
The layout mapping preserves selection boundaries and the PDF text layer.

`linkpopover.go` edits a captured range beside the link. A revision check
cancels stale edits. Local wiki previews wait 450ms, prefer retained live
editors, and disappear on scrolling or Escape. They never create documents.
`autopair.go` tracks only generated closers, wraps existing styled selections,
and pairs IME text only on commit. Paste bypasses pairing.

Image resizing previews a width outside the document and commits once on
release; arrow keys resize and Home restores natural size. The preview supports
5%–800% continuous zoom at the pointer, pan, fit and original-size controls.
Reading font size and line height are global preferences, separate from fixed
PDF paper metrics. Each retained editor has a session reading lock. The engine
rejects text and structural transactions, composition, undo and redo while
locked; selection, copy, search and navigation remain available.
