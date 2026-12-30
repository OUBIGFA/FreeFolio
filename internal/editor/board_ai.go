package editor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"image"
	"image/png"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// The whiteboard's AI workflow is a node graph on the Excalidraw scene:
// nodes are rectangles with customData, edited in place on their cards;
// typed slots and links follow LiteGraph, ComfyUI's graph core (see
// board_ai_graph.go), and are drawn apart from the board's own lines. Any
// shape, note, picture or frame on the board can feed a node. The node bar
// and per-node result history follow Vibe-Workflow (MIT); no code of it is
// used.

// BoardAI is what the host lends the board to run AI nodes. A nil BoardAI
// hides the AI tools.
type BoardAI struct {
	Open3D            func(rel string)
	Save3D            func(rel string)
	SaveModelScript   func(name, script string)
	ImportModelScript func(string, func(string, error))
	// Import3D picks an external 3D model file and adds an AI3DInput node.
	Import3D func(whiteboard.Point)
	// Replace3D picks an external 3D model file for an existing AI3DInput node.
	Replace3D   func(nodeID string)
	NativeSpecs func() localresource.ComfyInputSpecs
	// OpenImage opens an isolated viewer or annotation window for a node image.
	OpenImage func(nodeID string, edit bool)
	// OpenHistoryImage views a specific result without changing downstream input.
	OpenHistoryImage func(nodeID string, index int)
	// ReplaceImage picks a new picture for an editable image-input node.
	ReplaceImage       func(nodeID string)
	SaveImage          func(rel string)
	PickReferenceAudio func(nodeID string)
	// Voices lists the voice library for speech nodes that clone a voice,
	// newest first; nil hides the library.
	Voices func() []BoardVoice
	// UseVoice copies a library voice into the board's attachments and makes
	// it the node's reference audio.
	UseVoice func(nodeID, voiceID string)
	// SaveVoice adds the node's reference audio to the library under name;
	// done reports the outcome on the main thread.
	SaveVoice func(nodeID, name string, done func(error))
	// PreviewVoice plays a library voice in the system's player.
	PreviewVoice func(voiceID string)
	// DeleteVoice moves a library voice's recording to the system's trash.
	DeleteVoice func(voiceID string)
	CopySVG     func(rel string, done func(string, error))
	// Models are the models that can run a node of the role.
	Models func(role whiteboard.AIRole) []BoardAIModel
	// Unavailable explains why a model-backed sidebar node cannot be inserted.
	Unavailable func(role whiteboard.AIRole) string
	// Presets exposes ready-configured local nodes, including missing resources.
	Presets func() []BoardAIPreset
	// Default is the model a new node of the role starts with.
	Default func(role whiteboard.AIRole) BoardAIModel
	// Remember records the model last chosen for the role.
	Remember func(role whiteboard.AIRole, m BoardAIModel)
	// Prepare returns the runner for one run, on the main thread, where the
	// host may read its settings and credentials.
	Prepare func() (*BoardAIRunner, error)
	// ReadFile reads a result file by its path relative to the board. It
	// runs off the main thread.
	ReadFile func(rel string) ([]byte, error)
	// OpenFile shows a result file with the system's application.
	OpenFile func(rel string)
	// OpenVideo plays a result video on the board.
	OpenVideo func(rel string) (*ui.VideoPlayer, error)
	// ImportCanvas asks for a JSON Canvas file and hands its bytes back on
	// the main thread.
	ImportCanvas func(func([]byte, error))
	// LoadRunHistory loads persisted non-expired completed run records for this
	// board from app configuration storage.
	LoadRunHistory func() []BoardAIRunRecord
	// SaveRunHistory persists completed run records for this board to app
	// configuration storage.
	SaveRunHistory func([]BoardAIRunRecord)
}

// BoardAIModel is a model of a connection.
type BoardAIModel struct {
	TextControls                            []agent.NodeParameter
	Connection, ConnectionName, Model, Name string
	// Local identifies a host-managed local model connection, such as Ollama.
	Local         bool
	Category      string
	LoRAStrength  *float64
	Instruction   string
	NeedsDownload bool
	Unavailable   string
	Description   string
	BaseModel     string
	Image         agent.ImageControls
	// DefaultSize and DefaultAspectRatio declare the provider/model's
	// text-to-image defaults when no input image is connected. Empty values
	// fall back to universal defaults (Image.Tiers[0] or 1024x1024, and 1:1).
	DefaultSize        string
	DefaultAspectRatio string
}

// BoardAIPreset configures a node without persisting a separate graph format.
type BoardAIPreset struct {
	Role  whiteboard.AIRole
	Model BoardAIModel
}

func (m BoardAIModel) label() string {
	source := i18n.T("供应商模型")
	switch m.Connection {
	case "local", "local-ncnn", "local-moss", "local-remesh", "comfyui-3d", "comfyui-svg", "comfyui", "comfyui-rmbg3", "comfyui-sa2va", "comfyui-seedvr2", "comfyui-zimage", "comfyui-qwen-image", "comfyui-ming", "comfyui-layers":
		source = i18n.T("本地模型")
	}
	if m.Local {
		source = i18n.T("本地模型")
	}
	name := m.Name
	if name == "" {
		name = m.Model
	}
	if m.NeedsDownload {
		name += " · " + i18n.T("未下载")
	}
	if !m.NeedsDownload && m.Unavailable != "" {
		name += " · " + m.Unavailable
	}
	if m.ConnectionName == "" {
		return source + " · " + name
	}
	return source + " · " + m.ConnectionName + " · " + name
}

// BoardAIRunner runs a node's model calls. Its functions run off the main
// thread and must not touch the board.
type BoardAIRunner struct {
	Text  func(ctx context.Context, job BoardAIJob) (string, error)
	Media func(ctx context.Context, job BoardAIJob, progress func(string)) ([]BoardAIMedia, error)
	Note  func(name string) (string, error)
}

// BoardAIJob is one node's request: its settings, the composed prompt and
// its pictures.
type BoardAIJob struct {
	OnEvent      func(agent.Event)
	Checkpoint3D func(model3d.Task)
	Checkpoint   func(whiteboard.AICheckpoint)
	Resume       bool
	NodeID       string
	Node         whiteboard.AINode
	Prompt       string
	Images       []BoardAIImage
	Views        map[string]BoardAIImage
	Audio        []byte
	Model3D      *BoardAIModel3D
	Mask         *BoardAIImage
	ModelFlow    *whiteboard.AIModelConfig
}

// BoardAIModel3D is a 3D model input: an upstream node's file name and bytes.
type BoardAIModel3D struct {
	Name string
	Data []byte
}

// BoardAIImage is a picture input.
type BoardAIImage struct {
	Label string
	Data  []byte
	MIME  string
}

// BoardAIMedia is a generated file the host saved: its output entry and
// its bytes, which downstream nodes of the same run read.
type BoardAIMedia struct {
	Output      whiteboard.AIOutput
	Data        []byte
	ModelScript string
	BobReport   string
}

// boardAIRun is a node's state during a run. It is never saved.
type boardAIRun struct {
	status, stream, progress string
	err                      error
	startedAt, endedAt       time.Time
}

type boardAINodeCache struct {
	version, nonce int64
	node           *whiteboard.AINode
	layout         *aiCardLayout
}

type boardAINodeBuffer struct {
	version, nonce int64
	text           string
}

type boardAIState struct {
	bar, barFocus bool
	staleOpen     bool
	barTab        int // 0: add node catalog, 1: active canvas node list (OpenTV NodeListDrawer)
	query         string
	listQuery     string
	runs          map[string]*boardAIRun
	// batches are the runs in progress by their sequence number, each with
	// its own nodes, so nodes of different runs, as image nodes of several
	// providers, run at once; batchOf is the run each queued or running
	// node belongs to.
	batches      map[int]*boardAIBatch
	batchOf      map[string]int
	nodes        map[string]boardAINodeCache
	media        map[string]*boardBitmap
	mediaErr     map[string]error
	mediaPending map[string]bool
	mediaWanted  map[string]int
	history      map[string]*aiImageHistory
	compares     map[string]*aiCompareState
	compareDiffs map[string]*aiCompareDiffCache
	views3D      map[string]*board3DViewState
	view3DSeq    uint64
	videos       map[string]*ui.VideoPlayer
	texts        map[string]boardAICardText
	// edit is the node the properties panel edits; before is the scene
	// before its first change, so a typing session is one undo step.
	edit, extraErr string
	before         *whiteboard.Scene
	// drag is the link being dragged, link the selected link, and picker
	// the node menu a link dropped on empty canvas opens.
	drag   *aiDrag
	link   *aiLinkRef
	picker *aiPicker
	// panel shows the selected node's full settings beside the board.
	panel                 bool
	settingsView          int
	parameterPage         int
	nativeText            map[string]*string
	settingsAnchor        ui.Element
	settingsPopup         floatingPopupState
	barPopup              floatingPopupState
	errorOpen             bool
	errorFocus            bool
	errorNodeID           string
	errorTitle, errorText string
	errorPopup            floatingPopupState
	runSeq                int
	runTrace              *boardAIRunTrace
	runTraces             []*boardAIRunTrace
	runSelectedSeq        int
	runHistoryLoaded      bool
	runDrawerOpen         bool
	runDrawerTab          int
	runDrawerSelected     string
	runPillDismissed      bool
	// linkedOut marks elements whose output is linked, for the frame
	// being painted.
	linkedOut     map[string]bool
	linkScene     *whiteboard.Scene
	linkSignature uint64
	links         []aiLink
	// buf holds the panel's text fields while a node is edited; bufs holds
	// per-node inline text buffers for direct canvas editing.
	buf              aiEditBuffers
	bufs             map[string]*boardAINodeBuffer
	inlineFocused    string
	focusInstruction bool
	hoverTextArea    bool
	// fieldHeights are the settings text fields' heights the user dragged,
	// by key, and promptSizes the sizes of the text node editors opened
	// over zoomed-out cards, by node, for the session; gripping is the node
	// whose text grip the pointer holds.
	fieldHeights map[string]float32
	promptSizes  map[string]ui.Point
	gripping     string
	// voice is the voice-library row the speech settings have picked, and
	// voiceName the name typed to save the node's reference audio.
	voice, voiceName, voiceErr string
}

