package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chatgpt"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/database"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/editor/dbview"
	"github.com/OUBIGFA/FreeFolio/internal/formats"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/mdz"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/spacefs"
	"github.com/OUBIGFA/FreeFolio/internal/trashbin"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo"
)

// Questions about a space (Q&A): the panel right of the document asks a
// model about the active space's documents. The model explores them with
// read-only tools (package spacefs) the way a coding agent explores a
// repository, and answers citing the lines it read; a citation opens the
// document at that block. There is no vector index.
//
// Each space keeps its own conversation for the session. A question runs
// on a goroutine bound to the space it was asked in; its events come back
// to the main thread through win.Update.

// apiKeySecret is the API key's filename in the local credential store.
const apiKeySecret = "ai-api-key"

// secretStore is the local credential store; tests can use a map.
type secretStore interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

// oneBotHost is what OneBot needs from the window: documents and spaces,
// trash and undo, the shared chrome and the ChatGPT connection.
type oneBotHost interface {
	asyncPost() func(func())
	importSpaceIcon(string) (string, error)
	spaceIconImage(string) *ui.Bitmap
	persistPreferences() error
	activeDocument() *document
	activeTree() []*vault.Node
	appConfig() Config
	boardAgentTools(d *document, deliver func(func())) []agent.Tool
	boardOnScreen() bool
	layoutResizing() bool
	cachedTree(id string) []*vault.Node
	chatGPT() *chatGPTState
	chatImageTool(d *document) *agent.Tool
	oneBotImageModels() []editor.BoardAIModel
	clearPicks(anchor string)
	clock() time.Time
	consumeDragGrab()
	currentLook() spaceLook
	docNodes() []*vault.Node
	fileLocations() *space.Space
	sidebarBarVisible(foot bool) bool
	sidebarUtilityBarVisible() bool
	brandInLeftOneBot() bool
	filePicker() func(done func(paths []string))
	isDocOf(d dragged) bool
	notify(format string, args ...any)
	offerUndo(title, name string, undo func())
	oneBotTrashPath(sp *space.Space, rel string) (string, error)
	oneBotRestorePath(sp *space.Space, trashID string) (string, error)
	oneBotMkdir(sp *space.Space, rel string) error
	oneBotMovePath(sp *space.Space, from, to string) (string, error)
	noteOneBotApplied(sp *space.Space, rel string)
	autosaveEnabled() bool
	reloadFromDisk(d *document)
	openAnywhere(id, rel string) bool
	openRecordPeek(dbDoc *document, store *database.Store, sp *space.Space, rec *database.Record, mode string)
	openSettings(tab string)
	preferences() *prefs.Prefs
	rawGroupFor(spID, rel string) []string
	refreshTree()
	replaceReferences(old, replacement *document)
	residentDocuments() []*document
	releaseOneBotDocument(d *document)
	resizerTip(c *ui.Context, h ui.Element, hint string)
	resizerTipAt(c *ui.Context, h ui.Element, hint string, horizontal, towardEnd bool)
	restoreDeleted(it trashbin.Item)
	savePrefs()
	savePrefsAsync()
	saveState()
	spaces() *space.State
	titleBar(c *ui.Context) ui.TitleBar
	recycleDocument(sp *space.Space, rel, full string, allowOversize bool) (trashbin.Item, error)
	window() *mygo.Window
	windowWidth() float32
	withKey(tip, id string) string
}

type qaState struct {
	// working keeps the documents a running turn changes in memory, so the
	// user may switch files or spaces while OneBot carries on in the background.
	working             map[*document]int
	assistantDraft      *prefs.Assistant
	assistantURL        string
	assistantURLMode    bool
	assistantError      string
	assistantAvatars    *remoteImages
	promptSize          ui.Point
	promptDragging      bool
	host                oneBotHost
	editOptionsOpen     bool
	attachments         []oneBotAttachmentItem
	dropHover           bool
	editMode            bool
	editScope           string
	editPaths           []string
	editTask            *oneBotTask
	editHistory         []*oneBotTask
	editHistoryOpen     bool
	historyOpen         bool
	historyLoading      bool
	historyLoaded       bool
	historyErr          error
	historyEpoch        uint64
	history             []oneBotConversationSummary
	historyQuery        string
	historyScope        int // 0: current space, 1: all spaces (OpenTV SessionDrawer)
	historyConfirmClear bool
	historyList         ui.ListState
	// agentMode: "" (full execution), "plan" (plan-only, read-only), "direct" (auto-apply edits).
	agentMode           string
	slashOpen           bool
	mentionOpen         bool
	mentionQuery        string
	mentionTab          int // 0: documents/nodes, 1: spaces
	queueOpen           bool
	todoOpen            bool
	customCommands      []oneBotCustomCommand
	customCommandsSpace string
	editingQueueID      string
	editingQueueTxt     string
	pendingMidRun       *oneBotQueuedMessage
	pendingMidRunOpen   bool
	renameJobs          map[string]*oneBotRenameJob
	renameEpoch         uint64
	renameEditID        string
	renameEditText      string
	renameEditFocused   bool
	renameActive        bool
	loaderSeed          int
	editFollow          bool
	editCount           int
	editNewPath         string
	editDocumentsOpen   bool
	editDocQuery        string
	open                bool
	input               string
	// quotes are selections added to the input, sent with the next message.
	quotes []oneBotQuote
	// sessions are the conversations by space ID.
	sessions map[string]*qaSession
	// spaces are the read-only views of the spaces, by ID, kept so their
	// rendered pages are reused between questions.
	spaces map[string]*spacefs.FS
	// scopeDoc, when non-empty, scopes OneBot to this single document in
	// scopeSpace instead of the whole space.
	scopeSpace string
	scopeDoc   string
	// focusInput puts the caret in the question field next frame.
	focusInput       bool
	meterOpen        bool
	modelPickerOpen  bool
	modelPickerQuery string
	// copiedKey and copiedUntil provide transient check feedback on copy/insert.
	copiedKey   string
	copiedUntil time.Time
	// editingTurn edits a prior user prompt inline before branching/resending.
	editingTurn   *qaTurn
	editingText   string
	focusEditTurn bool
	// shown is the panel's width as last drawn, sliding open or closed.
	shown             float32
	resizing          bool
	dragging          bool
	dragWidth         float32
	composerDragging  bool
	composerDragMoved bool
	composerDragH     float32
	composerLastH     float32

	secrets secretStore
	// keys are the connection's API keys read from the store, keyRead once
	// they were asked; keysOff those turned off; keyShown are those the
	// settings show in full.
	keys            []string
	keysOff         []string
	keyShown        map[string]bool
	keyRead         bool
	keyID           string
	manualName      string
	modelSearch     string
	capabilityModel string
	clearModelsFor  string
	modelsEpoch     uint64
	modelsCancel    context.CancelFunc
	catalogErr      error
	keyErr          error
	// keyInput is the settings' field for adding keys.
	keyInput string
	// keyTests are the last tests of keyTestFor's keys, by key.
	keyTests   map[string]keyTest
	keyTestFor string
	keyTestGen uint64

	// models are the service's models, listed for modelsFor (its address
	// and key) so a change of either discards the list; another list is
	// fetched only on request. manualModel types a name instead of choosing one.
	models      []agent.ModelInfo
	modelsFor   string
	modelsBusy  bool
	modelsErr   error
	modelsList  ui.ListState
	settingsTab int
	// listModels lists a service's models; tests replace it.
	listModels func(agent.Settings) ([]agent.ModelInfo, error)

	// provider makes the model service of the settings; tests replace it.
	provider func(agent.Settings) agent.Provider
	// sync runs questions on the calling goroutine, for tests.
	sync bool
}

// qaSession is one space's conversation.
type qaSession struct {
	assistantID     string
	modelRef        *prefs.AIModelRef
	id              string
	title           string
	titleSource     string
	pinned          bool
	spaceID         string
	created         time.Time
	updated         time.Time
	deleted         bool
	source          string
	history         []agent.Message
	activeHistory   []agent.Message
	contextStart    int
	contextTokens   int
	cachedTokens    int
	totalInput      int
	totalOutput     int
	compacting      bool
	turns           []*qaTurn
	queued          []oneBotQueuedMessage
	steerMu         sync.Mutex
	steering        []oneBotQueuedMessage
	runID           uint64
	pendingQuestion *oneBotPendingQuestion
	todos           []agent.TodoItem
	suggestion      string
	suggestGen      uint64
	suggestCancel   context.CancelFunc
	cancel          context.CancelFunc
	list            ui.ListState
	rows            []qaRow
	rowState        []qaRowsState
	preview         qaPreviewState
}

type oneBotQueuedMessage struct {
	id           string
	spaceID      string
	planOnly     bool
	review       bool
	text         string
	quotes       []oneBotQuote
	parts        []agent.ContentPart
	badges       []oneBotAttachmentBadge
	writableRels []string
}

func (s *qaSession) running() bool {
	return s != nil && (s.cancel != nil || s.compacting || len(s.turns) > 0 && s.turns[len(s.turns)-1].revealing)
}

// qaTurn is a question and what was done to answer it.
type qaTurn struct {
	assistant *prefs.Assistant
	edit      *oneBotTask
	planOnly  bool
	review    bool
	// editUnavailable marks a turn with writable documents whose model has
	// no tool calls: it can only answer, never change the documents.
	editUnavailable bool
	model           string
	finishReason    string
	question        string
	questionOpen    bool
	startedAt       time.Time
	duration        time.Duration
	quotes          []oneBotQuote
	attachments     []oneBotAttachmentBadge
	parts           []agent.ContentPart
	// start is the length of the history before the question, to which a
	// retry rolls it back.
	start             int
	contextBreakAfter bool
	prevContextStart  int
	prevActiveHistory []agent.Message
	compacting        bool
	contextNotice     string
	steeredNotes      []string
	steps             []*qaStep
	answer            string
	continueBase      int
	thinking          bool
	running           bool
	// revealing outlives the provider: buffered text and its final fade must
	// finish even if all deltas and the done event arrive before one UI frame.
	revealing            bool
	retrying             bool
	epoch                uint64
	stopped              bool
	err                  error
	loader               qaLoaderState
	reasoning            string
	thinkStartedAt       time.Time
	thinkDuration        time.Duration
	reasoningOpen        bool
	reasoningUserToggled bool
	// expanded and userToggled control whether the exploration timeline is open.
	expanded        bool
	userToggled     bool
	prepOpen        map[int]bool
	sourcesOpen     bool
	hoverSource     int
	nextHoverSource int
	view            qaTurnView
	stream          qaStream
}

// stepsOpen reports whether the agent exploration timeline is expanded.
// By default it stays open while exploring and folds once the answer streams,
// unless the user explicitly toggled it.
func (t *qaTurn) stepsOpen() bool {
	if t.userToggled {
		return t.expanded
	}
	return t.expanded || ((t.running || t.revealing) && t.displayAnswer() == "")
}

func (t *qaTurn) reasoningExpanded() bool {
	if t.reasoningUserToggled {
		return t.reasoningOpen
	}
	return t.reasoningOpen || t.thinking
}

// qaStep is one tool call, as the panel lists it.
type qaStep struct {
	call       agent.ToolCall
	done       bool
	failed     bool
	result     string
	startedAt  time.Time
	duration   time.Duration
	open       bool
	hitsParsed bool
	hits       []qaStepHit
}

// qaStepHit is one previewable item inside a search/grep/glob/links result.
type qaStepHit struct {
	path string
	line int
	head string
	loc  string
	text string
}