// BoardVoice is a voice-library entry as the board lists it.
type BoardVoice struct {
	ID, Name string
	Seconds  float64
}

type boardAICardText struct {
	text   string
	width  float32
	font   ui.Font
	layout *ui.TextLayout
}

// aiRoleNames are the roles' names in the interface.
var aiRoleNames = map[whiteboard.AIRole]string{
	whiteboard.AI3D:           "3D 生成",
	whiteboard.AIBob3D:        "Bob 3D 建模",
	whiteboard.AIThree3D:      "Three.js 建模",
	whiteboard.AISculta3D:     "Sculta 参数化建模",
	whiteboard.AI3DInput:      "3D 模型",
	whiteboard.AISVG:          "图片转 SVG",
	whiteboard.AIPrompt:       "文字节点",
	whiteboard.AIImageInput:   "图片输入",
	whiteboard.AIText:         "文本生成",
	whiteboard.AIPromptRefine: "提示词优化",
	whiteboard.AIImage:        "图像生成",
	whiteboard.AIOutpaint:     "图片扩图",
	whiteboard.AIReframe:      "修改比例",
	whiteboard.AICrop:         "图片裁剪",
	whiteboard.AIResize:       "调整尺寸",
	whiteboard.AIAdjust:       "调色滤镜",
	whiteboard.AIComposite:    "拼图合成",
	whiteboard.AIEnhance:      "图片增强",
	whiteboard.AILayers:       "图层拆分",
	whiteboard.AIModel:        "加载底模",
	whiteboard.AILoRA:         "加载 LoRA",
	whiteboard.AIVideo:        "视频生成",
	whiteboard.AIAudio:        "音频生成",
	whiteboard.AIConcat:       "提示词拼接",
	whiteboard.AINote:         "笔记引用",
	whiteboard.AICutout:       "本地抠图",
	whiteboard.AIUpscale:      "图片放大",
	whiteboard.AICompare:      "图片对比",
	whiteboard.AIRetopo:       "四边面重拓扑",
}

func aiNodeRoleName(n *whiteboard.AINode) string {
	if n == nil {
		return ""
	}
	return aiRoleNames[n.Role]
}

// aiTextPresets are the text node's common instructions.
var aiTextPresets = []struct{ label, instruction string }{
	{"总结", "用简洁的要点总结输入内容，保留关键事实"},
	{"扩写", "在不改变原意的前提下扩写输入内容，补充细节和例子"},
	{"润色", "润色输入内容，使表达清楚、通顺，保持原意和语气"},
	{"翻译为英文", "把输入内容翻译成自然、准确的英文"},
	{"翻译为中文", "把输入内容翻译成自然、准确的简体中文"},
	{"结构化改写", "把输入内容改写为有标题和条目的结构化文本"},
	{"生成绘图提示词", "根据输入内容写一段用于图像生成的英文提示词：主体、构图、风格、光线、色彩，只输出提示词"},
}

func (b *Board) aiState() *boardAIState {
	s := &b.ai
	if s.runs == nil {
		s.runs = map[string]*boardAIRun{}
		s.nodes = map[string]boardAINodeCache{}
		s.media = map[string]*boardBitmap{}
		s.mediaErr = map[string]error{}
		s.mediaPending = map[string]bool{}
		s.videos = map[string]*ui.VideoPlayer{}
		s.texts = map[string]boardAICardText{}
		s.bufs = map[string]*boardAINodeBuffer{}
		s.linkedOut = map[string]bool{}
	}
	if s.bufs == nil {
		s.bufs = map[string]*boardAINodeBuffer{}
	}
	return s
}

// aiNode is an element's node, parsed once per element revision: the card
// is painted every frame.
func (b *Board) aiNode(e *whiteboard.Element) *whiteboard.AINode {
	if e == nil || (e.Kind != whiteboard.KindRectangle && e.Kind != whiteboard.KindImage) || len(e.CustomData) == 0 {
		return nil
	}
	s := b.aiState()
	version, nonce := e.ShapeRevision()
	if c, ok := s.nodes[e.ID]; ok && c.version == version && c.nonce == nonce {
		return c.node
	}
	n := whiteboard.AINodeOf(e)
	s.nodes[e.ID] = boardAINodeCache{version: version, nonce: nonce, node: n}
	return n
}

// boardAIBatch is one run of nodes: how to stop it and its record.
type boardAIBatch struct {
	cancel context.CancelFunc
	trace  *boardAIRunTrace
}

// AIRunning reports whether a run is in progress.
func (b *Board) AIRunning() bool { return len(b.ai.batches) > 0 }

// AIRunSeq counts the runs started, so a caller can tell whether RunAI
// started one.
func (b *Board) AIRunSeq() int { return b.ai.runSeq }

// AIRunInProgress reports whether the run numbered seq is in progress.
func (b *Board) AIRunInProgress(seq int) bool {
	_, ok := b.ai.batches[seq]
	return ok
}

// AINodeRunning reports whether the node id is queued or running.
func (b *Board) AINodeRunning(id string) bool {
	_, ok := b.ai.batchOf[id]
	return ok
}

// StopAI cancels every run in progress.
func (b *Board) StopAI() {
	for _, batch := range b.ai.batches {
		batch.cancel()
		batch.trace.finishAll(true)
	}
}

// StopAINode cancels the run the node id belongs to.
func (b *Board) StopAINode(id string) {
	if seq, ok := b.ai.batchOf[id]; ok {
		b.StopAIRun(seq)
	}
}

// StopAIRun cancels only the run identified by seq, leaving other concurrent runs active.
func (b *Board) StopAIRun(seq int) {
	if batch := b.ai.batches[seq]; batch != nil {
		batch.cancel()
		batch.trace.finishAll(true)
	}
}

func (b *Board) focusAINode(id string) {
	e := b.Scene.ElementByID(id)
	if e == nil || e.IsDeleted {
		return
	}
	b.selectIDs([]string{id})
	if b.lastRect.W > 0 && b.lastRect.H > 0 {
		cx, cy := e.X+e.W/2, e.Y+e.H/2
		b.PanX = float64(b.lastRect.W)/2 - cx*b.Zoom
		b.PanY = float64(b.lastRect.H)/2 - cy*b.Zoom
	}
	b.RequestFocus = true
}

// aiUseAsReference creates a downstream AIImage node wired to sourceID's image
// output in a single undo step.
func (b *Board) aiUseAsReference(sourceID string, o BoardOptions) string {
	if b.ReadOnly {
		return ""
	}
	src := b.Scene.ElementByID(sourceID)
	if src == nil || src.IsDeleted {
		return ""
	}
	var createdID string
	b.edit(o, func() {
		w, h := whiteboard.AINodeSize(whiteboard.AIImage)
		center := whiteboard.Point{src.X + src.W + 120 + w/2, src.Y + h/2}
		dst := b.newAINode(whiteboard.AIImage, center, o)
		b.err = b.connectAI(src, dst, true)
		b.selectIDs([]string{dst.ID})
		b.ai.focusInstruction = true
		createdID = dst.ID
	})
	return createdID
}

// updateAINode changes a node as one undoable edit.
func (b *Board) updateAINode(o BoardOptions, id string, fn func(*whiteboard.AINode)) {
	e := b.Scene.ElementByID(id)
	n := b.aiNode(e)
	if n == nil {
		return
	}
	next := *n
	next.Outputs = slices.Clone(n.Outputs)
	// Cached nodes must remain immutable: undo can restore their revision and
	// reuse them without reparsing. Scalar model controls edit a detached map.
	next.Params.Native = maps.Clone(n.Params.Native)
	beforeHash := whiteboard.AIHash(n, nil)
	beforeCurrent := n.Current
	b.edit(o, func() {
		fn(&next)
		growAIImageGallery(e, &next)
		b.err = whiteboard.SetAINode(e, &next)
		if whiteboard.AIHash(&next, nil) != beforeHash || next.Current != beforeCurrent {
			b.Scene.MarkAIDownstreamStale([]string{id}, false, "上游节点已修改")
		}
	})
}

// Insert3DNode adds an external 3D model node centered at at as one undo step.
func (b *Board) Insert3DNode(rel, mime, summary, title string, at whiteboard.Point, o BoardOptions) string {
	if b.ReadOnly || rel == "" {
		return ""
	}
	var id string
	b.edit(o, func() {
		e := whiteboard.NewAINode(whiteboard.AI3DInput, at[0], at[1])
		n := whiteboard.AINodeOf(e)
		if title != "" {
			n.Title = title
		}
		n.AddOutputs([]whiteboard.AIOutput{{Kind: "3d", Path: rel, MIME: mime, Text: summary}})
		_ = whiteboard.SetAINode(e, n)
		e.X, e.Y = at[0]-e.W/2, at[1]-e.H/2
		b.Scene.Elements = append(b.Scene.Elements, e)
		b.selectIDs([]string{e.ID})
		id = e.ID
	})
	return id
}

// Replace3DNode swaps the external 3D asset held by an editable AI3DInput node
// without breaking downstream links.
func (b *Board) Replace3DNode(id, rel, mime, summary, title string, o BoardOptions) error {
	e := b.Scene.ElementByID(id)
	if e == nil || e.IsDeleted || e.Locked || b.ReadOnly || b.AIRunning() {
		return errors.New(i18n.T("当前节点不可修改"))
	}
	n := b.aiNode(e)
	if n == nil || n.Role != whiteboard.AI3DInput {
		return errors.New(i18n.T("当前节点不是 3D 模型节点"))
	}
	oldPath := ""
	if out := n.Output(); out != nil {
		oldPath = out.Path
	}
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		if title != "" {
			n.Title = title
		}
		n.Outputs = nil
		n.Current = 0
		n.Error = ""
		n.AddOutputs([]whiteboard.AIOutput{{Kind: "3d", Path: rel, MIME: mime, Text: summary}})
	})
	if oldPath != "" && oldPath != rel {
		s := b.aiState()
		delete(s.media, oldPath)
		delete(s.mediaErr, oldPath)
	}
	b.dropAI3DView(id)
	return nil
}

func (b *Board) AddAINode(role whiteboard.AIRole, at whiteboard.Point, o BoardOptions) string {
	if b.ReadOnly {
		return ""
	}
	var id string
	b.edit(o, func() {
		id = b.newAINode(role, at, o).ID
		b.selectIDs([]string{id})
	})
	return id
}

// newAINode appends a node of the role centered at a scene point, with the
// role's remembered model, inside the caller's edit.
func (b *Board) newAINode(role whiteboard.AIRole, at whiteboard.Point, o BoardOptions) *whiteboard.Element {
	w, h := whiteboard.AINodeSize(role)
	e := whiteboard.NewAINode(role, at[0]-w/2, at[1]-h/2)
	n := whiteboard.AINodeOf(e)
	var model BoardAIModel
	if o.AI != nil && o.AI.Default != nil && (role == whiteboard.AI3D || role == whiteboard.AIBob3D || role == whiteboard.AIThree3D || role == whiteboard.AISculta3D || role == whiteboard.AISVG || role == whiteboard.AIText || role == whiteboard.AIPromptRefine || role == whiteboard.AIImage || role == whiteboard.AIOutpaint || role == whiteboard.AIReframe || role == whiteboard.AIEnhance || role == whiteboard.AILayers || role == whiteboard.AIModel || role == whiteboard.AILoRA || role == whiteboard.AIVideo || role == whiteboard.AIAudio || role == whiteboard.AICutout || role == whiteboard.AIUpscale || role == whiteboard.AIRetopo) {
		model = o.AI.Default(role)
		n.Connection, n.Model = model.Connection, model.Model
		n.Params.LoRAStrength = model.LoRAStrength
		n.Instruction = model.Instruction
	}
	if role == whiteboard.AIImage {
		n.Params.AspectRatio, n.Params.Size = "", ""
	}
	if role == whiteboard.AIOutpaint {
		n.Params.OutpaintDirection = "all"
		n.Params.OutpaintRatio = 25
	}
	if role == whiteboard.AIReframe {
		n.Params.AspectRatio = "16:9"
		n.Params.ReframeMode = "ai"
	}
	if role == whiteboard.AIResize {
		n.Params.Size = "1024"
		n.Params.ResizeMode = "long-edge"
	}
	if role == whiteboard.AIComposite {
		n.Params.CompositeLayout = "horizontal"
		n.Params.CompositeGap = 8
	}
	if role == whiteboard.AIPromptRefine {
		n.Params.RefineMode = "image-prompt"
	}
	if role == whiteboard.AIImage || role == whiteboard.AIOutpaint || role == whiteboard.AIReframe || role == whiteboard.AIEnhance || role == whiteboard.AILayers || role == whiteboard.AIVideo {
		n.Params.Count = 1
	}
	if role == whiteboard.AIUpscale {
		n.Params.Scale = 4
	}
	e.H = max(e.H, aiMinHeight(n))
	// Center the final card size, including any extra room for its controls.
	e.Y = at[1] - e.H/2
	_ = whiteboard.SetAINode(e, n)
	b.Scene.Elements = append(b.Scene.Elements, e)
	return e
}

// selectedImagesForNodes keeps conversion available only for editable,
// ordinary pictures. Reusing their IDs preserves existing reference links.
func (b *Board) selectedImagesForNodes() []*whiteboard.Element {
	if b.ReadOnly {
		return nil
	}
	var images []*whiteboard.Element
	for _, id := range b.SelectedIDs() {
		e := b.Scene.ElementByID(id)
		if e != nil && !e.Locked && e.Kind == whiteboard.KindImage && b.aiNode(e) == nil {
			images = append(images, e)
		}
	}
	return images
}

// convertImagesToNodes adds picture outputs in one undo step without copying,
// deleting or rewriting the images. Node cards keep their original centers.
func (b *Board) convertImagesToNodes(o BoardOptions) {
	images := b.selectedImagesForNodes()
	if len(images) == 0 {
		return
	}
	b.edit(o, func() {
		for _, e := range images {
			b.makeImageNode(e)
		}
	})
}

// viewCenter is the scene point at the canvas's middle.
func (b *Board) viewCenter() whiteboard.Point {
	return b.scenePoint(b.lastRect.W/2, b.lastRect.H/2)
}

// aiSelectionInputs are the selected elements a new node reads: whole
// shapes and frames, without labels, lines or elements inside a selected
// frame.
func (b *Board) aiSelectionInputs() []*whiteboard.Element {
	ids := b.SelectedIDs()
	frames := map[string]bool{}
	for _, id := range ids {
		if e := b.Scene.ElementByID(id); e != nil && e.IsFrame() {
			frames[id] = true
		}
	}
	var out []*whiteboard.Element
	for _, id := range ids {
		e := b.Scene.ElementByID(id)
		if e == nil || e.IsLinear() || e.Kind == whiteboard.KindFreedraw || e.Kind == whiteboard.KindText && e.ContainerID != "" || frames[e.FrameID] {
			continue
		}
		out = append(out, e)
	}
	return out
}

// AIFromSelection makes a node at the viewport center, fed by each
// selected element, as "框选即组合" asks: select, then choose what to make.
func (b *Board) AIFromSelection(role whiteboard.AIRole, o BoardOptions) string {
	return b.aiFromSelectionAt(role, b.viewCenter(), o)
}

func (b *Board) aiFromSelectionAt(role whiteboard.AIRole, at whiteboard.Point, o BoardOptions) string {
	inputs := b.aiSelectionInputs()
	if len(inputs) == 0 || b.ReadOnly {
		return ""
	}
	id := b.AddAINode(role, at, o)
	node := b.Scene.ElementByID(id)
	if node == nil {
		return ""
	}
	b.edit(o, func() {
		for _, e := range inputs {
			if err := b.connectAI(e, node, true); err != nil {
				b.err = err
			}
		}
	})
	return id
}

// aiTemplates insert small ready-made flows.
var aiTemplates = []struct {
	key, label string
	steps      []struct {
		role        whiteboard.AIRole
		text, instr string
	}
}{
	{"brainstorm", "头脑风暴", []struct {
		role        whiteboard.AIRole
		text, instr string
	}{{"", "主题：", ""}, {whiteboard.AIText, "", "围绕主题提出 10 个方向不同的想法，每条一句，附一句理由"}}},
	{"storyboard", "分镜拆解", []struct {
		role        whiteboard.AIRole
		text, instr string
	}{{"", "故事梗概：", ""}, {whiteboard.AIText, "", "把故事拆成 4 个镜头；每个镜头写一段英文画面描述，包括景别、主体、动作、光线，只输出第 1 个镜头"}, {whiteboard.AIImage, "", "Cinematic storyboard frame, consistent characters."}}},
	{"redesign", "设计改稿", []struct {
		role        whiteboard.AIRole
		text, instr string
	}{{"frame", "", ""}, {whiteboard.AIImage, "", "按画框中的红圈、箭头和便签修改图片，保留其余部分，并去掉标注本身"}}},
	{"prompt-image", "提示词增强生图", []struct {
		role        whiteboard.AIRole
		text, instr string
	}{{"", "想画的内容：", ""}, {whiteboard.AIText, "", aiTextPresets[6].instruction}, {whiteboard.AIImage, "", ""}}},
	{"outpaint-flow", "图片扩图流程", []struct {
		role        whiteboard.AIRole
		text, instr string
	}{{whiteboard.AIOutpaint, "", ""}, {whiteboard.AICompare, "", ""}}},
	{"reframe-upscale", "改比例并放大", []struct {
		role        whiteboard.AIRole
		text, instr string
	}{{whiteboard.AIReframe, "", ""}, {whiteboard.AIUpscale, "", ""}}},
	{"prompt-refine-image", "提示词优化出图", []struct {
		role        whiteboard.AIRole
		text, instr string
	}{{whiteboard.AIPrompt, "", ""}, {whiteboard.AIPromptRefine, "", ""}, {whiteboard.AIImage, "", ""}}},
	{"3d-retopo", "3D 生成并重拓扑", []struct {
		role        whiteboard.AIRole
		text, instr string
	}{{whiteboard.AI3D, "", ""}, {whiteboard.AIRetopo, "", ""}}},
	{"bob-retopo", "Bob 建模并重拓扑", []struct {
		role        whiteboard.AIRole
		text, instr string
	}{{whiteboard.AIBob3D, "", ""}, {whiteboard.AIRetopo, "", ""}}},
	{"three-retopo", "Three.js 建模并重拓扑", []struct {
		role        whiteboard.AIRole
		text, instr string
	}{{whiteboard.AIThree3D, "", ""}, {whiteboard.AIRetopo, "", ""}}},
}