// qaReady reports whether a question can be asked, and why not.
func (ob *qaState) qaReady() error {
	if ob.host.preferences() == nil {
		return errors.New(i18n.T("无法读取设置"))
	}
	if ob.host.preferences().AI.Current() == nil {
		return errors.New(i18n.T("请先添加供应商"))
	}
	settings := ob.qaSettings()
	if settings.Protocol == agent.ChatGPT {
		if ob.host.chatGPT().busyID == settings.ConnectionID {
			return errors.New(i18n.T("正在处理 ChatGPT 连接"))
		}
		if !ob.host.chatGPT().chatGPTSession().Sharing && !ob.host.chatGPT().chatGPTSession().Pending {
			if ob.host.chatGPT().chatGPTSession().Status == chatgpt.Connected {
				return errors.New(i18n.T("已登录 ChatGPT，但尚未允许使用套餐；请在设置中授权"))
			}
			return errors.New(i18n.T("请先登录 ChatGPT"))
		}
	}
	switch err := settings.Check(); {
	case err == nil:
		return nil
	case errors.Is(err, agent.ErrNoKey) && ob.keyErr != nil:
		return errors.New(i18n.T("无法读取 API Key：") + ob.keyErr.Error())
	case errors.Is(err, agent.ErrBadAddress):
		return errors.New(i18n.T("服务地址须以 https:// 开头（本机服务可用 http://）"))
	case errors.Is(err, agent.ErrNoModel):
		return errors.New(i18n.T("还没有设置模型"))
	default:
		return errors.New(i18n.T("还没有设置 API Key"))
	}
}

func (ob *qaState) qaSession(spaceID string) *qaSession {
	q := ob
	if q.sessions == nil {
		q.sessions = map[string]*qaSession{}
	}
	s := q.sessions[spaceID]
	if s == nil {
		s = &qaSession{spaceID: spaceID, list: ui.ListState{FollowEnd: true, FollowAnimation: &ui.Smooth}}
		q.sessions[spaceID] = s
	}
	return s
}

// QAPage is a document file as the agent reads it: its Markdown, each
// line knowing its top-level block.
func QAPage(name, content string) (*spacefs.Page, error) {
	if vault.IsPDF(name) {
		return pdfQAPage(name, content)
	}
	if vault.IsMDZ(name) {
		arc, err := mdz.OpenBytes([]byte(content))
		if arc == nil {
			return nil, err
		}
		defer arc.Close()
		var order []string
		if ep := arc.EntryPoint(); ep != "" {
			order = append(order, ep)
		}
		for _, p := range arc.MarkdownPages() {
			if p != arc.EntryPoint() {
				order = append(order, p)
			}
		}
		cnt := min(len(order), 200)
		var parts []spacefs.Part
		for i := range cnt {
			pagePath := order[i]
			md, err := arc.ReadMarkdown(pagePath)
			if err != nil {
				continue
			}
			txt := strings.TrimSpace(md)
			head := "## " + pagePath
			if txt != "" {
				head += "\n" + txt
			}
			parts = append(parts, spacefs.Part{
				Block: "mdz:" + pagePath,
				Text:  head,
			})
		}
		return spacefs.PageOf(name, parts), nil
	}
	if vault.IsDatabase(name) {
		return pageOfDatabaseMarkdown(name, content), nil
	}
	if vault.IsWhiteboard(name) {
		return whiteboardQAPage(name, content)
	}
	if vault.IsConverted(name) {
		md, err := formats.Convert(name, []byte(content))
		if err != nil {
			return nil, convertError(err)
		}
		return pageOfDocument(name, editor.ImportMarkdown(md)), nil
	}
	if vault.IsSource(name) {
		body, _ := splitSource(content)
		return pageOfDocument(name, sourceModel(name, body)), nil
	}
	var doc *model.Document
	if strings.EqualFold(path.Ext(name), ".arcmd") {
		d, err := model.Decode(content)
		if err != nil {
			return nil, err
		}
		doc = d
	} else {
		doc = editor.ImportMarkdown(content)
	}
	return pageOfDocument(name, doc), nil
}

func pageOfDocument(name string, doc *model.Document) *spacefs.Page {
	text, spans := editor.MarkdownSourceSpans(doc)
	page := spacefs.PageOf(name, []spacefs.Part{{Text: text}})
	page.Spans = nil
	for _, span := range spans {
		page.Spans = append(page.Spans, spacefs.Span{Block: span.Block, Index: span.Index, From: span.From, To: span.To})
	}
	return page
}

var dbSnapshotLinkRe = regexp.MustCompile(`\[[^\]]*\]\(([^()\n]+)\)`)

func pageOfDatabaseMarkdown(name, content string) *spacefs.Page {
	db, err := database.DecodeDatabaseMarkdown(content)
	if err != nil {
		ex := extractDatabaseSearchText(name, content)
		return spacefs.PageOf(name, []spacefs.Part{{Block: "db:header", Text: ex.Text}})
	}
	var hdr strings.Builder
	title := strings.TrimSpace(db.Title)
	if title == "" {
		title = vault.Title(name)
	}
	hdr.WriteString("# ")
	hdr.WriteString(title)
	if desc := strings.TrimSpace(db.Description); desc != "" {
		hdr.WriteString("\n\n")
		hdr.WriteString(desc)
	}
	if len(db.Properties) > 0 {
		hdr.WriteString("\n\nProperties:")
		for _, p := range db.Properties {
			if p.Name != "" {
				hdr.WriteByte(' ')
				hdr.WriteString(p.Name)
				hdr.WriteString("(")
				hdr.WriteString(string(p.Type))
				hdr.WriteString(")")
			}
		}
	}

	parts := []spacefs.Part{{Block: "db:header", Text: hdr.String()}}
	const snapStart = "<!-- arcmd-db:snapshot:start -->"
	const snapEnd = "<!-- arcmd-db:snapshot:end -->"
	if sIdx := strings.Index(content, snapStart); sIdx >= 0 {
		rest := content[sIdx+len(snapStart):]
		if eIdx := strings.Index(rest, snapEnd); eIdx >= 0 {
			rest = rest[:eIdx]
		}
		headerAdded := false
		for _, line := range strings.Split(strings.ReplaceAll(rest, "\r\n", "\n"), "\n") {
			tr := strings.TrimSpace(line)
			if !strings.HasPrefix(tr, "|") {
				continue
			}
			inner := strings.Trim(tr, "| ")
			if strings.Trim(inner, "-:| ") == "" {
				continue
			}
			if !headerAdded {
				parts[0].Text += "\n\n" + tr
				headerAdded = true
				continue
			}
			recKey := ""
			if m := dbSnapshotLinkRe.FindStringSubmatch(tr); m != nil {
				recKey = strings.TrimSpace(m[1])
				if u, uerr := url.PathUnescape(recKey); uerr == nil {
					recKey = u
				}
			}
			parts = append(parts, spacefs.Part{Block: "rec:" + recKey, Text: tr})
		}
	} else {
		for _, rec := range db.InlineRows {
			if rec == nil {
				continue
			}
			var cols []string
			cols = append(cols, rec.Title)
			for _, p := range db.Properties {
				if p.Type == database.PropTitle {
					continue
				}
				cols = append(cols, database.FormatValue(p, rec.ValueFor(p)))
			}
			parts = append(parts, spacefs.Part{Block: "rec:" + rec.ID, Text: "| " + strings.Join(cols, " | ") + " |"})
		}
	}
	return spacefs.PageOf(name, parts)
}

func pageOfDatabaseStore(name string, store *database.Store) *spacefs.Page {
	if store == nil || store.Database() == nil {
		return spacefs.PageOf(name, nil)
	}
	db := store.Database()
	res := store.Query("", database.QueryOptions{Now: time.Now()})
	docDir := path.Dir(name)
	if docDir == "." {
		docDir = ""
	}
	var hdr strings.Builder
	hdr.WriteString("# ")
	hdr.WriteString(db.Title)
	if desc := strings.TrimSpace(db.Description); desc != "" {
		hdr.WriteString("\n\n")
		hdr.WriteString(desc)
	}
	var colNames []string
	for _, p := range db.Properties {
		colNames = append(colNames, p.Name)
	}
	hdr.WriteString("\n\n| ")
	hdr.WriteString(strings.Join(colNames, " | "))
	hdr.WriteString(" |")

	parts := []spacefs.Part{{Block: "db:header", Text: hdr.String()}}
	rows := res.Rows
	if len(rows) == 0 && len(res.Groups) > 0 {
		for _, g := range res.Groups {
			rows = append(rows, g.Rows...)
		}
	}
	for _, rec := range rows {
		if rec == nil {
			continue
		}
		var cells []string
		for _, p := range db.Properties {
			if p.Type == database.PropTitle {
				title := rec.Title
				if rec.Path != "" {
					cells = append(cells, fmt.Sprintf("[%s](%s)", title, rec.Path))
				} else {
					cells = append(cells, title)
				}
				continue
			}
			cells = append(cells, database.FormatValue(p, rec.ValueFor(p)))
		}
		_ = docDir
		parts = append(parts, spacefs.Part{Block: "rec:" + rec.ID, Text: "| " + strings.Join(cells, " | ") + " |"})
	}
	return spacefs.PageOf(name, parts)
}

// qaSpace is the space's read-only view, with the unsaved text of its
// open documents.
func (ob *qaState) qaSpace(spaceID string) *spacefs.FS {
	sp := ob.qaSpaceByID(spaceID)
	if sp == nil {
		return nil
	}
	q := ob
	if q.spaces == nil {
		q.spaces = map[string]*spacefs.FS{}
	}
	fs := q.spaces[spaceID]
	if fs == nil || fs.Root != sp.Root {
		fs = spacefs.New(sp.Root, QAPage)
		q.spaces[spaceID] = fs
	}
	if sp.IsExternal() {
		files := sp.ExternalFiles
		if files == nil {
			files = map[string]string{}
		}
		fs.SetFiles(files)
	}
	live := map[string]*spacefs.Page{}
	for _, d := range ob.host.residentDocuments() {
		if d.space == sp && d.loadErr == nil && d.isDatabase() {
			live[d.rel] = pageOfDatabaseStore(d.rel, d.dbView.Store)
			continue
		}
		if d.space == sp && d.loadErr == nil && d.dirty() {
			live[d.rel] = d.qaPage()
		}
	}
	fs.SetLive(live)
	return fs
}

// activeScopeDoc returns the single document OneBot is currently scoped to in
// sp, or "" when OneBot covers the whole space (or runs in file mode).
func (ob *qaState) activeScopeDoc(sp *space.Space) string {
	if sp == nil || ob.host.fileLocations() != nil || ob.scopeDoc == "" || ob.scopeSpace != sp.ID {
		return ""
	}
	if d := ob.host.activeDocument(); d != nil && d.space == sp && d.rel == ob.scopeDoc && d.loadErr == nil {
		return ob.scopeDoc
	}
	if ob.host.isDocOf(dragged{sp.ID, ob.scopeDoc}) {
		return ob.scopeDoc
	}
	return ""
}

// syncScopeOnOpen sets OneBot's initial scope when opened or reset: if a
// document is open and the preference is enabled, scope to that document;
// from the space home page (or when disabled), scope to the whole space.
func (ob *qaState) syncScopeOnOpen() {
	if ob.host.fileLocations() != nil {
		ob.scopeSpace, ob.scopeDoc = "", ""
		return
	}
	if ob.host.preferences().AI.AutoAttachOpenDoc() {
		if d := ob.host.activeDocument(); d != nil && d.space != nil && d.loadErr == nil {
			ob.scopeSpace, ob.scopeDoc = d.space.ID, d.rel
			return
		}
	}
	ob.scopeSpace, ob.scopeDoc = "", ""
}