// insertAITemplate lays a template's steps left to right, each connected to
// the next, as one undo step.
func (b *Board) insertAITemplate(key string, at whiteboard.Point, o BoardOptions) {
	if b.ReadOnly {
		return
	}
	for _, t := range aiTemplates {
		if t.key != key {
			continue
		}
		b.History.Begin(b.Scene)
		width := float64(0)
		for _, step := range t.steps {
			switch step.role {
			case "":
				width += 300
			case "frame":
				width += 420
			default:
				w, _ := whiteboard.AINodeSize(step.role)
				width += w + 120
			}
		}
		if len(t.steps) > 0 {
			last := t.steps[len(t.steps)-1]
			if last.role == "" || last.role == "frame" {
				width -= 80
			} else {
				width -= 120
			}
		}
		x := at[0] - width/2
		var prev *whiteboard.Element
		var last string
		for _, step := range t.steps {
			var e *whiteboard.Element
			switch step.role {
			case "":
				e = whiteboard.NewElement(whiteboard.KindNote, x, at[1]-100, 220, 160)
				text := b.newElement(whiteboard.KindText, whiteboard.Point{x, at[1] - 100}, 0, 0)
				text.Text, text.OriginalText = i18n.T(step.text), i18n.T(step.text)
				b.Scene.Elements = append(b.Scene.Elements, e, text)
				b.err = b.Scene.BindText(text.ID, e.ID, boardMeasure)
				x += 300
			case "frame":
				e = whiteboard.NewElement(whiteboard.KindFrame, x, at[1]-160, 340, 320)
				e.Name = i18n.T("标注区：放入底图并圈画")
				b.Scene.Elements = append([]*whiteboard.Element{e}, b.Scene.Elements...)
				x += 420
			default:
				w, _ := whiteboard.AINodeSize(step.role)
				e = b.newAINode(step.role, whiteboard.Point{x + w/2, at[1]}, o)
				n := whiteboard.AINodeOf(e)
				n.Instruction = i18n.T(step.instr)
				_ = whiteboard.SetAINode(e, n)
				x += w + 120
				last = e.ID
			}
			if prev != nil {
				if err := b.connectAI(prev, e, true); err != nil {
					b.err = err
				}
			}
			prev = e
		}
		if last != "" {
			b.selectIDs([]string{last})
		}
		if b.History.Commit(b.Scene) {
			b.changed(o)
		}
	}
}

// RunAI runs nodes: the given ones (every node when ids is empty), with
// their upstream nodes when upstream is set. Unchanged nodes reuse their
// result unless force is set. Results are written as undoable edits as
// each node finishes.
func (b *Board) RunAI(ids []string, upstream, force bool, o BoardOptions) {
	b.runAI(ids, upstream, force, false, o)
}

// ResumeAI continues an interrupted node from its saved AICheckpoint instead
// of restarting from scratch.
func (b *Board) ResumeAI(id string, o BoardOptions) {
	if id == "" {
		return
	}
	b.runAI([]string{id}, false, true, true, o)
}

// ClearAICheckpoint discards a node's interrupted progress so the next run
// starts fresh.
func (b *Board) ClearAICheckpoint(id string, o BoardOptions) {
	if id == "" || b.ReadOnly || b.AINodeRunning(id) {
		return
	}
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		n.Checkpoint = nil
	})
}

func (b *Board) runAI(ids []string, upstream, force, resume bool, o BoardOptions) {
	if s := b.aiState(); !s.settingsPopup.pinned {
		s.panel = false
	}
	if b.ReadOnly || o.AI == nil || o.AI.Prepare == nil {
		return
	}
	b.flushAIEdit()
	order, deps, err := b.Scene.AIPlan(ids, upstream)
	if err != nil {
		b.err = errors.New(i18n.T("AI 节点之间存在循环连线，无法确定运行顺序"))
		return
	}
	if len(order) == 0 {
		return
	}
	// Other nodes may run meanwhile; a node runs in one run at a time.
	for _, id := range order {
		if b.AINodeRunning(id) {
			b.err = errors.New(i18n.T("所选节点或其上游节点正在运行，请等待完成或先停止"))
			return
		}
	}
	runner, err := o.AI.Prepare()
	if err != nil {
		b.err = err
		return
	}
	s := b.aiState()
	b.ensureRunHistoryLoaded(o)
	s.pruneExpiredRunTraces(time.Now())
	s.runSeq++
	seq := s.runSeq
	trace := newBoardAIRunTrace(b.Scene, seq, order, ids, upstream)
	s.addRunTrace(trace)
	if s.batchOf == nil {
		s.batchOf = map[string]int{}
	}
	for _, id := range order {
		s.runs[id] = &boardAIRun{status: "queued"}
		s.batchOf[id] = seq
	}
	snap := b.Scene.Clone()
	liveViews3D := b.snapshotLive3DViews()
	// Build the lazy lookup index before parallel workers read the snapshot.
	snap.ElementByID(order[0])
	ctx, cancel := context.WithCancel(context.Background())
	if s.batches == nil {
		s.batches = map[int]*boardAIBatch{}
	}
	s.batches[seq] = &boardAIBatch{cancel: cancel, trace: trace}
	var mu sync.Mutex
	results := map[string]*boardAIResult{}
	// Without a dispatcher (tests, exports) the run is synchronous and its
	// callbacks are queued, then applied in order on this thread.
	var queue []func()
	post := o.Dispatch
	if post == nil {
		post = func(fn func()) { mu.Lock(); queue = append(queue, fn); mu.Unlock() }
	}
	run := func(ctx context.Context, id string) error {
		post(func() {
			if r := s.runs[id]; r != nil {
				r.status = "running"
				r.startedAt = time.Now()
			}
			trace.markRunning(id)
		})
		runOptions := o
		runOptions.Dispatch = post
		res, err := b.runAINodeWithResume(ctx, snap, liveViews3D, id, force, resume, runner, runOptions, func(id string) *boardAIResult {
			mu.Lock()
			defer mu.Unlock()
			return results[id]
		}, func(event agent.Event) {
			event.Message = agent.Message{Text: event.Message.Text, Reasoning: event.Message.Reasoning}
			event.Call = agent.ToolCall{Name: event.Call.Name}
			post(func() {
				if s.batchOf[id] != seq {
					return
				}
				step := trace.StepIndex[id]
				trace.recordEvent(step, event)
				if event.Kind == agent.TextDelta && (step.Role == whiteboard.AIText || step.Role == whiteboard.AIPromptRefine) {
					s.runs[id].stream = step.Replies[len(step.Replies)-1].Text.String()
				}
			})
		}, func(progress string) {
			post(func() {
				if s.batchOf[id] == seq && progress != "" {
					s.runs[id].progress = progress
					trace.markProgress(id, progress)
				}
			})
		})
		mu.Lock()
		results[id] = res
		mu.Unlock()
		return err
	}
	pending := len(order)
	done := func(id string, err error) {
		if errors.Is(err, agent.ErrStreamIdle) {
			err = errors.New(i18n.T("模型已有 10 分钟未返回新内容，请检查网络或稍后重试"))
		}
		mu.Lock()
		res := results[id]
		mu.Unlock()
		post(func() {
			b.applyAIResult(id, res, err, o)
			trace.markFinished(b.Scene, id, s.runs[id], res)
			if s.batchOf[id] == seq {
				delete(s.batchOf, id)
			}
			pending--
			if pending == 0 {
				cancel()
				delete(s.batches, seq)
				trace.finishAll(false)
				b.persistRunHistory(o, time.Now())
			}
		})
	}
	flow := func() { whiteboard.RunAIFlow(ctx, order, deps, 4, run, done) }
	if o.Dispatch == nil {
		flow()
		for _, fn := range queue {
			fn()
		}
		return
	}
	go flow()
}

// boardAIResult is what a node produced in a run.
type boardAIResult struct {
	hash   string
	hashes []string
	cached bool
	media  []BoardAIMedia
	text   string
}

// aiInputPicture renders a frame's region as a plain PNG: the picture
// with the hand-drawn marks a "标注改图" input sends.
func aiFramePNG(snap *whiteboard.Scene, frameID string, o BoardOptions) ([]byte, error) {
	frame := snap.ElementByID(frameID)
	s := whiteboard.NewScene()
	s.Files = snap.Files
	s.AppState = snap.AppState
	for _, e := range snap.Elements {
		if !e.IsDeleted && e.FrameID == frameID && !whiteboard.IsAINode(e) {
			c := e.Clone()
			c.FrameID = ""
			s.Elements = append(s.Elements, c)
		}
	}
	if len(s.Elements) == 0 {
		return nil, errors.New(i18n.T("画框中没有内容"))
	}
	b := NewBoard(s)
	o.Dispatch = nil
	b.prepareImages(o)
	box := whiteboard.Box{X: frame.X, Y: frame.Y, W: frame.W, H: frame.H}
	scale := math.Min(2, 2048/math.Max(box.W, box.H))
	w, h := max(1, int(math.Ceil(box.W*scale))), max(1, int(math.Ceil(box.H*scale)))
	b.Zoom, b.PanX, b.PanY = scale, -box.X*scale, -box.Y*scale
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { b.paint(p, r, false, false) })
	}, w, h, 1)
	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sniffImage(data []byte) (string, error) {
	if _, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil {
		return "", errors.New(i18n.T("输入的图片无法读取"))
	}
	return http.DetectContentType(data), nil
}

// runAINode gathers a node's inputs from the run's snapshot and earlier
// results, and runs it unless its inputs are unchanged. It runs off the
// main thread and reads nothing but its arguments.
func (b *Board) runAINode(ctx context.Context, snap *whiteboard.Scene, id string, force bool, runner *BoardAIRunner, o BoardOptions, upstream func(string) *boardAIResult, onEvent func(agent.Event), progress func(string)) (*boardAIResult, error) {
	return b.runAINodeWithResume(ctx, snap, b.snapshotLive3DViews(), id, force, false, runner, o, upstream, onEvent, progress)
}