// qaScopedSpace returns a read-only view restricted to docRel (plus any
// explicitly attached extraRels) when docRel is set, or the full space view.
func (ob *qaState) qaScopedSpace(spaceID, docRel string, extraRels []string) *spacefs.FS {
	if docRel == "" {
		return ob.qaSpace(spaceID)
	}
	sp := ob.qaSpaceByID(spaceID)
	if sp == nil {
		return nil
	}
	files := map[string]string{}
	addRel := func(rel string) {
		if rel == "" {
			return
		}
		if _, ok := files[rel]; ok {
			return
		}
		root, name, err := fileLocation(sp, rel)
		if err != nil {
			return
		}
		full, err := vault.Resolve(root, name)
		if err != nil {
			return
		}
		files[rel] = full
	}
	addRel(docRel)
	for _, rel := range extraRels {
		addRel(rel)
	}
	fs := spacefs.New(sp.Root, QAPage)
	fs.SetFiles(files)
	live := map[string]*spacefs.Page{}
	for _, d := range ob.host.residentDocuments() {
		if d.space != sp || d.loadErr != nil {
			continue
		}
		if _, ok := files[d.rel]; !ok {
			continue
		}
		if d.isDatabase() {
			live[d.rel] = pageOfDatabaseStore(d.rel, d.dbView.Store)
		} else if d.dirty() {
			live[d.rel] = d.qaPage()
		}
	}
	fs.SetLive(live)
	return fs
}

// The file browser keeps its panel state only until the user returns to a space.
func (ob *qaState) setOneBotOpen(open bool) {
	ob.open = open
	if ob.host == nil || ob.host.fileLocations() != nil {
		return
	}
	p := ob.host.preferences()
	if p != nil && p.OneBotOpen != open {
		p.OneBotOpen = open
		ob.host.savePrefsAsync()
	}
}

// toggleQA opens or closes the panel; opening puts the caret in it.
func (ob *qaState) toggleQA() {
	ob.setOneBotOpen(!ob.open)
	ob.focusInput = ob.open
	if ob.open {
		ob.ensureDefaultModelFallback()
		ob.syncScopeOnOpen()
	}
}

// askQA asks the active space the question typed.
func (ob *qaState) askQA() {
	text := strings.TrimSpace(ob.input)
	sp := ob.qaActiveSpace()
	if sp == nil {
		return
	}
	sess := ob.qaSession(sp.ID)
	sess.cancelSuggestion()
	if sess.cancel != nil || sess.compacting {
		if text == "" && (ob.editMode || len(ob.attachments) == 0 && len(ob.quotes) == 0) {
			return
		}
		if ob.editMode {
			return
		}
		if expanded, ok := ob.resolveCustomSlashCommand(sp, text); ok {
			text = expanded
		}
		ob.input = ""
		quotes := ob.quotes
		ob.quotes = nil
		items := ob.attachments
		ob.attachments = nil
		parts, badges, writableRels := splitOneBotAttachmentItems(items)
		msg := oneBotQueuedMessage{
			id:           model.NewID(),
			spaceID:      sp.ID,
			planOnly:     ob.agentMode == "plan",
			review:       !ob.host.preferences().AI.Direct,
			text:         text,
			quotes:       quotes,
			parts:        parts,
			badges:       badges,
			writableRels: writableRels,
		}
		ob.slashOpen = false
		ob.mentionOpen = false
		ob.dispatchMidRunMessage(sess, msg)
		return
	}
	if n := len(sess.turns); n > 0 && sess.turns[n-1].revealing {
		// The provider has already returned. No completion callback remains
		// to send a queued message once the last words become visible.
		ob.stopQA()
	}
	if !ob.editMode && len(ob.attachments) == 0 && len(ob.quotes) == 0 {
		switch text {
		case "/clear":
			ob.input = ""
			ob.slashOpen = false
			ob.clearOneBotContext(sp.ID)
			return
		case "/new":
			ob.input = ""
			ob.slashOpen = false
			ob.clearQA()
			return
		case "/plan":
			ob.input = ""
			ob.slashOpen = false
			if ob.agentMode == "plan" {
				ob.agentMode = ""
			} else {
				ob.agentMode = "plan"
			}
			return
		case "/compact":
			ob.input = ""
			ob.slashOpen = false
			ob.compactOneBotContext(sp.ID)
			return
		}
	}
	if !ob.editMode {
		if expanded, ok := ob.resolveCustomSlashCommand(sp, text); ok {
			text = expanded
		}
	}
	ob.slashOpen = false
	ob.mentionOpen = false
	// Quoted text or attachments make a message on their own; an edit still
	// needs its instruction.
	if text == "" && (ob.editMode || len(ob.attachments) == 0 && len(ob.quotes) == 0) {
		return
	}
	if ob.editMode {
		task := ob.editTask
		if task != nil && !task.Running && !task.Applying {
			applied := false
			for _, candidate := range task.Candidates {
				for _, ch := range candidate.Changes {
					if ch.Status == "saved" || ch.Status == "applied" {
						applied = true
					}
				}
			}
			if applied {
				next, err := ob.continueOneBotTask(task)
				if err != nil {
					task.Error = err.Error()
					return
				}
				ob.keepOneBotTask(task)
				task = next
				ob.editTask = next
				ob.editFollow = false
			} else if len(task.Candidates) > 0 {
				ob.keepOneBotTask(task)
				next := *task
				next.ID = model.NewID()
				next.Targets = append([]oneBotTarget(nil), task.Targets...)
				next.Receipts = nil
				next.cancel = nil
				task = &next
				ob.editTask = task
			}
		}
		if task == nil {
			scope := ob.editScope
			if scope == "" {
				scope = "document"
			}
			var err error
			task, err = ob.captureOneBotTask(scope)
			if err != nil {
				ob.host.notify("%s", err.Error())
				return
			}
			ob.editTask = task
		}
		if task.Running || task.Applying {
			return
		}
		if task.Scope == "new" {
			task.NewPath = strings.TrimSpace(ob.editNewPath)
		}
		task.Direct = ob.host.preferences().AI.Direct
		count := ob.editCount
		if count < 1 {
			count = 1
		}
		ob.input = ""
		quotes := ob.quotes
		ob.quotes = nil
		items := ob.attachments
		ob.attachments = nil
		parts, badges, _ := splitOneBotAttachmentItems(items)
		ob.mergeOneBotEditableAttachments(task, items)
		task.Parts = parts
		task.Quotes = oneBotQuotePrompt(quotes)
		s := ob.qaSession(task.SpaceID)
		turn := &qaTurn{assistant: ob.host.preferences().AI.Assistant(s.assistantID), model: ob.qaSettings().Model, start: len(s.history), question: text, quotes: quotes, attachments: badges, parts: parts, edit: task}
		s.turns = append(s.turns, turn)
		s.list.ScrollToEnd()
		ob.saveOneBotConversation(task.SpaceID, s)
		ob.runOneBotEdit(task, text, count, ob.editFollow)
		ob.editFollow = false
		return
	}
	ob.input = ""
	quotes := ob.quotes
	ob.quotes = nil
	items := ob.attachments
	ob.attachments = nil
	parts, badges, writableRels := splitOneBotAttachmentItems(items)
	ob.askWithAttachments(sp.ID, text, quotes, parts, badges, writableRels)
}

func splitOneBotAttachmentItems(items []oneBotAttachmentItem) (parts []agent.ContentPart, badges []oneBotAttachmentBadge, writableRels []string) {
	if len(items) == 0 {
		return nil, nil, nil
	}
	parts = make([]agent.ContentPart, 0, len(items))
	badges = make([]oneBotAttachmentBadge, 0, len(items))
	seenRel := map[string]bool{}
	for _, item := range items {
		parts = append(parts, item.Part)
		badges = append(badges, item.badge())
		if item.Editable && item.RelPath != "" && !seenRel[item.RelPath] {
			seenRel[item.RelPath] = true
			writableRels = append(writableRels, item.RelPath)
		}
	}
	return parts, badges, writableRels
}

// ask runs a question in the space with the ID. Quoted selections go
// before the question in the model's copy only; the turn shows badges.
func (ob *qaState) ask(spaceID, question string, quotes []oneBotQuote) {
	ob.askWithAttachments(spaceID, question, quotes, nil, nil, nil)
}

func (ob *qaState) askWithAttachments(spaceID, question string, quotes []oneBotQuote, parts []agent.ContentPart, badges []oneBotAttachmentBadge, writableRels []string) {
	ob.sendQuestion(spaceID, oneBotQueuedMessage{text: question, quotes: quotes, parts: parts, badges: badges, writableRels: writableRels})
}

func formatOneBotUserMessage(q oneBotQueuedMessage) agent.Message {
	text := q.text
	if text == "" && len(q.parts) > 0 {
		text = "请结合附件内容回答"
	}
	if len(q.quotes) > 0 {
		text = oneBotQuotePrompt(q.quotes) + "\n" + text
	}
	return agent.Message{Role: agent.User, Text: text, Parts: q.parts}
}

func (ob *qaState) dispatchMidRunMessage(sess *qaSession, msg oneBotQueuedMessage) {
	if sess == nil {
		return
	}
	if msg.spaceID == "" {
		msg.spaceID = sess.spaceID
	}
	switch ob.host.preferences().AI.EffectiveRunningSendMode() {
	case prefs.OneBotSendSteer:
		ob.steerMidRunMessage(sess, msg)
	case prefs.OneBotSendQueue:
		ob.queueMidRunMessage(sess, msg)
	default:
		// If a previous choice is still open, keep it in the queue so nothing is lost.
		if ob.pendingMidRunOpen && ob.pendingMidRun != nil {
			prev := *ob.pendingMidRun
			if prev.spaceID == "" || prev.spaceID == sess.spaceID {
				ob.queueMidRunMessage(sess, prev)
			} else if other := ob.sessions[prev.spaceID]; other != nil {
				ob.queueMidRunMessage(other, prev)
			}
		}
		copyMsg := msg
		ob.pendingMidRun = &copyMsg
		ob.pendingMidRunOpen = true
	}
}

func (ob *qaState) queueMidRunMessage(sess *qaSession, msg oneBotQueuedMessage) {
	if sess == nil {
		return
	}
	sess.queued = append(sess.queued, msg)
	ob.queueOpen = true
}

func (ob *qaState) steerMidRunMessage(sess *qaSession, msg oneBotQueuedMessage) {
	if sess == nil {
		return
	}
	if sess.cancel == nil && !sess.compacting {
		ob.sendQuestion(sess.spaceID, msg)
		return
	}
	sess.steerMu.Lock()
	sess.steering = append(sess.steering, msg)
	sess.steerMu.Unlock()
	ob.queueOpen = true
}

func (s *qaSession) drainSteering() []oneBotQueuedMessage {
	s.steerMu.Lock()
	defer s.steerMu.Unlock()
	if len(s.steering) == 0 {
		return nil
	}
	out := s.steering
	s.steering = nil
	return out
}

func (s *qaSession) snapshotSteering() []oneBotQueuedMessage {
	s.steerMu.Lock()
	defer s.steerMu.Unlock()
	if len(s.steering) == 0 {
		return nil
	}
	return slices.Clone(s.steering)
}

func (s *qaSession) removeSteering(id string) (oneBotQueuedMessage, bool) {
	s.steerMu.Lock()
	defer s.steerMu.Unlock()
	for i, item := range s.steering {
		if item.id == id {
			s.steering = append(s.steering[:i:i], s.steering[i+1:]...)
			return item, true
		}
	}
	return oneBotQueuedMessage{}, false
}