func (b *Board) runAINodeWithResume(ctx context.Context, snap *whiteboard.Scene, liveViews3D map[string]model3d.View, id string, force, resume bool, runner *BoardAIRunner, o BoardOptions, upstream func(string) *boardAIResult, onEvent func(agent.Event), progress func(string)) (*boardAIResult, error) {
	e := snap.ElementByID(id)
	n := whiteboard.AINodeOf(e)
	if n == nil {
		return nil, errors.New(i18n.T("节点已不存在"))
	}
	if n.Role == whiteboard.AICompare {
		return &boardAIResult{}, nil
	}
	modelFlow, err := snap.AIModelFlow(id)
	if err != nil {
		return nil, errors.New(i18n.T(err.Error()))
	}
	if n.Role == whiteboard.AIModel || n.Role == whiteboard.AILoRA {
		return &boardAIResult{}, nil
	}
	if n.Role == whiteboard.AIImageInput {
		// A source validates its existing asset during an upstream run;
		// generation nodes read the same file directly through AIInputs.
		data, err := boardFileBytes(snap.Files[e.FileID], o)
		if err != nil {
			return nil, err
		}
		if _, err := sniffImage(data); err != nil {
			return nil, err
		}
		return &boardAIResult{}, nil
	}
	if n.Role == whiteboard.AI3DInput {
		out := n.Output()
		if out == nil || out.Kind != "3d" || out.Path == "" {
			return nil, errors.New(i18n.T("请先导入 3D 模型"))
		}
		if o.AI == nil || o.AI.ReadFile == nil {
			return nil, errors.New(i18n.T("无法读取上游 3D 模型"))
		}
		if _, err := o.AI.ReadFile(out.Path); err != nil {
			return nil, err
		}
		return &boardAIResult{}, nil
	}
	var texts, labels, hashes []string
	if modelFlow != nil {
		// Upstream model settings must invalidate a downstream cached image.
		flowJSON, _ := json.Marshal(modelFlow)
		hashes = append(hashes, string(flowJSON))

	}
	var images []BoardAIImage
	var views map[string]BoardAIImage
	var audio []byte
	var model3D *BoardAIModel3D
	var meshGuides string
	var mask *BoardAIImage
	annotated := false
	// A linked prompt slot replaces the node's instruction, as a widget
	// input does in ComfyUI.
	instruction, group := n.Instruction, ""
	lyrics := n.Params.Lyrics
	if !n.AcceptsPrompt() {
		instruction = ""
	}
	addText := func(label, text string) {
		hashes = append(hashes, "t:"+group+"\x00"+label+"\x00"+text)
		if n.Role == whiteboard.AIRetopo && n.Model == "openclare" && group == "guides" {
			meshGuides = text
			return
		}
		if n.Role == whiteboard.AIAudio && group == "lyrics" {
			lyrics = text
			return
		}
		if group == "prompt" {
			instruction = text
			return
		}
		texts = append(texts, text)
		labels = append(labels, label)
	}
	addImage := func(label string, data []byte, isMask bool) error {
		mime, err := sniffImage(data)
		if err != nil {
			return err
		}
		img := BoardAIImage{Label: label, Data: data, MIME: mime}
		hashes = append(hashes, "i:"+group+"\x00"+label+"\x00"+digest(data))
		if isMask {
			mask = &img
		} else {
			images = append(images, img)
			if n.Role == whiteboard.AI3D {
				viewKey := ""
				switch group {
				case "image":
					viewKey = "front"
				case "view_left":
					viewKey = "left"
				case "view_back":
					viewKey = "back"
				case "view_right":
					viewKey = "right"
				}
				if viewKey != "" {
					if views == nil {
						views = map[string]BoardAIImage{}
					}
					views[viewKey] = img
				}
			}
		}
		return nil
	}
	for _, in := range snap.AIInputs(id) {
		if in.Group == "model" {
			continue
		}
		group = in.Group
		switch in.Kind {
		case "text":
			addText("", in.Text)
		case "note":
			if runner.Note == nil {
				return nil, errors.New(i18n.T("无法读取笔记"))
			}
			text, err := runner.Note(in.Note)
			if err != nil {
				return nil, fmt.Errorf(i18n.T("无法读取笔记 [[%s]]：%v"), in.Note, err)
			}
			addText(in.Note, text)
		case "image":
			data, err := boardFileBytes(snap.Files[in.FileID], o)
			if err != nil {
				return nil, err
			}
			if err := addImage("", data, in.Mask); err != nil {
				return nil, err
			}
		case "frame":
			data, err := aiFramePNG(snap, in.From, o)
			if err != nil {
				return nil, err
			}
			if err := addImage("", data, false); err != nil {
				return nil, err
			}
			annotated = true
			if strings.TrimSpace(in.Text) != "" {
				addText(i18n.T("画框中的标注文字"), in.Text)
			}
		case "node":
			if group == "model3d" {
				m, err := aiModel3DInput(snap, in.From, upstream, o)
				if err != nil {
					return nil, err
				}
				model3D = m
				hashes = append(hashes, "m:"+digest(m.Data))
				continue
			}
			if r := upstream(in.From); r != nil {
				if r.text != "" {
					addText("", r.text)
				}
				handled := false
				for _, m := range r.media {
					if group == "reference" && m.Output.Kind == "audio" {
						audio = m.Data
						hashes = append(hashes, "a:"+digest(audio))
						handled = true
						break
					}
					if m.Output.Kind == "3d" {
						view, ok := liveViews3D[in.From]
						if !ok {
							view = whiteboard.AINodeOf(snap.ElementByID(in.From)).Preview3DView(board3DMaxSide, board3DMaxSide)
						}
						data, err := renderAI3DReferencePNG(ctx, m.Data, m.Output.Path, view)
						if err != nil {
							return nil, err
						}
						if err := addImage("", data, in.Mask); err != nil {
							return nil, err
						}
						handled = true
						break
					}
					if strings.HasPrefix(m.Output.MIME, "image/") {
						if err := addImage("", m.Data, in.Mask); err != nil {
							return nil, err
						}
						// A new batch displays its first image; a cached result
						// contains the chosen historical image. Pass that one.
						handled = true
						break
					}
				}
				up := whiteboard.AINodeOf(snap.ElementByID(in.From))
				if handled || r.text != "" || up == nil || !isAI3DRole(up.Role) {
					continue
				}
			}
			up := whiteboard.AINodeOf(snap.ElementByID(in.From))
			if up != nil && up.Role == whiteboard.AIPrompt {
				if strings.TrimSpace(up.Instruction) == "" {
					return nil, errors.New(i18n.T("上游文字节点内容为空"))
				}
				addText("", up.Instruction)
				continue
			}
			out := up.Output()
			if out == nil {
				return nil, errors.New(i18n.T("上游节点还没有结果"))
			}
			switch out.Kind {
			case "audio":
				if group == "reference" && o.AI.ReadFile != nil {
					var err error
					audio, err = o.AI.ReadFile(out.Path)
					if err != nil {
						return nil, err
					}
					hashes = append(hashes, "a:"+digest(audio))
				}
			case "text":
				addText("", out.Text)
			case "image":
				if o.AI.ReadFile == nil {
					return nil, errors.New(i18n.T("无法读取上游图片"))
				}
				data, err := o.AI.ReadFile(out.Path)
				if err != nil {
					return nil, err
				}
				if err := addImage("", data, in.Mask); err != nil {
					return nil, err
				}
			case "3d":
				if o.AI == nil || o.AI.ReadFile == nil {
					return nil, errors.New(i18n.T("无法读取上游 3D 模型"))
				}
				raw, err := o.AI.ReadFile(out.Path)
				if err != nil {
					return nil, err
				}
				view, ok := liveViews3D[in.From]
				if !ok {
					view = up.Preview3DView(board3DMaxSide, board3DMaxSide)
				}
				data, err := renderAI3DReferencePNG(ctx, raw, out.Path, view)
				if err != nil {
					return nil, err
				}
				if err := addImage("", data, in.Mask); err != nil {
					return nil, err
				}
			}
		}
	}
	if n.Connection == "local-moss" && n.LinkAt("reference") != "" && len(audio) == 0 {
		return nil, errors.New(i18n.T("无法读取参考音频"))
	}
	if n.Connection == "local-moss" && len(audio) == 0 && n.Params.ReferenceAudio != "" {
		if o.AI.ReadFile == nil {
			return nil, errors.New(i18n.T("无法读取参考音频"))
		}
		var err error
		audio, err = o.AI.ReadFile(n.Params.ReferenceAudio)
		if err != nil {
			return nil, err
		}
		hashes = append(hashes, "a:"+digest(audio))
	}
	res := &boardAIResult{hash: whiteboard.AIHash(n, hashes), hashes: hashes}
	if !force && n.Task3D == nil && res.hash == n.InputHash && n.Output() != nil && n.Error == "" {
		res.cached = true
		if out := n.Output(); out.Kind == "text" {
			res.text = out.Text
		} else if (out.Kind == "image" || out.Kind == "audio" || out.Kind == "svg") && o.AI.ReadFile != nil {
			if data, err := o.AI.ReadFile(out.Path); err == nil {
				res.media = []BoardAIMedia{{Output: *out, Data: data}}
			}
		}
		return res, nil
	}
	job := BoardAIJob{OnEvent: onEvent, NodeID: id, Node: *n, Images: images, Views: views, Audio: audio, Model3D: model3D, Mask: mask, ModelFlow: modelFlow}
	job.Resume = resume && n.Checkpoint.HasProgress()
	if !job.Resume {
		job.Node.Checkpoint = nil
	}
	if meshGuides != "" {
		job.Node.Params.OpenClare.Guides = meshGuides
	}
	if modelFlow != nil {
		job.Node.Connection, job.Node.Model = modelFlow.Connection, modelFlow.Model
	}
	job.Checkpoint3D = func(task model3d.Task) {
		task.Hash = res.hash
		runnerCheckpoint := func() {
			if e := b.Scene.ElementByID(id); e != nil && !b.ReadOnly && !e.Locked {
				n := whiteboard.AINodeOf(e)
				if n != nil && n.Connection == task.Connection && n.Model == task.Model {
					n.Task3D = &task
					_ = whiteboard.SetAINode(e, n)
					b.changed(o)
				}
			}
		}
		if o.Dispatch != nil {
			o.Dispatch(runnerCheckpoint)
		} else {
			runnerCheckpoint()
		}
	}
	job.Checkpoint = func(cp whiteboard.AICheckpoint) {
		if !cp.HasProgress() {
			return
		}
		cp.Hash = res.hash
		save := func() {
			if e := b.Scene.ElementByID(id); e != nil && !b.ReadOnly && !e.Locked {
				cur := whiteboard.AINodeOf(e)
				if cur == nil {
					return
				}
				next := *cur
				next.Checkpoint = &cp
				_ = whiteboard.SetAINode(e, &next)
				b.changed(o)
			}
		}
		if o.Dispatch != nil {
			o.Dispatch(save)
		} else {
			save()
		}
	}
	if job.Node.Task3D != nil && job.Node.Task3D.Hash != res.hash {
		return nil, errors.New(i18n.T("输入已变化，请先清除旧 3D 任务再生成"))
	}
	job.Node.Instruction = instruction
	job.Node.Params.Lyrics = lyrics
	switch n.Role {
	case whiteboard.AIEnhance, whiteboard.AILayers, whiteboard.AISVG, whiteboard.AIOutpaint, whiteboard.AIReframe, whiteboard.AICrop, whiteboard.AIResize, whiteboard.AIAdjust:
		if len(images) != 1 {
			return nil, errors.New(i18n.T("请连接一张输入图片"))
		}
	case whiteboard.AIComposite:
		if len(images) < 2 {
			return nil, errors.New(i18n.T("请至少连接两张图片"))
		}
	case whiteboard.AICutout:
		if job.Node.Model == "" {
			return nil, errors.New(i18n.T("请在设置的可选资源中下载抠图模型"))
		}
		if len(images) != 1 {
			return nil, errors.New(i18n.T("请连接一张输入图片"))
		}
	case whiteboard.AIUpscale:
		if job.Node.Model == "" {
			return nil, errors.New(i18n.T("请在设置的可选资源中下载图片放大模型"))
		}
		if len(images) != 1 {
			return nil, errors.New(i18n.T("请连接一张输入图片"))
		}
	case whiteboard.AIRetopo:
		if job.Node.Model == "" {
			return nil, errors.New(i18n.T("请在设置的可选资源中下载 AutoRemesher"))
		}
		if model3D == nil {
			return nil, errors.New(i18n.T("请连接一个 3D 模型"))
		}
	case whiteboard.AIPrompt:
		res.text = n.Instruction
		return res, nil
	case whiteboard.AIConcat:
		res.text = whiteboard.ConcatTemplate(n.Params.Template, texts)
		return res, nil
	case whiteboard.AINote:
		if strings.TrimSpace(n.Note) == "" {
			return nil, errors.New(i18n.T("请填写要引用的笔记名称"))
		}
		text, err := runner.Note(whiteboard.WikiTarget("[[" + strings.Trim(n.Note, "[]") + "]]"))
		if err != nil {
			return nil, err
		}
		res.text = text
		return res, nil
	case whiteboard.AIText:
		if job.Node.Model == "" {
			return nil, errors.New(i18n.T("请先为节点选择模型"))
		}
		var sb strings.Builder
		sb.WriteString(cmpOr(strings.TrimSpace(instruction), i18n.T("根据输入内容完成任务")))
		for i, t := range texts {
			fmt.Fprintf(&sb, "\n\n### %s %d", i18n.T("输入"), i+1)
			if labels[i] != "" {
				sb.WriteString("（" + labels[i] + "）")
			}
			sb.WriteString("\n" + t)
		}
		job.Prompt = sb.String()
		text, err := runner.Text(ctx, job)
		if err != nil {
			return nil, err
		}
		res.text = strings.TrimSpace(text)
		return res, nil
	case whiteboard.AIPromptRefine:
		if job.Node.Model == "" {
			return nil, errors.New(i18n.T("请先为节点选择模型"))
		}
		if strings.TrimSpace(instruction) == "" && len(texts) == 0 && len(images) == 0 {
			return nil, errors.New(i18n.T("请填写原始想法或连接参考图"))
		}
		var guide string
		switch n.Params.RefineMode {
		case "video-prompt":
			guide = "Rewrite the input into a vivid, concise English video generation prompt describing subject, camera motion, pacing, lighting, and atmosphere. Output only the prompt."
		case "img2prompt":
			guide = "Analyze the attached reference image and write a detailed English generation prompt describing subject, composition, lighting, color palette, lens, and artistic style. Output only the prompt."
		case "en-prompt":
			guide = "Translate and polish the input into a clean, natural English AI generation prompt without losing details. Output only the prompt."
		case "detail":
			guide = "Expand the input prompt with rich visual details, composition, lighting, texture, and camera framing while preserving the original subject and language. Output only the prompt."
		default:
			guide = "Rewrite the input into a well-structured English image generation prompt covering subject, composition, lighting, colors, and style. Output only the prompt."
		}
		var sb strings.Builder
		sb.WriteString(guide)
		if strings.TrimSpace(instruction) != "" {
			sb.WriteString("\n\n" + strings.TrimSpace(instruction))
		}
		for _, t := range texts {
			if strings.TrimSpace(t) != "" {
				sb.WriteString("\n\n" + strings.TrimSpace(t))
			}
		}
		job.Prompt = sb.String()
		text, err := runner.Text(ctx, job)
		if err != nil {
			return nil, err
		}
		res.text = strings.TrimSpace(text)
		return res, nil
	}
	localImageOp := n.Role == whiteboard.AICrop || n.Role == whiteboard.AIResize || n.Role == whiteboard.AIAdjust || n.Role == whiteboard.AIComposite || (n.Role == whiteboard.AIReframe && n.Params.ReframeMode != "" && n.Params.ReframeMode != "ai")
	if !localImageOp && job.Node.Model == "" {
		return nil, errors.New(i18n.T("请先为节点选择模型"))
	}
	var parts []string
	if s := strings.TrimSpace(instruction); s != "" {
		parts = append(parts, s)
	}
	for i, t := range texts {
		if labels[i] != "" {
			t = labels[i] + ": " + t
		}
		parts = append(parts, t)
	}
	if annotated {
		parts = append(parts, i18n.T("参考图中的红圈、箭头和文字是修改标注：按标注修改对应区域，保留其余内容，结果中不要出现标注"))
	}
	job.Prompt = strings.Join(parts, "\n")
	if !n.AcceptsPrompt() {
		// Frame annotations and saved notes are not instructions for these
		// image-only adapters; retain the document's text without sending it.
		job.Prompt = ""
	}
	if strings.TrimSpace(job.Prompt) == "" && len(images) == 0 && n.Role != whiteboard.AIRetopo && !(n.Role == whiteboard.AI3D && (n.Params.Geometry.Views[0] != "" || n.Task3D != nil)) && strings.TrimSpace(n.ModelScript()) == "" {
		return nil, errors.New(i18n.T("请填写提示词或连接输入"))
	}
	media, err := runner.Media(ctx, job, progress)
	if err != nil {
		return nil, err
	}
	if len(media) == 0 {
		return nil, errors.New(i18n.T("服务没有返回结果"))
	}
	res.media = media
	return res, nil
}