func (ob *qaState) sendQuestion(spaceID string, q oneBotQueuedMessage) {
	ob.ensureDefaultModelFallback()
	s := ob.qaSession(spaceID)
	s.contextStart = max(0, min(s.contextStart, len(s.history)))
	offset := ob.loaderSeed
	ob.loaderSeed++
	settings := ob.qaSettings()
	if cur := ob.host.preferences().AI.Current(); cur != nil && cur.Model != "" {
		s.modelRef = &prefs.AIModelRef{Connection: cur.ID, Model: cur.Model}
	}
	turn := &qaTurn{
		assistant:   ob.host.preferences().AI.Assistant(s.assistantID),
		planOnly:    q.planOnly || ob.agentMode == "plan",
		review:      q.review || !ob.host.preferences().AI.Direct,
		model:       settings.Model,
		question:    q.text,
		startedAt:   ob.clockNow(),
		quotes:      q.quotes,
		attachments: q.badges,
		parts:       q.parts,
		start:       len(s.history),
		running:     true,
		loader:      qaLoaderState{baseOffset: offset},
	}
	s.turns = append(s.turns, turn)
	s.list.FollowEnd = true
	s.list.ScrollToEnd()
	if err := ob.qaReady(); err != nil {
		turn.running, turn.err = false, err
		ob.saveOneBotConversation(spaceID, s)
		return
	}
	userMsg := formatOneBotUserMessage(q)
	s.history = append(s.history, userMsg)
	ob.runQATurn(spaceID, s, turn, settings, q.text, q.badges, q.writableRels, userMsg)
}

func (ob *qaState) runQATurn(spaceID string, s *qaSession, turn *qaTurn, settings agent.Settings, question string, badges []oneBotAttachmentBadge, writableRels []string, userMsg agent.Message) {
	sp := ob.qaSpaceByID(spaceID)
	scopeDoc := ob.activeScopeDoc(sp)
	var extraRels []string
	for _, b := range badges {
		if b.SpaceID == spaceID && b.RelPath != "" {
			extraRels = append(extraRels, b.RelPath)
		}
	}
	fs := ob.qaScopedSpace(spaceID, scopeDoc, extraRels)
	if fs == nil {
		turn.running, turn.err = false, errors.New(i18n.T("空间已不存在"))
		ob.saveOneBotConversation(spaceID, s)
		return
	}
	if s.id == "" {
		s.id = model.NewID()
		s.created = ob.clockNow()
	}
	settings.Session = "ses_" + s.id
	var provider agent.Provider = settings.NewProvider()
	if ob.provider != nil {
		provider = ob.provider(settings)
	}
	provider = assistantProviderFor(provider, turn.assistant)
	open := ""
	if scopeDoc != "" {
		open = scopeDoc
	} else if ob.host.activeDocument() != nil && ob.host.activeDocument().space.ID == spaceID && ob.host.activeDocument().loadErr == nil {
		open = ob.host.activeDocument().rel
	}
	name := sp.Name
	if scopeDoc != "" {
		name = vault.Title(path.Base(scopeDoc))
	}
	now := ob.host.clock()
	if s.source != "" && s.source != settings.Signature() {
		s.history = agent.NeutralHistory(s.history)
		if len(s.activeHistory) > 0 {
			s.activeHistory = agent.NeutralHistory(s.activeHistory)
		}
	}
	s.source = settings.Signature()
	ob.saveOneBotConversation(spaceID, s)
	var history []agent.Message
	if len(s.activeHistory) > 0 {
		history = make([]agent.Message, 0, len(s.activeHistory)+1)
		history = append(history, s.activeHistory...)
		history = append(history, userMsg)
	} else {
		history = append([]agent.Message(nil), s.history[s.contextStart:]...)
	}
	s.cancelSuggestion()
	s.cancelPendingQuestion()
	s.runID++
	runID := s.runID
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	deliver := func(f func()) { f() }
	if !ob.sync && ob.host.window() != nil {
		deliver = func(f func()) { windowUpdate(ob.host.window())(f) }
	}
	planOnly := turn.planOnly || ob.agentMode == "plan"
	var writableAll []string
	// An open whiteboard is edited through its own tools, never as JSON.
	var board *document
	activeDoc := ob.host.activeDocument()
	inScopeActive := activeDoc != nil && activeDoc.space.ID == spaceID && (scopeDoc == "" || activeDoc.rel == scopeDoc)
	if inScopeActive && activeDoc.board != nil && !activeDoc.ed.ReadOnly && activeDoc.loadErr == nil {
		board = activeDoc
	} else if !planOnly && inScopeActive && !activeDoc.ed.ReadOnly && !activeDoc.ed.Composing() {
		writableAll = append(writableAll, activeDoc.rel)
	} else if !planOnly && scopeDoc != "" {
		writableAll = append(writableAll, scopeDoc)
	}
	if !planOnly {
		writableAll = append(writableAll, writableRels...)
	}
	tooled := settings.Capabilities.Tools != agent.Unsupported
	var references []agent.Tool
	if tooled {
		references = ob.referenceTools(spaceID, !planOnly && !sp.IsExternal())
	}
	var editTask *oneBotTask
	if !planOnly {
		editTask = ob.captureOneBotEditableDocs(sp, writableAll)
		if editTask == nil && tooled {
			// With no editable current document, as on the home page or by a
			// whiteboard, the turn may still edit the Markdown documents of its
			// space, loaded when first used.
			editTask = &oneBotTask{Version: 1, ID: model.NewID(), SpaceID: sp.ID, Scope: "documents", Direct: ob.host.preferences().AI.Direct, Created: time.Now(), space: sp}
		}
	}
	if editTask != nil && turn.review {
		editTask.Direct = false
	}
	// A turn that may edit reaches every document of its space, even when
	// bound to one file: the bound file stays the focus of the prompt.
	wholeSpace := editTask != nil && tooled && scopeDoc != ""
	if wholeSpace {
		if all := ob.qaSpace(spaceID); all != nil {
			fs = all
		}
	}
	var imageTool *agent.Tool
	var held *document
	if inScopeActive {
		imageTool = ob.host.chatImageTool(activeDoc)
		if board != nil || imageTool != nil {
			held = activeDoc
		}
	}
	ob.holdOneBotDocument(held)
	run := func() {
		overview, _ := fs.Overview(6000)
		tools := agent.SpaceTools(fs)
		if settings.Capabilities.Tools == agent.Unsupported {
			tools = nil
			if open != "" {
				if text, err := fs.Read(open, 1, 200); err == nil {
					overview += "\nCurrent document excerpt (read-only):\n" + text
				}
			}
		} else {
			tools = append(tools, agent.WebTool())
			tools = append(tools, references...)
			tools = append(tools, ob.questionTool(ctx, s, runID, deliver))
			tools = append(tools, ob.todoTool(ctx, s, runID, deliver))
			tools = append(tools, ob.historySearchTool(spaceID, s.id))
		}
		system := agent.Prompt(agent.Context{Space: name, Overview: overview, Open: open, ScopedDoc: scopeDoc != "", SpaceAccess: wholeSpace, Now: now})
		if spaceInstructions := loadSpaceInstructions(sp); spaceInstructions != "" {
			system += "\n\nSpace instructions (.freefolio/instructions.md):\n" + spaceInstructions
		}
		if planOnly {
			system += "\nPlan-only mode is active: inspect documents and outline a clear, concrete step-by-step plan. Do NOT modify files, create files, delete files, or mutate the whiteboard."
		}
		if board != nil && settings.Capabilities.Tools != agent.Unsupported {
			bTools := ob.host.boardAgentTools(board, deliver)
			if planOnly {
				bTools = slices.DeleteFunc(bTools, func(t agent.Tool) bool { return t.Mutates })
			} else {
				system += "\n" + boardAgentSystem
			}
			tools = append(tools, bTools...)
		}
		if !planOnly && imageTool != nil && settings.Capabilities.Tools != agent.Unsupported {
			tools = append(tools, *imageTool)
		}
		if editTask != nil && settings.Capabilities.Tools == agent.Unsupported {
			system += "\n" + noToolEditSystem
		}
		var workspace *agent.EditWorkspace
		if editTask != nil && settings.Capabilities.Tools != agent.Unsupported {
			workspace, _ = agent.NewEditWorkspace(oneBotEditFiles(editTask), nil)
			if workspace != nil {
				workspace.Load = ob.oneBotWorkspaceLoader(editTask, deliver)
				workspace.Root = sp.Root
				if !sp.IsExternal() {
					// The whole space is the turn's: it may create, delete,
					// move and rename its files and folders, after review.
					// The other spaces are the turn's too, by full local path.
					editTask.SpaceWide = true
					workspace.Others = ob.otherSpaceRoots(sp.ID)
					workspace.Stat, workspace.List = oneBotSpaceStat(sp.Root, workspace.Others), oneBotSpaceList(sp.Root, workspace.Others)
				}
				system += "\n" + agent.EditSystem + "\nWritable paths: " + strings.Join(workspace.Paths(), ", ") + "\n" + agent.SpaceAccess(workspace.Stat != nil) + "\nUse offset/limit for read. The tool results describe review snapshots, not saved files."
				tools = workspace.Tools(tools)
			}
		}
		if len(references) > 0 {
			system += "\nThe user's other spaces are open to this conversation: use reference_space to browse and read them, including the full source of .db.md and other non-Markdown files; a full local path the user gives selects its space. Refer to their sources as plain space name, path and line numbers, not local citation links."
			if workspace != nil && len(workspace.Others) > 0 {
				system += " Their files and folders may change as this space's do: pass the full local path to the edit and file tools."
			}
		}
		toolOutputDir := ""
		if settings.Capabilities.Tools != agent.Unsupported {
			toolOutputDir = ob.oneBotToolOutputDir()
		}
		ag := &agent.Agent{
			Provider:        provider,
			System:          system,
			Tools:           tools,
			Retries:         2,
			EmptyRetries:    2,
			SelfHeal:        true,
			ContextWindow:   settings.Capabilities.Context,
			MaxOutputTokens: effectiveMaxOutput(settings),
			Compaction:      agent.CompactionConfig{Enabled: ob.host.preferences().AI.AutoCompact, ContextWindow: settings.Capabilities.Context, MaxOutputTokens: effectiveMaxOutput(settings)},
			EnablePruneTool: settings.Capabilities.Tools != agent.Unsupported,
			ToolOutputDir:   toolOutputDir,
			DrainSteering: func() []agent.Message {
				pending := s.drainSteering()
				if len(pending) == 0 {
					return nil
				}
				msgs := make([]agent.Message, 0, len(pending))
				for _, item := range pending {
					msgs = append(msgs, formatOneBotUserMessage(item))
				}
				return msgs
			},
		}
		if workspace != nil {
			ag.MaxSteps = agent.EditMaxSteps
		}
		steps := 0
		res, err := ag.RunSession(ctx, history, func(e agent.Event) {
			if e.Kind == agent.StepDone {
				steps++
			}
			deliver(func() {
				if ctx.Err() != nil || s.runID != runID {
					return
				}
				turn.apply(e)
				switch e.Kind {
				case agent.StepDone:
					if e.Usage.Input > 0 {
						s.contextTokens = e.Usage.Input
					}
					s.cachedTokens = e.Usage.CachedInput
					s.totalInput += e.Usage.Input
					s.totalOutput += e.Usage.Output
				case agent.Compacting:
					s.compacting = true
				case agent.Compacted:
					s.compacting = false
					if e.Context != nil {
						s.contextTokens = e.Context.TokensAfter
						s.cachedTokens = 0
						ob.archiveOneBotCompaction(s.id, e.Context.Archive)
					}
				case agent.ContextPruned:
					if e.Context != nil {
						s.contextTokens = e.Context.TokensAfter
					}
				}
			})
		})
		// Out of steps, the edits made so far stay a draft to review rather
		// than being discarded; they are never applied directly.
		partial := (err == nil || errors.Is(err, agent.ErrIncomplete)) && ctx.Err() == nil && workspace != nil && (len(workspace.Changes()) > 0 || len(workspace.Ops()) > 0) && steps >= ag.MaxSteps-1
		if partial {
			err = nil
		}
		deliver(func() {
			defer ob.releaseOneBotHold(held)
			if ctx.Err() != nil || s.runID != runID {
				return
			}
			cancel()
			s.cancelPendingQuestion()
			if res.LastContextTokens > 0 {
				s.contextTokens = res.LastContextTokens
			}
			ob.finishQAResult(s, turn, userMsg, res, err)
			if err == nil && !turn.stopped && ob.sessions[spaceID] == s && workspace != nil && (len(workspace.Changes()) > 0 || len(workspace.Ops()) > 0) && (turn.finishReason != "length" || partial) {
				candidate, e := ob.prepareOneBotFileCandidate(editTask, agent.FileDraft{Summary: turn.answer, Changes: workspace.Changes(), Ops: workspace.Ops()})
				if e != nil {
					turn.err = e
					ob.saveOneBotConversation(spaceID, s)
					return
				}
				editTask.Instruction = question
				editTask.Candidates = []*oneBotCandidate{candidate}
				turn.edit = editTask
				ob.keepOneBotTask(editTask)
				if partial {
					turn.contextNotice = i18n.T("已达到步数上限，修改可能不完整，请审阅后再应用")
				} else if editTask.Direct {
					if e := ob.applyOneBotCandidate(editTask, 0, -1); e != nil {
						// The answer is complete. Keep an apply failure on the
						// review card so resolving it also clears the error.
						editTask.Error = e.Error()
					}
				}
				ob.saveOneBotConversation(spaceID, s)
			}
			turn.editUnavailable = editTask != nil && settings.Capabilities.Tools == agent.Unsupported
			if err == nil && !turn.stopped && strings.TrimSpace(turn.answer) != "" {
				ob.maybeAutoRenameConversation(spaceID, s, settings)
			}
			// Drain any steering messages that arrived after the last agent step
			// so nothing submitted by the user is dropped when a turn finishes.
			if err == nil && !turn.stopped {
				if left := s.drainSteering(); len(left) > 0 {
					s.queued = append(left, s.queued...)
				}
				if len(s.queued) > 0 {
					ob.sendNextQueued(s)
				} else if strings.TrimSpace(turn.answer) != "" {
					ob.maybeGeneratePromptSuggestion(spaceID, s, settings)
				}
			}
		})
	}
	if ob.sync || ob.host.window() == nil {
		run()
		return
	}
	go run()
}