func aiUpscaleFactor(scale int) int {
	if scale == 2 {
		return 2
	}
	return 4
}

func cmpOr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// applyAIResult writes a node's result to the scene on the main thread.
func (b *Board) applyAIResult(id string, res *boardAIResult, err error, o BoardOptions) {
	s := b.aiState()
	r := s.runs[id]
	if r == nil {
		r = &boardAIRun{}
		s.runs[id] = r
	}
	r.stream, r.progress = "", ""
	r.endedAt = time.Now()
	if b.Scene.ElementByID(id) == nil || b.aiNode(b.Scene.ElementByID(id)) == nil {
		delete(s.runs, id)
		return
	}
	switch {
	case errors.Is(err, context.Canceled):
		r.status, r.err = "stopped", nil
		return
	case errors.Is(err, whiteboard.ErrAIUpstream):
		r.status, r.err = "blocked", nil
		return
	case err != nil:
		r.status, r.err = "error", err
		b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Error = err.Error() })
		return
	case b.aiNode(b.Scene.ElementByID(id)).Role == whiteboard.AIModel || b.aiNode(b.Scene.ElementByID(id)).Role == whiteboard.AILoRA || b.aiNode(b.Scene.ElementByID(id)).Role == whiteboard.AIImageInput || b.aiNode(b.Scene.ElementByID(id)).Role == whiteboard.AI3DInput || b.aiNode(b.Scene.ElementByID(id)).Role == whiteboard.AICompare:
		r.status, r.err = "done", nil
		if n := b.aiNode(b.Scene.ElementByID(id)); n.Error != "" {
			b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Error = "" })
		}
		return
	case res.cached:
		r.status = "cached"
		if n := b.aiNode(b.Scene.ElementByID(id)); n != nil && (n.Error != "" || n.Stale) {
			b.updateAINode(o, id, func(n *whiteboard.AINode) {
				n.Error = ""
				n.Stale = false
				n.StaleReason = ""
			})
		}
		return
	}
	r.status, r.err = "done", nil
	var outs []whiteboard.AIOutput
	var modelScript, bobReport string
	if res.text != "" || len(res.media) == 0 {
		outs = append(outs, whiteboard.AIOutput{Kind: "text", Text: res.text})
	}
	for _, m := range res.media {
		outs = append(outs, m.Output)
		if m.ModelScript != "" {
			modelScript = m.ModelScript
		}
		if m.BobReport != "" {
			bobReport = m.BobReport
		}
	}
	e := b.Scene.ElementByID(id)
	n := *b.aiNode(e)
	n.Outputs = slices.Clone(n.Outputs)
	n.AddOutputs(outs)
	n.InputHash, n.Error = res.hash, ""
	n.Stale, n.StaleReason = false, ""
	n.Task3D = nil
	n.Checkpoint = nil
	if n.Role == whiteboard.AIBob3D || n.Role == whiteboard.AIThree3D || n.Role == whiteboard.AISculta3D {
		if modelScript != "" {
			n.SetModelScript(modelScript)
			n.InputHash = whiteboard.AIHash(&n, res.hashes)
		}
		if bobReport != "" {
			n.Params.Bob.Report = bobReport
		}
		if s.edit == id {
			b.ai.buf.modelScript = n.ModelScript()
		}
	}
	b.edit(o, func() {
		growAIImageGallery(e, &n)
		b.err = whiteboard.SetAINode(e, &n)
		if n.Role == whiteboard.AIText && res.text != "" {
			b.writeAIText(e, &n, res.text)
		}
		b.Scene.MarkAIDownstreamStale([]string{id}, false, "上游输出已更新")
	})
	if n.Params.AutoSpread && len(n.BatchImages()) > 0 {
		// A separate step: undo takes the spread pictures back first and
		// leaves the result in the node.
		b.spreadAIBatch(id, o)
	}
}

// writeAIText also puts a text node's result where its settings say: over
// its first text input, or in a new sticky note beside it.
func (b *Board) writeAIText(node *whiteboard.Element, n *whiteboard.AINode, text string) {
	switch n.Params.Write {
	case "replace":
		for _, in := range b.Scene.AIInputs(node.ID) {
			if in.Kind != "text" {
				continue
			}
			from := b.Scene.ElementByID(in.From)
			target := from
			if from.Kind != whiteboard.KindText {
				target = b.Scene.ElementByID(from.BoundTextID())
			}
			if target != nil && !target.Locked {
				b.Scene.SetText(target.ID, text, boardMeasure)
				if target.ContainerID != "" {
					b.Scene.UpdateBindings(map[string]bool{target.ContainerID: true})
				}
			}
			return
		}
	case "note":
		b.placeAIText(node, text)
	}
}

// placeAIText adds a sticky note with the text beside the node.
func (b *Board) placeAIText(node *whiteboard.Element, text string) *whiteboard.Element {
	note := whiteboard.NewElement(whiteboard.KindNote, node.X+node.W+100, node.Y, 260, 220)
	label := b.newElement(whiteboard.KindText, whiteboard.Point{note.X, note.Y}, 0, 0)
	label.FontSize = 16
	label.Text, label.OriginalText = text, text
	b.Scene.Elements = append(b.Scene.Elements, note, label)
	b.err = b.Scene.BindText(label.ID, note.ID, boardMeasure)
	return note
}

// placeAIOutput puts a node's current result beside the node as an
// ordinary element: a picture embedded in the scene, so the board stays
// portable, or a sticky note of text.
func (b *Board) placeAIOutput(id string, o BoardOptions) {
	node := b.Scene.ElementByID(id)
	n := b.aiNode(node)
	out := n.Output()
	if out == nil || b.ReadOnly {
		return
	}
	if out.Kind == "text" {
		b.edit(o, func() { b.selectIDs([]string{b.placeAIText(node, out.Text).ID}) })
		return
	}
	if out.Kind != "image" || o.AI == nil || o.AI.ReadFile == nil {
		return
	}
	data, err := o.AI.ReadFile(out.Path)
	if err != nil {
		b.err = err
		return
	}
	at := whiteboard.Point{node.X + node.W + 100 + 150, node.Y + node.H/2}
	if err := b.insertImage(data, at, false); err != nil {
		b.err = err
		return
	}
	if ids := b.SelectedIDs(); len(ids) == 1 {
		b.edit(o, func() {
			img := b.Scene.ElementByID(ids[0])
			img.X = node.X + node.W + 100
			whiteboard.Touch(img)
		})
	}
}

// aiSpreadCell is the longest side, in scene units, of one picture of a
// spread batch; aiSpreadGap the space between them.
const (
	aiSpreadCell = 480
	aiSpreadGap  = 24
)

// spreadAIBatch places every image of the shown run on the board to the
// right of the node, in a near-square grid in their order, as ordinary
// pictures embedded in the scene. Two or more are grouped and named after
// the run. It is one undo step, and the node's results stay as they are.
func (b *Board) spreadAIBatch(id string, o BoardOptions) {
	node := b.Scene.ElementByID(id)
	n := b.aiNode(node)
	if n == nil || b.ReadOnly || o.AI == nil || o.AI.ReadFile == nil {
		return
	}
	batch := n.BatchImages()
	if len(batch) == 0 {
		return
	}
	type picture struct {
		data []byte
		mime string
		w, h float64
	}
	pics := make([]picture, 0, len(batch))
	for _, i := range batch {
		data, err := o.AI.ReadFile(n.Outputs[i].Path)
		if err != nil {
			b.err = err
			return
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			b.err = err
			return
		}
		mime := "image/" + format
		scale := math.Min(1, aiSpreadCell/math.Max(float64(cfg.Width), float64(cfg.Height)))
		pics = append(pics, picture{data: data, mime: mime, w: float64(cfg.Width) * scale, h: float64(cfg.Height) * scale})
	}
	cols := int(math.Ceil(math.Sqrt(float64(len(pics)))))
	var cellW, cellH float64
	for _, p := range pics {
		cellW, cellH = math.Max(cellW, p.w), math.Max(cellH, p.h)
	}
	run := n.Outputs[batch[0]].Run
	x0, y0 := node.X+node.W+100, node.Y
	b.edit(o, func() {
		ids := make([]string, 0, len(pics))
		for i, p := range pics {
			// Each picture is centred in its cell, so mixed sizes still line up.
			x := x0 + float64(i%cols)*(cellW+aiSpreadGap) + (cellW-p.w)/2
			y := y0 + float64(i/cols)*(cellH+aiSpreadGap) + (cellH-p.h)/2
			fileID := digest(p.data)
			e := whiteboard.NewElement(whiteboard.KindImage, x, y, p.w, p.h)
			e.FileID, e.Status = fileID, "saved"
			b.Scene.Files[fileID] = &whiteboard.FileData{ID: fileID, MIMEType: p.mime, DataURL: "data:" + p.mime + ";base64," + base64.StdEncoding.EncodeToString(p.data)}
			b.Scene.Elements = append(b.Scene.Elements, e)
			ids = append(ids, e.ID)
		}
		if len(ids) > 1 {
			if g := b.Scene.Group(ids); g != "" {
				b.Scene.RenameGroup(g, fmt.Sprintf(i18n.T("第 %d 次生成"), run))
			}
		}
		b.selectIDs(ids)
	})
}