func (ob *qaState) sendNextQueued(s *qaSession) {
	if ob.sessions[s.spaceID] != s || len(s.queued) == 0 {
		return
	}
	next := s.queued[0]
	s.queued = s.queued[1:]
	ob.sendQuestion(s.spaceID, next)
}

// apply shows an event of the run.
func (t *qaTurn) apply(e agent.Event) {
	switch e.Kind {
	case agent.Retrying:
		t.retrying = true
		t.compacting = false
	case agent.Compacting:
		t.retrying = false
		t.compacting = true
	case agent.Compacted:
		t.compacting = false
		if e.Context != nil {
			fmtStr := i18n.T("已压缩上下文 · %s → %s tokens")
			if e.Context.Fallback {
				fmtStr = i18n.T("超出上下文上限，已自动压缩 · %s → %s tokens")
			}
			t.contextNotice = fmt.Sprintf(fmtStr, formatTokenCount(e.Context.TokensBefore), formatTokenCount(e.Context.TokensAfter))
		}
	case agent.ContextPruned:
		if e.Context != nil {
			t.contextNotice = fmt.Sprintf(i18n.T("已整理 %d 条历史结果 · %s → %s tokens"), e.Context.Pruned, formatTokenCount(e.Context.TokensBefore), formatTokenCount(e.Context.TokensAfter))
		}
	case agent.ReasoningDelta:
		t.retrying = false
		t.compacting = false
		t.thinking = true
		if t.thinkStartedAt.IsZero() {
			t.thinkStartedAt = time.Now()
		}
		if e.Text != "" && len(t.reasoning) < 64<<10 {
			t.reasoning += e.Text
		}
	case agent.TextDelta:
		t.retrying = false
		t.compacting = false
		if t.thinking && !t.thinkStartedAt.IsZero() {
			t.thinkDuration += time.Since(t.thinkStartedAt)
			t.thinkStartedAt = time.Time{}
		}
		t.thinking = false
		t.answer += e.Text
		if e.Text != "" && !t.stopped {
			t.revealing = true
		}
	case agent.StepDone:
		t.finishReason = e.FinishReason
		t.retrying = false
		t.compacting = false
		if t.thinking && !t.thinkStartedAt.IsZero() {
			t.thinkDuration += time.Since(t.thinkStartedAt)
			t.thinkStartedAt = time.Time{}
		}
		t.thinking = false
		if len(e.Message.Calls) > 0 {
			// What the model said before calling tools was thinking aloud,
			// not the answer; keep any text already produced before continuing.
			base := min(len(t.answer), t.continueBase)
			t.answer = t.answer[:base]
			t.revealing = false
			t.epoch++
			t.stream = qaStream{}
		}
	case agent.SteeringInjected:
		if txt := strings.TrimSpace(e.Text); txt != "" {
			t.steeredNotes = append(t.steeredNotes, txt)
			// Keep already-streamed answer visible above a separator if the
			// model continues after a mid-turn injection.
			if strings.TrimSpace(t.answer) != "" && !strings.HasSuffix(t.answer, "\n\n") {
				t.answer += "\n\n"
			}
			t.continueBase = len(t.answer)
			t.contextNotice = fmt.Sprintf(i18n.T("已中途插入 %d 条补充指令"), len(t.steeredNotes))
		}
	case agent.ToolStart:
		t.retrying = false
		t.compacting = false
		if t.thinking && !t.thinkStartedAt.IsZero() {
			t.thinkDuration += time.Since(t.thinkStartedAt)
			t.thinkStartedAt = time.Time{}
			t.thinking = false
		}
		t.steps = append(t.steps, &qaStep{call: e.Call, startedAt: time.Now()})
	case agent.ToolDone:
		for _, st := range t.steps {
			if st.call.ID == e.Call.ID && !st.done {
				st.done, st.failed, st.result = true, e.IsError, e.Result
				if !st.startedAt.IsZero() {
					st.duration = time.Since(st.startedAt)
				}
				break
			}
		}
	}
}

// finishQA ends a run: its messages join the conversation, closed with an
// answer even when it stopped, as a model must see every call answered.
func (ob *qaState) finishQA(s *qaSession, t *qaTurn, added []agent.Message, err error) {
	ob.finishQAResult(s, t, agent.Message{}, agent.RunResult{Added: added}, err)
}

func (ob *qaState) finishQAResult(s *qaSession, t *qaTurn, userMsg agent.Message, res agent.RunResult, err error) {
	if id, _, ok := strings.Cut(s.source, "|"); ok {
		ob.host.chatGPT().loadChatGPTSession(id, true)
	}
	s.cancel = nil
	s.compacting = false
	if t.thinking && !t.thinkStartedAt.IsZero() {
		t.thinkDuration += time.Since(t.thinkStartedAt)
		t.thinkStartedAt = time.Time{}
	}
	if !t.startedAt.IsZero() && t.duration == 0 {
		t.duration = max(0, ob.clockNow().Sub(t.startedAt))
	}
	t.running, t.thinking, t.retrying, t.compacting = false, false, false, false
	if res.FinishReason != "" && t.finishReason == "" {
		t.finishReason = res.FinishReason
	}
	if t.answer == "" && res.Partial.Text != "" {
		t.answer = res.Partial.Text
	}
	s.history = append(s.history, res.Added...)
	agent.RepairToolPairs(&s.history)
	if res.Replaced {
		s.activeHistory = res.History
		agent.RepairToolPairs(&s.activeHistory)
	} else if len(s.activeHistory) > 0 {
		if userMsg.Role == agent.User {
			s.activeHistory = append(s.activeHistory, userMsg)
		}
		s.activeHistory = append(s.activeHistory, res.Added...)
		agent.RepairToolPairs(&s.activeHistory)
	}
	if n := len(s.history); n == 0 || s.history[n-1].Role != agent.Assistant || len(s.history[n-1].Calls) > 0 {
		note := "[The answer was stopped by the user.]"
		if err != nil && !errors.Is(err, context.Canceled) {
			note = "[The answer failed: " + err.Error() + "]"
		}
		delta := t.answer
		if t.continueBase > 0 && t.continueBase <= len(t.answer) {
			delta = t.answer[t.continueBase:]
		}
		if delta != "" {
			note = delta + "\n\n" + note
		}
		closing := agent.Message{Role: agent.Assistant, Text: note}
		s.history = append(s.history, closing)
		if len(s.activeHistory) > 0 {
			s.activeHistory = append(s.activeHistory, closing)
		}
	}
	t.continueBase = 0
	switch {
	case errors.Is(err, context.Canceled):
		t.stopped = true
	case err != nil:
		t.err = err
	}
	ob.saveOneBotConversation(s.spaceID, s)
}

func (ob *qaState) oneBotToolOutputDir() string {
	if ob.host == nil || ob.host.appConfig().ConfigDir == "" {
		return ""
	}
	return filepath.Join(ob.host.appConfig().ConfigDir, "onebot", "tool-outputs")
}