// flushAIEdit ends the properties panel's typing session as one undo step.
func (b *Board) flushAIEdit() {
	s := &b.ai
	if s.before != nil {
		b.History.Record(s.before, b.Scene)
		s.before = nil
	}
}

// aiNodeBuf returns the per-node inline text buffer, syncing from the node
// whenever the element's revision changed externally.
func (b *Board) aiNodeBuf(e *whiteboard.Element, n *whiteboard.AINode) *boardAINodeBuffer {
	s := b.aiState()
	buf := s.bufs[e.ID]
	current := n.Instruction
	switch n.Role {
	case whiteboard.AINote:
		current = n.Note
	case whiteboard.AIConcat:
		current = n.Params.Template
	}
	if buf == nil {
		buf = &boardAINodeBuffer{version: e.Version, nonce: e.VersionNonce, text: current}
		s.bufs[e.ID] = buf
	} else if buf.version != e.Version || buf.nonce != e.VersionNonce {
		buf.version, buf.nonce, buf.text = e.Version, e.VersionNonce, current
	}
	return buf
}

// setAINodeText updates the node's primary inline text field as part of an
// undoable typing session and keeps both inline and properties buffers synced.
func (b *Board) setAINodeText(o BoardOptions, id, text string) {
	b.editAINode(o, id, func(n *whiteboard.AINode) {
		switch n.Role {
		case whiteboard.AINote:
			n.Note = strings.Trim(strings.TrimSpace(text), "[]")
			if b.ai.edit == id {
				b.ai.buf.note = text
			}
		case whiteboard.AIConcat:
			n.Params.Template = text
			if b.ai.edit == id {
				b.ai.buf.template = text
			}
		default:
			n.Instruction = text
			if b.ai.edit == id {
				b.ai.buf.instruction = text
			}
		}
	})
	if e := b.Scene.ElementByID(id); e != nil {
		if buf := b.aiState().bufs[id]; buf != nil {
			buf.version, buf.nonce, buf.text = e.Version, e.VersionNonce, text
		}
	}
}

// editAINode changes the edited node without an undo step per keystroke;
// flushAIEdit records the session.
func (b *Board) editAINode(o BoardOptions, id string, fn func(*whiteboard.AINode)) {
	e := b.Scene.ElementByID(id)
	n := b.aiNode(e)
	if n == nil || b.ReadOnly {
		return
	}
	s := b.aiState()
	if s.before == nil {
		s.before = b.Scene.Clone()
	}
	next := *n
	next.Outputs = slices.Clone(n.Outputs)
	fn(&next)
	if err := whiteboard.SetAINode(e, &next); err != nil {
		b.err = err
		return
	}
	b.Scene.MarkAIDownstreamStale([]string{id}, false, "上游节点已修改")
	b.changed(o)
}

// RunAIDownstream runs id and all downstream AI nodes reachable from it in
// topological order. Adapted from OpenTV's runFromNode (Apache-2.0).
func (b *Board) RunAIDownstream(id string, force bool, o BoardOptions) {
	if id == "" {
		return
	}
	targets := append([]string{id}, b.Scene.AIDownstream([]string{id})...)
	b.RunAI(targets, false, force, o)
}

// Locked nodes can be located, but keep their output and stale marker.
func (b *Board) editableAIStaleIDs() []string {
	return slices.DeleteFunc(b.Scene.AIStaleNodeIDs(), func(id string) bool {
		return b.Scene.ElementByID(id).Locked || b.AINodeRunning(id)
	})
}

// Clear only the marker, leaving the original input hash and result history
// intact. A batch is one undo step and does not invalidate downstream nodes.
func (b *Board) clearAIStale(ids []string, o BoardOptions) {
	b.edit(o, func() {
		for _, id := range ids {
			e := b.Scene.ElementByID(id)
			n := whiteboard.AINodeOf(e)
			if n == nil || !n.Stale || len(n.Outputs) == 0 || e.Locked || b.AINodeRunning(id) {
				continue
			}
			n.Stale, n.StaleReason = false, ""
			if err := whiteboard.SetAINode(e, n); err != nil {
				b.err = err
				return
			}
		}
	})
	if len(b.Scene.AIStaleNodeIDs()) == 0 {
		b.ai.staleOpen = false
	}
}

// RunAIStale re-runs editable stale AI nodes with their current inputs.
func (b *Board) RunAIStale(o BoardOptions) {
	stale := b.editableAIStaleIDs()
	if len(stale) == 0 {
		return
	}
	b.RunAI(stale, false, false, o)
}

// BranchAINode duplicates an AI node right beneath it while preserving all
// incoming links for A/B parameter or model comparison (OpenTV branchNode).
func (b *Board) BranchAINode(id string, o BoardOptions) string {
	if b.ReadOnly {
		return ""
	}
	var created *whiteboard.Element
	b.edit(o, func() {
		created = b.Scene.AIBranchNode(id, i18n.T("分支"))
		if created != nil {
			b.selectIDs([]string{created.ID})
		}
	})
	if created == nil {
		return ""
	}
	return created.ID
}

// ImportCanvas adds a JSON Canvas file's nodes and edges to the board.
func (b *Board) ImportCanvas(data []byte, o BoardOptions) error {
	s, err := whiteboard.ImportCanvas(data, boardMeasure)
	if err != nil {
		return err
	}
	var ids []string
	for _, e := range s.Elements {
		ids = append(ids, e.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	clip, err := s.Clipboard(ids)
	if err != nil {
		return err
	}
	b.edit(o, func() {
		var next []string
		next, err = b.Scene.Paste(clip, b.viewCenter())
		b.selectIDs(next)
	})
	return err
}

// Edit applies fn to the scene as one undoable change, for hosts that edit
// the board outside its view, as OneBot's whiteboard tools do.
func (b *Board) Edit(o BoardOptions, fn func()) { b.edit(o, fn) }

// BoardMeasure measures whiteboard text with the board's fonts.
func BoardMeasure(text string, font whiteboard.Font) float64 { return boardMeasure(text, font) }

// Connect links an element into an AI node as one undoable change: into
// the slot the label names ("prompt", "mask", or a slot's name or label),
// else as material into the first free slot of its type that is not the
// instruction's. Between other elements it draws a
// bound arrow, a drawing on the board.
func (b *Board) Connect(o BoardOptions, fromID, toID, label string) error {
	from, to := b.Scene.ElementByID(fromID), b.Scene.ElementByID(toID)
	if from == nil || to == nil || from.IsDeleted || to.IsDeleted || from.ID == to.ID || !from.IsBindable() || !to.IsBindable() {
		return errors.New("both ends must be existing shapes, notes, pictures, frames or nodes")
	}
	var err error
	if n := b.aiNode(to); n != nil {
		b.edit(o, func() {
			for _, sl := range whiteboard.AISlots(b.Scene.AIInputNode(n)) {
				named := strings.EqualFold(label, sl.Group) || label == sl.Name || label == sl.Label || label == i18n.T(sl.Label)
				if !sl.Disabled && label != "" && named && whiteboard.AIValidConnection(b.Scene.AISourceType(from), sl.Type) && !b.Scene.AICreatesCycle(from.ID, to.ID) {
					b.setAILink(to.ID, sl.Name, from.ID)
					return
				}
			}
			err = b.connectAI(from, to, true)
		})
		return err
	}
	b.edit(o, func() {
		fb, tb := whiteboard.ElementBounds(from), whiteboard.ElementBounds(to)
		start, end := whiteboard.Point{fb.X + fb.W, fb.Y + fb.H/2}, whiteboard.Point{tb.X, tb.Y + tb.H/2}
		a := whiteboard.NewElement(whiteboard.KindArrow, start[0], start[1], math.Abs(end[0]-start[0]), math.Abs(end[1]-start[1]))
		a.Points = []whiteboard.Point{{0, 0}, whiteboard.Sub(end, start)}
		b.Scene.Elements = append(b.Scene.Elements, a)
		b.Scene.Bind(a.ID, false, from.ID, start)
		b.Scene.Bind(a.ID, true, to.ID, end)
		if label != "" {
			t := b.newElement(whiteboard.KindText, whiteboard.Point{a.X, a.Y}, 0, 0)
			t.Text, t.OriginalText = label, label
			b.Scene.Elements = append(b.Scene.Elements, t)
			err = b.Scene.BindText(t.ID, a.ID, boardMeasure)
		}
	})
	return err
}

// ViewCenter is the scene point at the middle of the canvas.
func (b *Board) ViewCenter() whiteboard.Point { return b.viewCenter() }

// LastError is the board's last reported error, or nil.
func (b *Board) LastError() error { return b.err }