// stopQA stops the active space's question.
func (ob *qaState) stopQA() {
	sp := ob.qaActiveSpace()
	if sp == nil {
		return
	}
	s := ob.qaSession(sp.ID)
	s.runID++
	s.cancelPendingQuestion()
	s.cancelSuggestion()
	s.drainSteering()
	if ob.pendingMidRun == nil || ob.pendingMidRun.spaceID == "" || ob.pendingMidRun.spaceID == s.spaceID {
		ob.pendingMidRun = nil
		ob.pendingMidRunOpen = false
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if len(s.turns) > 0 {
		t := s.turns[len(s.turns)-1]
		t.revealing = false
		t.stream.sync(t.answer, ob.host.clock())
		if t.running {
			// Close this turn before Send now or Continue starts a new run.
			var user agent.Message
			if n := len(s.history); n > 0 && s.history[n-1].Role == agent.User {
				user = s.history[n-1]
			}
			ob.finishQAResult(s, t, user, agent.RunResult{}, context.Canceled)
			return
		}
		ob.saveOneBotConversation(sp.ID, s)
	}
}

// retryQA asks any turn again, truncating downstream turns cleanly.
func (ob *qaState) retryQA(spaceID string, t *qaTurn) {
	s := ob.qaSession(spaceID)
	idx := slices.Index(s.turns, t)
	if s.running() || t == nil || idx < 0 {
		return
	}
	if ob.editingTurn != nil && slices.Index(s.turns[:idx], ob.editingTurn) < 0 {
		ob.cancelEditQATurn()
	}
	if s.preview.turn != nil || s.preview.pendingTurn != nil {
		s.preview = qaPreviewState{}
	}
	s.turns = s.turns[:idx]
	s.history = s.history[:min(max(t.start, 0), len(s.history))]
	s.activeHistory = nil
	recomputeContextStart(s)
	s.refreshEstimatedTokens()
	ob.askWithAttachments(spaceID, t.question, t.quotes, t.parts, t.attachments, writableRelsForTurn(spaceID, t))
}

func writableRelsForTurn(spaceID string, t *qaTurn) []string {
	var writableRels []string
	for _, b := range t.attachments {
		if b.SpaceID == spaceID && b.RelPath != "" && isEditableSpaceDoc(b.RelPath, false) {
			writableRels = append(writableRels, b.RelPath)
		}
	}
	return writableRels
}

func recomputeContextStart(s *qaSession) {
	if s == nil {
		return
	}
	for i := len(s.turns) - 1; i >= 0; i-- {
		if !s.turns[i].contextBreakAfter {
			continue
		}
		if i+1 < len(s.turns) {
			s.contextStart = min(max(s.turns[i+1].start, 0), len(s.history))
		} else {
			s.contextStart = len(s.history)
		}
		return
	}
	s.contextStart = 0
}

func activeContextTurns(s *qaSession) int {
	if s == nil || len(s.turns) == 0 {
		return 0
	}
	for i := len(s.turns) - 1; i >= 0; i-- {
		if s.turns[i].contextBreakAfter {
			return len(s.turns) - 1 - i
		}
	}
	return len(s.turns)
}

// clearOneBotContext drops prior turns from future model context while preserving
// the visible conversation above an inline divider.
func (ob *qaState) clearOneBotContext(spaceID string) {
	s := ob.qaSession(spaceID)
	if s == nil || s.running() || len(s.turns) == 0 {
		return
	}
	last := s.turns[len(s.turns)-1]
	if !last.contextBreakAfter {
		last.prevContextStart = min(max(s.contextStart, 0), len(s.history))
		last.prevActiveHistory = slices.Clone(s.activeHistory)
		last.contextBreakAfter = true
	}
	s.contextStart = len(s.history)
	s.activeHistory = nil
	s.contextTokens = 0
	s.cachedTokens = 0
	ob.cancelEditQATurn()
	ob.editMode = false
	ob.editTask = nil
	ob.editFollow = false
	ob.focusInput = true
	s.list.ScrollToEnd()
	ob.saveOneBotConversation(spaceID, s)
}

func (ob *qaState) undoOneBotContextBreak(spaceID string, turn *qaTurn) {
	s := ob.qaSession(spaceID)
	if s == nil || s.running() || len(s.turns) == 0 || turn == nil || s.turns[len(s.turns)-1] != turn || !turn.contextBreakAfter {
		return
	}
	turn.contextBreakAfter = false
	s.contextStart = min(max(turn.prevContextStart, 0), len(s.history))
	s.activeHistory = slices.Clone(turn.prevActiveHistory)
	s.refreshEstimatedTokens()
	ob.saveOneBotConversation(spaceID, s)
}

// stripInterruptNote cleans the synthetic interruption marker appended by
// finishQAResult so the model can continue directly from partial output.
func stripInterruptNote(msgs []agent.Message) {
	if len(msgs) == 0 {
		return
	}
	last := &msgs[len(msgs)-1]
	if last.Role != agent.Assistant || len(last.Calls) > 0 {
		return
	}
	text := last.Text
	for _, marker := range []string{"\n\n[The answer was stopped by the user.]", "\n\n[The answer failed: "} {
		if idx := strings.LastIndex(text, marker); idx >= 0 {
			last.Text = text[:idx]
			return
		}
	}
	if text == "[The answer was stopped by the user.]" || strings.HasPrefix(text, "[The answer failed: ") {
		last.Text = "[Interrupted before final answer.]"
	}
}

// canContinueQATurn reports whether turn already produced partial output or
// tool steps that can be continued in place instead of restarting from scratch.
func canContinueQATurn(turn *qaTurn) bool {
	return turn != nil && (turn.answer != "" || len(turn.steps) > 0 || turn.reasoning != "")
}

func (ob *qaState) continueQA(spaceID string, turn *qaTurn) {
	s := ob.qaSession(spaceID)
	if s == nil || s.running() || len(s.turns) == 0 || s.turns[len(s.turns)-1] != turn {
		return
	}
	if !canContinueQATurn(turn) {
		ob.retryQA(spaceID, turn)
		return
	}
	ob.ensureDefaultModelFallback()
	if err := ob.qaReady(); err != nil {
		turn.err = err
		ob.saveOneBotConversation(spaceID, s)
		return
	}
	settings := ob.qaSettings()
	if cur := ob.host.preferences().AI.Current(); cur != nil && cur.Model != "" {
		s.modelRef = &prefs.AIModelRef{Connection: cur.ID, Model: cur.Model}
	}
	turn.stopped = false
	turn.err = nil
	turn.finishReason = ""
	turn.running = true
	turn.revealing = false
	turn.model = settings.Model
	turn.continueBase = len(turn.answer)
	turn.stream.sync(turn.answer, ob.host.clock())
	s.list.FollowEnd = true
	s.list.ScrollToEnd()

	stripInterruptNote(s.history)
	stripInterruptNote(s.activeHistory)
	prompt := "请从上次中断处继续完成回答，不要重复已完成的步骤。"
	if turn.answer != "" {
		prompt = "请紧接你刚才已经输出的内容继续，不要重复已经输出的部分。"
	}
	userMsg := agent.Message{Role: agent.User, Text: prompt}
	s.history = append(s.history, userMsg)
	ob.runQATurn(spaceID, s, turn, settings, turn.question, turn.attachments, writableRelsForTurn(spaceID, turn), userMsg)
}

func (ob *qaState) beginEditQATurn(turn *qaTurn) {
	if turn == nil {
		return
	}
	ob.editingTurn = turn
	ob.editingText = turn.question
	ob.focusEditTurn = true
}

func (ob *qaState) cancelEditQATurn() {
	ob.editingTurn = nil
	ob.editingText = ""
	ob.focusEditTurn = false
}

func (ob *qaState) submitEditQATurn(spaceID string) {
	turn := ob.editingTurn
	text := strings.TrimSpace(ob.editingText)
	s := ob.qaSession(spaceID)
	idx := slices.Index(s.turns, turn)
	if turn == nil || idx < 0 || s.running() || (text == "" && len(turn.attachments) == 0 && len(turn.quotes) == 0) {
		return
	}
	ob.cancelEditQATurn()
	s.preview = qaPreviewState{}
	s.turns = s.turns[:idx]
	s.history = s.history[:min(max(turn.start, 0), len(s.history))]
	s.activeHistory = nil
	recomputeContextStart(s)
	s.refreshEstimatedTokens()
	ob.askWithAttachments(spaceID, text, turn.quotes, turn.parts, turn.attachments, writableRelsForTurn(spaceID, turn))
}

func (ob *qaState) forkOneBotFromTurn(spaceID string, target *qaTurn) {
	s := ob.qaSession(spaceID)
	idx := slices.Index(s.turns, target)
	if s.running() || target == nil || idx < 0 {
		return
	}
	ob.saveOneBotConversation(spaceID, s)
	histEnd := len(s.history)
	if idx+1 < len(s.turns) {
		histEnd = min(max(s.turns[idx+1].start, 0), len(s.history))
	}
	turns := make([]*qaTurn, idx+1)
	for i := 0; i <= idx; i++ {
		src := s.turns[i]
		cp := &qaTurn{
			planOnly:          src.planOnly,
			review:            src.review,
			assistant:         src.assistant,
			edit:              src.edit,
			model:             src.model,
			finishReason:      src.finishReason,
			question:          src.question,
			quotes:            append([]oneBotQuote(nil), src.quotes...),
			attachments:       append([]oneBotAttachmentBadge(nil), src.attachments...),
			parts:             append([]agent.ContentPart(nil), src.parts...),
			start:             min(max(src.start, 0), histEnd),
			contextBreakAfter: src.contextBreakAfter,
			prevContextStart:  src.prevContextStart,
			contextNotice:     src.contextNotice,
			answer:            src.answer,
			stopped:           src.stopped,
			err:               src.err,
			expanded:          src.expanded,
			userToggled:       src.userToggled,
			sourcesOpen:       src.sourcesOpen,
		}
		if len(src.steps) > 0 {
			cp.steps = make([]*qaStep, len(src.steps))
			for j, st := range src.steps {
				stepCopy := *st
				cp.steps[j] = &stepCopy
			}
		}
		cp.stream.sync(cp.answer, ob.clockNow())
		turns[i] = cp
	}
	fork := &qaSession{
		assistantID: s.assistantID,
		spaceID:     spaceID,
		source:      s.source,
		history:     sanitizeOneBotHistoryMessages(s.history[:histEnd]),
		turns:       turns,
		list:        ui.ListState{FollowEnd: true, FollowAnimation: &ui.Smooth},
	}
	recomputeContextStart(fork)
	fork.refreshEstimatedTokens()
	ob.sessions[spaceID] = fork
	ob.cancelEditQATurn()
	ob.editTask = nil
	ob.editMode = false
	ob.editFollow = false
	ob.historyOpen = false
	ob.focusInput = true
	ob.saveOneBotConversation(spaceID, fork)
	fork.list.ScrollToEnd()
	ob.host.notify("%s", i18n.T("已从此轮新建分支对话"))
}

func (ob *qaState) deleteQATurnFrom(spaceID string, target *qaTurn) {
	s := ob.qaSession(spaceID)
	idx := slices.Index(s.turns, target)
	if s.running() || target == nil || idx < 0 {
		return
	}
	ob.cancelEditQATurn()
	s.preview = qaPreviewState{}
	if idx == 0 {
		ob.sessions[spaceID] = &qaSession{spaceID: spaceID, list: ui.ListState{FollowEnd: true, FollowAnimation: &ui.Smooth}}
		ob.focusInput = true
		return
	}
	s.turns = s.turns[:idx]
	s.history = s.history[:min(max(target.start, 0), len(s.history))]
	s.activeHistory = nil
	recomputeContextStart(s)
	s.refreshEstimatedTokens()
	ob.saveOneBotConversation(spaceID, s)
}

const qaCopiedDuration = 1800 * time.Millisecond

func (ob *qaState) copyQAText(c *ui.Context, key, text string) {
	if text == "" {
		return
	}
	c.WriteClipboard(text)
	ob.copiedKey = key
	ob.copiedUntil = c.Now().Add(qaCopiedDuration)
	c.After(qaCopiedDuration)
}

func (ob *qaState) isQACopied(c *ui.Context, key string) bool {
	if key == "" || ob.copiedKey != key {
		return false
	}
	rem := ob.copiedUntil.Sub(c.Now())
	if rem <= 0 {
		ob.copiedKey = ""
		return false
	}
	c.After(rem)
	return true
}

func (ob *qaState) canInsertQAToDoc() bool {
	return ob.host.activeDocument() != nil && ob.host.activeDocument().loadErr == nil && ob.host.activeDocument().board == nil && !ob.host.activeDocument().source && ob.host.activeDocument().ed != nil && !ob.host.activeDocument().ed.ReadOnly
}

func (ob *qaState) insertQATurnToDoc(c *ui.Context, key string, turn *qaTurn) {
	if turn == nil || !ob.canInsertQAToDoc() {
		return
	}
	cleaned := qaCleanCopyMarkdown(turn.answer)
	if cleaned == "" {
		return
	}
	if ob.host.activeDocument().ed.InsertMarkdown(cleaned) {
		ob.copiedKey = key
		ob.copiedUntil = c.Now().Add(qaCopiedDuration)
		c.After(qaCopiedDuration)
	}
}

var qaCiteStripRe = regexp.MustCompile(`\s*\[[^\[\]\n]+#L\d+(?:-\d+)?\](?:\s*,\s*\[[^\[\]\n]+#L\d+(?:-\d+)?\])*`)

// qaCleanCopyMarkdown removes inline citation anchors while keeping Markdown formatting intact.
func qaCleanCopyMarkdown(answer string) string {
	lines := strings.Split(strings.ReplaceAll(answer, "\r\n", "\n"), "\n")
	inFence := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		line = qaCiteStripRe.ReplaceAllString(line, "")
		lines[i] = strings.TrimRight(line, " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// qaPlainCopyText strips citation anchors and common Markdown tokens for plain-text copy.
func qaPlainCopyText(answer string) string {
	md := qaCleanCopyMarkdown(answer)
	lines := strings.Split(md, "\n")
	for i, line := range lines {
		line = oneBotMdMarkRe.ReplaceAllString(line, "")
		lines[i] = strings.TrimSpace(line)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func exportOneBotConversationMarkdown(s *qaSession) string {
	if s == nil || len(s.turns) == 0 {
		return ""
	}
	var out strings.Builder
	for i, turn := range s.turns {
		if i > 0 {
			out.WriteString("\n\n---\n\n")
		}
		q := strings.TrimSpace(turn.question)
		if q == "" && len(turn.attachments) > 0 {
			names := make([]string, len(turn.attachments))
			for j, b := range turn.attachments {
				names[j] = b.Name
			}
			q = strings.Join(names, ", ")
		}
		if q != "" {
			out.WriteString("### ")
			out.WriteString(q)
		}
		ans := qaCleanCopyMarkdown(turn.answer)
		if ans == "" && turn.edit != nil && turn.edit.Selected >= 0 && turn.edit.Selected < len(turn.edit.Candidates) {
			ans = qaCleanCopyMarkdown(turn.edit.Candidates[turn.edit.Selected].Text)
		}
		if ans != "" {
			if q != "" {
				out.WriteString("\n\n")
			}
			out.WriteString(ans)
		}
	}
	return strings.TrimSpace(out.String())
}

// clearQA starts a new conversation in the active space.
func (ob *qaState) clearQA() {
	sp := ob.qaActiveSpace()
	if sp == nil {
		return
	}
	s := ob.qaSession(sp.ID)
	s.runID++
	s.cancelPendingQuestion()
	s.cancelSuggestion()
	s.drainSteering()
	if ob.pendingMidRun == nil || ob.pendingMidRun.spaceID == "" || ob.pendingMidRun.spaceID == s.spaceID {
		ob.pendingMidRun = nil
		ob.pendingMidRunOpen = false
	}
	if s.cancel != nil {
		s.cancel()
	}
	if len(s.turns) > 0 && s.turns[len(s.turns)-1].running {
		s.turns[len(s.turns)-1].running = false
		s.turns[len(s.turns)-1].stopped = true
	}
	if len(s.turns) > 0 {
		ob.saveOneBotConversation(sp.ID, s)
	}
	ob.sessions[sp.ID] = &qaSession{spaceID: sp.ID, list: ui.ListState{FollowEnd: true, FollowAnimation: &ui.Smooth}}
	ob.useDefaultModel()
	ob.historyOpen = false
	ob.historyConfirmClear = false
	ob.cancelInlineRenameConversation()
	ob.focusInput = true
	ob.copiedKey = ""
	ob.cancelEditQATurn()
	if ob.editTask != nil && (ob.editTask.Running || ob.editTask.Applying) {
		ob.stopOneBotEdit()
	}
	ob.editTask = nil
	ob.editMode = false
	ob.editFollow = false
	ob.attachments = nil
	ob.quotes = nil
	ob.syncScopeOnOpen()
}

// openCitation opens the cited document of the space at the cited block.
func (ob *qaState) openCitation(spaceID string, c agent.Citation) {
	fs := ob.spaces[spaceID]
	if fs == nil {
		fs = ob.qaSpace(spaceID)
	}
	if fs == nil || !ob.host.openAnywhere(spaceID, c.Path) || ob.host.activeDocument() == nil || ob.host.activeDocument().loadErr != nil {
		ob.host.notify("找不到引用的文档：%s", c.Path)
		return
	}
	if ob.host.activeDocument().source {
		ob.host.activeDocument().toggleMode()
	}
	page, err := fs.Page(c.Path)
	if err != nil {
		return
	}
	at, ok := page.Locate(c.From)
	if !ok {
		return
	}
	if ob.host.activeDocument().isPDF() {
		// A PDF's parts are its pages, "page:N" (pdfQAPage).
		if n, err := strconv.Atoi(strings.TrimPrefix(at.Block, "page:")); err == nil && n >= 1 {
			ob.host.activeDocument().pdf.GoToPage(n-1, false)
		}
		ob.host.activeDocument().pdf.RequestFocus = true
		return
	}
	if ob.host.activeDocument().board != nil {
		ob.host.activeDocument().board.RevealElement(at.Block)
		return
	}
	if ob.host.activeDocument().isMDZ() {
		if pagePath, ok := strings.CutPrefix(at.Block, "mdz:"); ok {
			ob.host.activeDocument().mdz.openPage(pagePath, true, "")
		}
		ob.host.activeDocument().mdz.requestFocus = true
		return
	}
	if ob.host.activeDocument().isDatabase() {
		if key, ok := strings.CutPrefix(at.Block, "rec:"); ok {
			if rec := findDatabaseRecordByKey(ob.host.activeDocument().dbView.Store, c.Path, key); rec != nil {
				ob.host.openRecordPeek(ob.host.activeDocument(), ob.host.activeDocument().dbView.Store, ob.host.activeDocument().space, rec, dbview.OpenSidePeek)
			}
		}
		return
	}
	blocks := ob.host.activeDocument().ed.Doc.Blocks
	if at.Block == "__frontmatter__" && len(blocks) > 0 {
		ob.host.activeDocument().ed.RevealBlock(blocks[0].ID)
		return
	}
	id := ""
	for _, b := range blocks {
		if at.Block != "" && b.ID == at.Block {
			id = b.ID
		}
	}
	if id == "" && at.Index < len(blocks) {
		// A Markdown file's blocks get new IDs each time it is read; its
		// order is the same.
		id = blocks[at.Index].ID
	}
	if id != "" {
		ob.host.activeDocument().ed.RevealBlock(id)
	}
}

func findDatabaseRecordByKey(store *database.Store, dbRel, recKey string) *database.Record {
	if store == nil || strings.TrimSpace(recKey) == "" {
		return nil
	}
	key := strings.TrimSpace(recKey)
	if u, err := url.PathUnescape(key); err == nil {
		key = u
	}
	if rec := store.Record(key); rec != nil {
		return rec
	}
	clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(key, `\`, "/")), "./")
	if rec := store.RecordByPath(clean); rec != nil {
		return rec
	}
	if dir := path.Dir(dbRel); dir != "" && dir != "." {
		joined := path.Clean(path.Join(dir, clean))
		if rec := store.RecordByPath(joined); rec != nil {
			return rec
		}
	}
	return nil
}

// qaStepMeta breaks a tool call into structured UI parts for the timeline.
type qaStepMeta struct {
	verb    string
	active  string
	subject string
	scope   string
	docPath string
	nodeID  string
	from    int
	to      int
}

func stepMeta(call agent.ToolCall) qaStepMeta {
	var args struct {
		Space   string   `json:"space"`
		Query   string   `json:"query"`
		Pattern string   `json:"pattern"`
		Path    string   `json:"path"`
		URL     string   `json:"url"`
		ID      string   `json:"id"`
		From    string   `json:"from"`
		To      string   `json:"to"`
		Role    string   `json:"role"`
		Title   string   `json:"title"`
		Scope   string   `json:"scope"`
		Layout  string   `json:"layout"`
		IDs     []string `json:"ids"`
		Start   int      `json:"start_line"`
		End     int      `json:"end_line"`
		Offset  int      `json:"offset"`
		Limit   int      `json:"limit"`
	}
	_ = json.Unmarshal([]byte(call.Args), &args)
	switch call.Name {
	case "board_read":
		sub := i18n.T("全部元素")
		if args.Scope == "selection" {
			sub = i18n.T("选中元素")
		}
		return qaStepMeta{verb: i18n.T("查看白板"), active: i18n.T("正在查看白板"), subject: sub}
	case "board_add_card":
		return qaStepMeta{verb: i18n.T("添加卡片"), active: i18n.T("正在添加卡片"), subject: args.Title}
	case "board_set_text":
		return qaStepMeta{verb: i18n.T("更新文字"), active: i18n.T("正在更新文字"), subject: args.ID, nodeID: args.ID}
	case "board_connect":
		sub := ""
		if args.From != "" && args.To != "" {
			sub = args.From + " → " + args.To
		}
		return qaStepMeta{verb: i18n.T("连接节点"), active: i18n.T("正在连接节点"), subject: sub, nodeID: args.To}
	case "board_add_ai_node":
		sub := args.Title
		if sub == "" {
			sub = args.Role
		}
		return qaStepMeta{verb: i18n.T("创建 AI 节点"), active: i18n.T("正在创建 AI 节点"), subject: sub}
	case "board_run_ai":
		sub := i18n.T("全部节点")
		if len(args.IDs) == 1 {
			sub = args.IDs[0]
		} else if len(args.IDs) > 1 {
			sub = fmt.Sprintf(i18n.T("%d 个节点"), len(args.IDs))
		}
		nid := ""
		if len(args.IDs) > 0 {
			nid = args.IDs[0]
		}
		return qaStepMeta{verb: i18n.T("运行 AI 节点"), active: i18n.T("正在运行 AI 节点"), subject: sub, nodeID: nid}
	case "board_arrange":
		return qaStepMeta{verb: i18n.T("排列元素"), active: i18n.T("正在排列元素"), subject: args.Layout}
	case "board_delete":
		return qaStepMeta{verb: i18n.T("删除元素"), active: i18n.T("正在删除元素"), subject: fmt.Sprintf(i18n.T("%d 项"), len(args.IDs))}
	case agent.ToolReference:
		return qaStepMeta{verb: i18n.T("跨空间读取"), active: i18n.T("正在跨空间读取"), subject: args.Space, scope: args.Path}
	case agent.ToolPruneContext:
		return qaStepMeta{verb: i18n.T("整理上下文"), active: i18n.T("正在整理上下文")}
	case agent.ToolReadOutput:
		scope := ""
		if args.Query != "" {
			scope = "“" + args.Query + "”"
		}
		return qaStepMeta{verb: i18n.T("读取完整输出"), active: i18n.T("正在读取完整输出"), subject: args.ID, scope: scope}
	case agent.ToolQuestion:
		sub := ""
		var qArgs struct {
			Questions []struct {
				Header string `json:"header"`
			} `json:"questions"`
		}
		if json.Unmarshal([]byte(call.Args), &qArgs) == nil && len(qArgs.Questions) > 0 {
			sub = strings.TrimSpace(qArgs.Questions[0].Header)
		}
		return qaStepMeta{verb: i18n.T("向你确认"), active: i18n.T("等待你的确认"), subject: sub}
	case agent.ToolTodoWrite:
		return qaStepMeta{verb: i18n.T("更新任务进度"), active: i18n.T("正在更新任务进度")}
	case agent.ToolSearchHistory:
		sub := ""
		if args.Query != "" {
			sub = "“" + args.Query + "”"
		}
		return qaStepMeta{verb: i18n.T("检索历史对话"), active: i18n.T("正在检索历史对话"), subject: sub}
	case agent.ToolWebFetch:
		return qaStepMeta{verb: i18n.T("读取网页"), active: i18n.T("正在读取网页"), subject: args.URL}
	case agent.ToolSearch:
		return qaStepMeta{
			verb:    i18n.T("检索"),
			active:  i18n.T("正在检索"),
			subject: "“" + args.Query + "”",
			scope:   cleanScopeLabel(args.Path),
		}
	case agent.ToolGrep:
		return qaStepMeta{
			verb:    i18n.T("搜索"),
			active:  i18n.T("正在搜索"),
			subject: "“" + args.Pattern + "”",
			scope:   cleanScopeLabel(args.Path),
		}
	case agent.ToolRead:
		if args.Offset > 0 {
			args.Start = args.Offset
			if args.Limit > 0 {
				args.End = args.Offset + args.Limit - 1
			}
		}
		title := vault.Title(args.Path)
		scope := ""
		from := max(args.Start, 1)
		to := from
		if args.Start > 0 || args.End > 0 {
			if args.End > 0 {
				to = max(args.End, from)
				scope = humanLines(from, to)
			} else {
				scope = fmt.Sprintf(i18n.T("第 %d 行起"), from)
			}
		} else if dir := docFolderBreadcrumb(args.Path); dir != "" {
			scope = dir
		}
		return qaStepMeta{
			verb:    i18n.T("阅读"),
			active:  i18n.T("正在阅读"),
			subject: title,
			scope:   scope,
			docPath: args.Path,
			from:    from,
			to:      to,
		}
	case "edit", "write", "patch":
		return qaStepMeta{verb: i18n.T("修改"), active: i18n.T("正在准备修改"), subject: vault.Title(args.Path), docPath: args.Path}
	case agent.ToolGlob:
		sub := args.Pattern
		if sub == "" {
			sub = i18n.T("全部文档")
		}
		return qaStepMeta{
			verb:    i18n.T("浏览"),
			active:  i18n.T("正在浏览"),
			subject: sub,
		}
	case agent.ToolOutline:
		return qaStepMeta{
			verb:    i18n.T("目录"),
			active:  i18n.T("正在查看目录"),
			subject: vault.Title(args.Path),
			scope:   docFolderBreadcrumb(args.Path),
			docPath: args.Path,
			from:    1,
			to:      1,
		}
	case agent.ToolLinks:
		return qaStepMeta{
			verb:    i18n.T("双链"),
			active:  i18n.T("正在追踪链接"),
			subject: vault.Title(args.Path),
			scope:   docFolderBreadcrumb(args.Path),
			docPath: args.Path,
			from:    1,
			to:      1,
		}
	}
	return qaStepMeta{verb: call.Name, active: call.Name, subject: call.Args}
}

func cleanScopeLabel(p string) string {
	p = strings.Trim(strings.TrimSpace(p), "/")
	if p == "" || p == "." {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(p), ".md") || strings.HasSuffix(strings.ToLower(p), ".arcmd") {
		return vault.Title(p)
	}
	return strings.ReplaceAll(p, "/", " / ")
}

func docFolderBreadcrumb(rel string) string {
	dir := path.Dir(strings.Trim(rel, "/"))
	if dir == "" || dir == "." || dir == "/" {
		return ""
	}
	return strings.ReplaceAll(dir, "/", " / ")
}

func humanLines(from, to int) string {
	from = max(from, 1)
	if to > from {
		return fmt.Sprintf(i18n.T("第 %d–%d 行"), from, to)
	}
	return fmt.Sprintf(i18n.T("第 %d 行"), from)
}

var (
	countRe      = regexp.MustCompile(`^(\d+) (relevant passages|matches|documents)`)
	searchHeadRe = regexp.MustCompile(`^\[\d+\] ([^\(\n]+) \((.+), L(\d+)(?:-(\d+))?\)$`)
	grepHitRe    = regexp.MustCompile(`^([^:\n]+):(\d+):(.*)$`)
	linkOutRe    = regexp.MustCompile(`^\s*\[\[([^\]]+)\]\] → (.+)$`)
	linkInRe     = regexp.MustCompile(`^\s*([^:\n]+):(\d+):(.*)$`)
)

// stepResult is a short account of a call's result.
func stepResult(st *qaStep) string {
	switch {
	case !st.done:
		return ""
	case st.failed:
		return i18n.T("失败")
	case strings.HasPrefix(st.result, "No matches"),
		strings.HasPrefix(st.result, "No documents"),
		strings.HasPrefix(st.result, "No relevant passages"):
		return i18n.T("无结果")
	}
	if m := countRe.FindStringSubmatch(st.result); m != nil {
		switch m[2] {
		case "relevant passages":
			return fmt.Sprintf(i18n.T("召回 %s 段"), m[1])
		case "matches":
			return fmt.Sprintf(i18n.T("找到 %s 处"), m[1])
		default:
			return fmt.Sprintf(i18n.T("%s 篇"), m[1])
		}
	}
	switch st.call.Name {
	case agent.ToolRead:
		lines := strings.Count(st.result, "→")
		if lines > 0 {
			return fmt.Sprintf(i18n.T("已读 %d 行"), lines)
		}
	case agent.ToolOutline:
		if strings.Contains(st.result, "(no headings)") {
			return i18n.T("无标题")
		}
		n := max(0, strings.Count(strings.TrimSpace(st.result), "\n"))
		if n > 0 {
			return fmt.Sprintf(i18n.T("%d 节"), n)
		}
	}
	return ""
}

// ensureHits parses up to 5 clickable preview items for search/grep/glob/links steps.
func (st *qaStep) ensureHits() []qaStepHit {
	if !st.done || st.failed {
		return nil
	}
	if st.hitsParsed {
		return st.hits
	}
	st.hitsParsed = true
	lines := strings.Split(st.result, "\n")
	const maxPreview = 5

	switch st.call.Name {
	case agent.ToolSearch:
		for i := 0; i < len(lines) && len(st.hits) < maxPreview; i++ {
			m := searchHeadRe.FindStringSubmatch(lines[i])
			if m == nil {
				continue
			}
			from, _ := strconv.Atoi(m[3])
			to := from
			if m[4] != "" {
				to, _ = strconv.Atoi(m[4])
			}
			snippet := ""
			for j := i + 1; j < len(lines) && j <= i+5; j++ {
				if _, after, ok := strings.Cut(lines[j], "→"); ok {
					t := cleanPreviewSnippet(after)
					if t != "" {
						snippet = t
						break
					}
				} else {
					break
				}
			}
			st.hits = append(st.hits, qaStepHit{
				path: strings.TrimSpace(m[1]),
				line: max(from, 1),
				head: m[2],
				loc:  humanLines(from, to),
				text: snippet,
			})
		}
	case agent.ToolGrep:
		for _, l := range lines[min(1, len(lines)):] {
			if len(st.hits) >= maxPreview {
				break
			}
			if l == "--" || strings.HasPrefix(l, "(") || strings.HasPrefix(l, "Could not read") {
				continue
			}
			m := grepHitRe.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			ln, _ := strconv.Atoi(m[2])
			p := strings.TrimSpace(m[1])
			st.hits = append(st.hits, qaStepHit{
				path: p,
				line: max(ln, 1),
				head: vault.Title(p),
				loc:  humanLines(ln, ln),
				text: cleanPreviewSnippet(m[3]),
			})
		}
	case agent.ToolGlob:
		for _, l := range lines[min(1, len(lines)):] {
			if len(st.hits) >= maxPreview {
				break
			}
			parts := strings.Split(l, "\t")
			if len(parts) < 3 {
				continue
			}
			p := strings.TrimSpace(parts[0])
			title := strings.TrimSpace(parts[1])
			if title == "" {
				title = vault.Title(p)
			}
			cnt := strings.TrimSuffix(strings.TrimSpace(parts[2]), " lines")
			loc := ""
			if cnt != "" {
				loc = fmt.Sprintf(i18n.T("%s 行"), cnt)
			}
			st.hits = append(st.hits, qaStepHit{
				path: p,
				line: 1,
				head: title,
				loc:  loc,
				text: docFolderBreadcrumb(p),
			})
		}
	case agent.ToolLinks:
		for _, l := range lines {
			if len(st.hits) >= maxPreview {
				break
			}
			if m := linkOutRe.FindStringSubmatch(l); m != nil {
				p := strings.TrimSpace(m[2])
				st.hits = append(st.hits, qaStepHit{
					path: p,
					line: 1,
					head: vault.Title(p),
					loc:  i18n.T("引用文档"),
				})
				continue
			}
			if m := linkInRe.FindStringSubmatch(l); m != nil && strings.HasSuffix(strings.ToLower(strings.TrimSpace(m[1])), ".md") {
				p := strings.TrimSpace(m[1])
				ln, _ := strconv.Atoi(m[2])
				st.hits = append(st.hits, qaStepHit{
					path: p,
					line: max(ln, 1),
					head: vault.Title(p),
					loc:  humanLines(ln, ln),
					text: cleanPreviewSnippet(m[3]),
				})
			}
		}
	}
	return st.hits
}

func cleanPreviewSnippet(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "#> ")
	for _, pfx := range []string{"- [ ] ", "- [x] ", "- [X] ", "- ", "* "} {
		if strings.HasPrefix(s, pfx) {
			s = strings.TrimSpace(s[len(pfx):])
			break
		}
	}
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "`", "")
	return strings.TrimSpace(s)
}

// qaErrorText says what went wrong with a question in the user's words,
// the service's own message after it.
func qaErrorText(err error) string {
	var auth *chatgpt.Error
	if errors.As(err, &auth) {
		return chatGPTErrorText(err)
	}
	var api *agent.APIError
	switch {
	case errors.As(err, &api):
		if api.Protocol == agent.ChatGPT || strings.HasPrefix(api.Code, "subscription_sharing_") || strings.HasPrefix(api.Code, "chatpass_") {
			text := i18n.T("ChatGPT 套餐请求未获准，请检查账号权限或稍后重试")
			switch api.Code {
			case "subscription_sharing_usage_limit_exceeded":
				text = i18n.T("已达到 ChatGPT 套餐或此应用的用量限制；请打开「管理用量」查看")
			case "subscription_sharing_user_not_eligible":
				text = i18n.T("此 ChatGPT 账号或工作区暂不支持套餐使用；请检查账号资格")
			case "subscription_sharing_usage_unavailable", "subscription_sharing_user_unavailable":
				text = i18n.T("ChatGPT 用量服务暂时不可用；连接已保留，请稍后重试")
			case "subscription_sharing_unsupported_capability":
				text = i18n.T("ChatGPT 套餐暂不支持此次请求的模型、附件或工具")
			}
			if api.RequestID != "" {
				text += "\n" + i18n.T("请求编号：") + api.RequestID
			}
			if api.Code != "" {
				text += "\n" + api.Code
			}
			if api.Param != "" {
				text += " (" + api.Param + ")"
			}
			return text
		}
		head := fmt.Sprintf(i18n.T("模型服务出错（%d）"), api.Status)
		switch {
		case api.Status == 401 || api.Status == 403:
			head = fmt.Sprintf(i18n.T("API Key 无效或没有权限（%d）"), api.Status)
		case api.Status == 404:
			head = i18n.T("找不到这个模型或服务地址（404）")
		case api.Status == 429:
			head = i18n.T("请求太频繁或额度已用完（429）")
		}
		if api.Message != "" {
			head += "：" + api.Message
		}
		return head
	case errors.Is(err, agent.ErrStreamCut):
		return i18n.T("回答中途断开了，可继续生成或重试")
	case errors.Is(err, agent.ErrStreamIdle):
		return i18n.T("模型已有 10 分钟未返回新内容，请检查网络或稍后重试")
	case errors.Is(err, agent.ErrEmptyReply):
		return i18n.T("模型未返回回答或工具调用")
	case agent.IsContextOverflow(err):
		return i18n.T("对话内容超出当前模型上下文上限，请压缩或清除上下文后重试")
	case strings.HasPrefix(err.Error(), "cannot reach the model service"):
		return i18n.T("无法连接模型服务，请检查网络与服务地址")
	}
	return errText(err)
}

// qaActiveSpace is the space OneBot works in: the file browser's opened
// files while it is shown, the active space otherwise.
func (ob *qaState) qaActiveSpace() *space.Space {
	if ob.host.fileLocations() != nil {
		return ob.host.fileLocations()
	}
	return ob.host.spaces().ActiveSpace()
}

// qaSpaceByID finds a space OneBot refers to, the file browser's included.
func (ob *qaState) qaSpaceByID(id string) *space.Space {
	if ob.host.fileLocations() != nil && id == ob.host.fileLocations().ID {
		return ob.host.fileLocations()
	}
	return ob.host.spaces().Get(id)
}
