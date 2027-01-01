package whiteboard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"math"
	"slices"
	"strings"
	"time"
)

// AI workflow nodes live on Excalidraw rectangles, or images for picture
// inputs so their file, crop and clipboard behavior stay intact. Their settings,
// input links and results are kept in customData under AINamespace, so
// other Excalidraw readers open the file unchanged and other namespaces
// survive. Links are not board elements: the board's arrows and lines stay
// drawings (see aigraph.go). Transient run state (queued, streaming text)
// is never stored here.
const AINamespace = "freefolioAI"

// AIRole is what a node does.
type AIRole string

const (
	// AIPrompt holds editable prompt or text directly on the board.
	AIPrompt AIRole = "prompt"
	// AIImageInput supplies an imported picture without generating a new one.
	AIImageInput AIRole = "image-input"
	// AI3DInput supplies an imported external 3D model without running generation.
	AI3DInput AIRole = "model3d-input"
	// AICutout removes the background of a connected picture locally.
	AICutout AIRole = "cutout"
	// AIUpscale enlarges a connected picture via local or future remote upscalers.
	AIUpscale AIRole = "upscale"
	// AICompare previews two pictures side-by-side, slid, overlaid, toggled or diffed.
	AICompare AIRole = "compare"
	// AIText writes text from its inputs: summaries, rewrites, prompts.
	AIText AIRole = "text"
	// AIImage generates a picture, or edits one when it has picture inputs.
	AIImage AIRole = "image"
	// AIEnhance restores one input picture with a local image-editing model.
	AIEnhance AIRole = "enhance"
	// AILayers decomposes one image into ordered transparent layers.
	AILayers AIRole = "layers"
	// AIModel and AILoRA carry model settings, not rendered image outputs.
	AIModel AIRole = "model"
	AILoRA  AIRole = "lora"
	// AIVideo generates a video, from a first frame when given a picture.
	AIVideo AIRole = "video"
	// AI3D generates a geometry or textured model attachment.
	AI3D AIRole = "3d"
	// AIBob3D runs Bob parametric 3D modeling and path tracing via a provider AI or script.
	AIBob3D    AIRole = "bob3d"
	AIThree3D  AIRole = "threejs"
	AISculta3D AIRole = "sculta"
	// AIRetopo converts a connected 3D model into a quad mesh locally.
	AIRetopo AIRole = "retopo"
	// AISVG redraws an input image as a standalone vector attachment.
	AISVG AIRole = "svg"
	// AIAudio generates music, sound effects or speech.
	AIAudio AIRole = "audio"
	// AIConcat joins its text inputs through a template, without a model.
	AIConcat AIRole = "concat"
	// AINote supplies a space document's text, named as [[document]].
	AINote AIRole = "note"
	// AIOutpaint extends an input image outward using an AI image model.
	AIOutpaint AIRole = "outpaint"
	// AIReframe adapts an input image to a target aspect ratio via AI outpainting,
	// center crop, or padded canvas.
	AIReframe AIRole = "reframe"
	// AICrop trims or aspect-crops an input image locally.
	AICrop AIRole = "crop"
	// AIResize resamples an input image to target dimensions locally.
	AIResize AIRole = "resize"
	// AIAdjust applies brightness, contrast, saturation and filter presets locally.
	AIAdjust AIRole = "adjust"
	// AIComposite combines multiple input images into a strip, grid or overlay locally.
	AIComposite AIRole = "composite"
	// AIPromptRefine rewrites rough ideas or reference images into structured prompts.
	AIPromptRefine AIRole = "prompt-refine"
)

// AIRoles are the supported roles stored in a scene.
var AIRoles = []AIRole{AIPrompt, AIImageInput, AI3DInput, AIText, AIPromptRefine, AIImage, AIOutpaint, AIReframe, AICrop, AIResize, AIAdjust, AIComposite, AIEnhance, AILayers, AIModel, AILoRA, AIVideo, AIAudio, AIConcat, AINote, AICutout, AIUpscale, AICompare, AISVG, AI3D, AIBob3D, AIThree3D, AISculta3D, AIRetopo}

// MaxAIOutputs bounds non-image history; image references remain available
// for selection and comparison across runs.
const MaxAIOutputs = 30

// AI3DPreviewView persists a 3D node's interactive preview camera and shading
// mode so posed angles survive reload and feed downstream image generation.
// It is excluded from the 3D node's own AIHash so orbiting never invalidates
// the generated mesh.
type AI3DPreviewView struct {
	Yaw       float64         `json:"yaw"`
	Pitch     float64         `json:"pitch"`
	Distance  float64         `json:"distance"`
	PanX      float64         `json:"panX,omitempty"`
	PanY      float64         `json:"panY,omitempty"`
	Shading   model3d.Shading `json:"shading,omitempty"`
	Edges     bool            `json:"edges,omitempty"`
	Wireframe bool            `json:"wireframe,omitempty"`
}

// AIParams are a node's generation options. Zero values are the service's
// defaults.
type AIParams struct {
	Geometry model3d.Options `json:"geometry,omitzero"`
	// Bob holds a Bob 3D modeling node's export, render, iteration and script controls.
	Bob    model3d.BobOptions    `json:"bob,omitzero"`
	Three  model3d.ThreeOptions  `json:"three,omitzero"`
	Sculta model3d.ScultaOptions `json:"sculta,omitzero"`
	// Remesh holds a quad remeshing node's AutoRemesher controls.
	Remesh    model3d.RemeshOptions    `json:"remesh,omitzero"`
	OpenClare model3d.OpenClareOptions `json:"openclare,omitzero"`
	// Preview3D stores custom interactive 3D preview camera and shading settings.
	Preview3D      *AI3DPreviewView `json:"preview3d,omitempty"`
	ReferenceAudio string           `json:"referenceAudio,omitempty"`
	// ReferenceVoice names the voice-library voice ReferenceAudio is a copy
	// of, for display. The recording itself is hashed, so the name is left
	// out of AIHash.
	ReferenceVoice string `json:"referenceVoice,omitempty"`
	// AutoSpread places every image of a finished run on the board beside
	// the node, grouped. It only decides where results go, so it is left
	// out of AIHash and toggling it keeps the cached result.
	AutoSpread bool `json:"autoSpread,omitempty"`
	// TextHeight is the card's text field height, in scene units, as the
	// user dragged it; zero keeps the role's default. Layout only, so it
	// is left out of AIHash.
	TextHeight float64 `json:"textHeight,omitempty"`
	// Layers and LayerResolution control decomposition independently of image batches.
	Layers          int `json:"layers,omitempty"`
	LayerResolution int `json:"layerResolution,omitempty"`
	// Native contains validated scalar controls for the selected local workflow.
	Native          map[string]any `json:"native,omitempty"`
	LoRAAutoTrigger *bool          `json:"loraAutoTrigger,omitempty"`
	Size            string         `json:"size,omitempty"`
	AspectRatio     string         `json:"aspectRatio,omitempty"`
	Quality         string         `json:"quality,omitempty"`
	ImageBackground string         `json:"imageBackground,omitempty"`
	ImageFormat     string         `json:"imageFormat,omitempty"`
	ImageComplexity string         `json:"imageComplexity,omitempty"`
	Count           int            `json:"count,omitempty"`
	Seconds         int            `json:"seconds,omitempty"`
	Lyrics          string         `json:"lyrics,omitempty"`
	Speaker         string         `json:"speaker,omitempty"`
	Language        string         `json:"language,omitempty"`
	Scale           int            `json:"scale,omitempty"`
	BPM             int            `json:"bpm,omitempty"`
	KeyScale        string         `json:"keyScale,omitempty"`
	TimeSignature   string         `json:"timeSignature,omitempty"`
	VoiceStyle      string         `json:"voiceStyle,omitempty"`
	FPS             int            `json:"fps,omitempty"`
	Seed            *int64         `json:"seed,omitempty"`
	Steps           int            `json:"steps,omitempty"`
	Guidance        *float64       `json:"guidance,omitempty"`
	NegativePrompt  *string        `json:"negativePrompt,omitempty"`
	ColorCorrection string         `json:"colorCorrection,omitempty"`
	MaskThreshold   *float64       `json:"maskThreshold,omitempty"`
	Sensitivity     *float64       `json:"sensitivity,omitempty"`
	MaskBlur        int            `json:"maskBlur,omitempty"`
	MaskOffset      int            `json:"maskOffset,omitempty"`
	// LoRAStrength is optional so existing boards use the catalog default;
	// an explicit zero disables the adapter without changing its selection.
	LoRAStrength *float64 `json:"loraStrength,omitempty"`
	// Template joins a concat node's inputs; {1}, {2}… are inputs by order
	// and {all} is every input, one per line.
	Template string `json:"template,omitempty"`
	// Write is where a text node's result also goes: "" keeps it in the
	// node, "replace" rewrites the first text input, "note" adds a sticky
	// note beside the node.
	Write string `json:"write,omitempty"`
	// CompareMode and CompareBg configure an AICompare viewer node.
	CompareMode string `json:"compareMode,omitempty"`
	CompareBg   string `json:"compareBg,omitempty"`
	// Workflow image/prompt utility parameters.
	OutpaintDirection string `json:"outpaintDirection,omitempty"`
	OutpaintRatio     int    `json:"outpaintRatio,omitempty"`
	ReframeMode       string `json:"reframeMode,omitempty"`
	CropAnchor        string `json:"cropAnchor,omitempty"`
	CropInset         int    `json:"cropInset,omitempty"`
	ResizeMode        string `json:"resizeMode,omitempty"`
	FilterPreset      string `json:"filterPreset,omitempty"`
	Brightness        int    `json:"brightness,omitempty"`
	Contrast          int    `json:"contrast,omitempty"`
	Saturation        int    `json:"saturation,omitempty"`
	CompositeLayout   string `json:"compositeLayout,omitempty"`
	CompositeGap      int    `json:"compositeGap,omitempty"`
	CompositeBg       string `json:"compositeBg,omitempty"`
	RefineMode        string `json:"refineMode,omitempty"`
	// Extra holds service-specific fields, sent with the request as given.
	Extra map[string]any `json:"extra,omitempty"`
}

// AIOutput is one result. Media is a file beside the board, by a path
// relative to it, as images and videos are too large to embed.
type AIOutput struct {
	Kind    string `json:"kind"`
	Text    string `json:"text,omitempty"`
	Path    string `json:"path,omitempty"`
	MIME    string `json:"mime,omitempty"`
	Prompt  string `json:"prompt,omitempty"`
	Run     int    `json:"run,omitempty"`
	Created int64  `json:"created,omitempty"`
}

// AINode is a node's stored state.
// AICheckpointMessage stores one provider-neutral message from an interrupted
// AI node run so continuation resumes from prior context.
type AICheckpointMessage struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// AICheckpoint preserves intermediate progress of an interrupted AI node run
// (latest script, partial text, diagnostic, and neutral history) so the user
// can continue from where it stopped instead of restarting from scratch.
type AICheckpoint struct {
	Hash        string                `json:"hash,omitempty"`
	Script      string                `json:"script,omitempty"`
	PartialText string                `json:"partialText,omitempty"`
	Diagnostic  string                `json:"diagnostic,omitempty"`
	History     []AICheckpointMessage `json:"history,omitempty"`
	Stage       string                `json:"stage,omitempty"`
	Step        int                   `json:"step,omitempty"`
	Reason      string                `json:"reason,omitempty"`
}

func (c *AICheckpoint) HasProgress() bool {
	return c != nil && (strings.TrimSpace(c.Script) != "" || strings.TrimSpace(c.PartialText) != "" || len(c.History) > 0)
}

type AINode struct {
	Task3D      *model3d.Task `json:"task3d,omitempty"`
	Checkpoint  *AICheckpoint `json:"checkpoint,omitempty"`
	V           int           `json:"v"`
	Role        AIRole        `json:"role"`
	Title       string        `json:"title,omitempty"`
	Connection  string        `json:"connection,omitempty"`
	Model       string        `json:"model,omitempty"`
	Instruction string        `json:"instruction,omitempty"`
	Note        string        `json:"note,omitempty"`
	Params      AIParams      `json:"params,omitzero"`
	Links       []AILink      `json:"links,omitempty"`
	Outputs     []AIOutput    `json:"outputs,omitempty"`
	Current     int           `json:"current,omitempty"`
	InputHash   string        `json:"inputHash,omitempty"`
	Stale       bool          `json:"stale,omitempty"`
	StaleReason string        `json:"staleReason,omitempty"`
	Error       string        `json:"error,omitempty"`
	Runs        int           `json:"runs,omitempty"`
}

// ImageHistory identifies generation/edit nodes with persistent A/B history.
func (n *AINode) ImageHistory() bool {
	return n.Role == AIImage || n.Role == AIOutpaint || n.Role == AIReframe || n.Role == AIEnhance || n.Role == AILayers
}

// Output is the output being shown, or nil.
func (n *AINode) Output() *AIOutput {
	if n == nil || len(n.Outputs) == 0 {
		return nil
	}
	i := max(0, min(n.Current, len(n.Outputs)-1))
	return &n.Outputs[i]
}

// BatchImages are the indexes of the images the shown output's run
// returned, in order: the batch a multi-image generation produced.
func (n *AINode) BatchImages() []int {
	out := n.Output()
	if out == nil {
		return nil
	}
	var idx []int
	for i, o := range n.Outputs {
		if o.Run == out.Run && o.Kind == "image" && o.Path != "" {
			idx = append(idx, i)
		}
	}
	return idx
}

// Preview3DView returns the 3D rendering view for a 3D node card, merging any
// persisted interactive camera and shading overrides over ThumbnailView.
func (n *AINode) Preview3DView(width, height int) model3d.View {
	w, h := max(1, width), max(1, height)
	view := model3d.ThumbnailView(max(w, h))
	view.Width, view.Height = w, h
	if n == nil || n.Params.Preview3D == nil {
		return view
	}
	p := n.Params.Preview3D
	if !math.IsNaN(p.Yaw) && !math.IsInf(p.Yaw, 0) {
		view.Yaw = p.Yaw
	}
	if !math.IsNaN(p.Pitch) && !math.IsInf(p.Pitch, 0) {
		view.Pitch = math.Max(-1.5, math.Min(1.5, p.Pitch))
	}
	if !math.IsNaN(p.Distance) && !math.IsInf(p.Distance, 0) && p.Distance >= 1.25 && p.Distance <= 12 {
		view.Distance = p.Distance
	}
	if !math.IsNaN(p.PanX) && !math.IsInf(p.PanX, 0) {
		view.PanX = math.Max(-4, math.Min(4, p.PanX))
	}
	if !math.IsNaN(p.PanY) && !math.IsInf(p.PanY, 0) {
		view.PanY = math.Max(-4, math.Min(4, p.PanY))
	}
	view.Shading = p.Shading
	view.Edges = p.Edges
	view.Wireframe = p.Wireframe
	return view
}

// AI3DPreviewFromView converts a model3d.View into a persisted override, or
// returns nil when the view matches the default ThumbnailView parameters.
func AI3DPreviewFromView(v model3d.View) *AI3DPreviewView {
	def := model3d.ThumbnailView(1)
	near := func(a, b float64) bool { return math.Abs(a-b) <= 1e-6 }
	if near(v.Yaw, def.Yaw) && near(v.Pitch, def.Pitch) && near(v.Distance, def.Distance) &&
		near(v.PanX, def.PanX) && near(v.PanY, def.PanY) &&
		v.Shading == def.Shading && v.Edges == def.Edges && v.Wireframe == def.Wireframe {
		return nil
	}
	return &AI3DPreviewView{
		Yaw: v.Yaw, Pitch: v.Pitch, Distance: v.Distance,
		PanX: v.PanX, PanY: v.PanY,
		Shading: v.Shading, Edges: v.Edges, Wireframe: v.Wireframe,
	}
}

// Kind is the data a node supplies downstream.
func (n *AINode) Kind() string {
	switch n.Role {
	case AIModel, AILoRA:
		return "model"
	case AIImage, AIOutpaint, AIReframe, AICrop, AIResize, AIAdjust, AIComposite, AIEnhance, AILayers, AIImageInput, AICutout, AIUpscale, AICompare:
		return "image"
	case AIVideo:
		return "video"
	case AI3D, AIBob3D, AIThree3D, AISculta3D, AI3DInput, AIRetopo:
		return "3d"
	case AISVG:
		return "svg"
	case AIAudio:
		return "audio"
	}
	return "text"
}

// AddOutputs appends a run's results and shows the first of them.
func (n *AINode) AddOutputs(outs []AIOutput) {
	if len(outs) == 0 {
		return
	}
	n.Runs++
	now := time.Now().UnixMilli()
	for i := range outs {
		outs[i].Run = n.Runs
		if outs[i].Created == 0 {
			outs[i].Created = now
		}
	}
	n.Outputs = append(n.Outputs, outs...)
	if extra := len(n.Outputs) - MaxAIOutputs; !n.ImageHistory() && extra > 0 {
		n.Outputs = n.Outputs[extra:]
	}
	n.Current = len(n.Outputs) - len(outs)
	if n.Current < 0 {
		n.Current = 0
	}
}

// RemoveOutput drops one history entry. Its file stays where it is.
func (n *AINode) RemoveOutput(i int) {
	if i < 0 || i >= len(n.Outputs) {
		return
	}
	n.Outputs = slices.Delete(n.Outputs, i, i+1)
	n.Current = max(0, min(n.Current, len(n.Outputs)-1))
	if len(n.Outputs) == 0 {
		n.InputHash = ""
	}
}

// AINodeOf reads an element's node, or nil for an ordinary element or a
// node this version does not understand.
func AINodeOf(e *Element) *AINode {
	if e == nil || e.IsDeleted || (e.Kind != KindRectangle && e.Kind != KindImage) || len(e.CustomData) == 0 {
		return nil
	}
	var data map[string]json.RawMessage
	if json.Unmarshal(e.CustomData, &data) != nil || data[AINamespace] == nil {
		return nil
	}
	var n AINode
	if json.Unmarshal(data[AINamespace], &n) != nil || n.V != 1 || !slices.Contains(AIRoles, n.Role) {
		return nil
	}
	if n.Role == AIThree3D {
		migrateLegacySculta(data[AINamespace], &n)
	}
	migrateLegacyLocalModelScript(&n)
	if (n.Role == AIImageInput) != (e.Kind == KindImage) {
		return nil
	}
	return &n
}

// migrateLegacySculta upgrades boards saved while Sculta lived inside the
// Three.js node (params.three.engine == "sculta") to the dedicated AISculta3D role.
func migrateLegacySculta(raw json.RawMessage, n *AINode) {
	var envelope struct {
		Params struct {
			Three struct {
				Engine string `json:"engine"`
				model3d.ScultaOptions
			} `json:"three"`
		} `json:"params"`
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.Params.Three.Engine != "sculta" {
		return
	}
	n.Role = AISculta3D
	n.Params.Sculta = envelope.Params.Three.ScultaOptions
	n.Params.Three = model3d.ThreeOptions{}
	if n.Connection == "local-threejs" {
		n.Connection = ""
		n.Model = ""
	}
}

// migrateLegacyLocalModelScript clears the removed script-only connections so
// saved Three.js and Bob nodes keep their scripts and prompt for a provider.
func migrateLegacyLocalModelScript(n *AINode) {
	if n.Connection == "local-threejs" || n.Connection == "local-bob" {
		n.Connection, n.Model = "", ""
	}
}

// IsAINode reports an element that is a node.
func IsAINode(e *Element) bool { return AINodeOf(e) != nil }

// SetAINode stores a node in the element, keeping other customData keys.
func SetAINode(e *Element, n *AINode) error {
	data := map[string]json.RawMessage{}
	if len(e.CustomData) > 0 {
		if err := json.Unmarshal(e.CustomData, &data); err != nil {
			return fmt.Errorf("whiteboard: element custom data is not an object: %w", err)
		}
	}
	n.V = 1
	raw, err := json.Marshal(n)
	if err != nil {
		return err
	}
	data[AINamespace] = raw
	out, err := json.Marshal(data)
	if err != nil {
		return err
	}
	e.CustomData = out
	Touch(e)
	return nil
}

// AINodeSize is a new node's card size by role. The editor grows a card
// that needs more room for its slots.
func AINodeSize(role AIRole) (float64, float64) {
	switch role {
	case AIModel:
		return 320, 126
	case AILoRA:
		return 320, 162
	case AIPrompt:
		return 290, 180
	case AIImageInput:
		return 280, 280
	case AICutout:
		return 330, 336
	case AIUpscale:
		return 330, 300
	case AICrop, AIResize, AIAdjust, AIComposite:
		return 330, 304
	case AICompare:
		return 400, 340
	case AIImage:
		return 420, 368
	case AIOutpaint, AIReframe, AIEnhance, AILayers, AISVG:
		return 390, 368
	case AI3D, AIBob3D, AIThree3D, AISculta3D:
		return 380, 456
	case AI3DInput:
		return 340, 340
	case AIRetopo:
		return 350, 368
	case AIVideo, AIAudio:
		return 390, 428
	case AIText, AIPromptRefine:
		return 370, 384
	case AIConcat:
		return 300, 228
	}
	return 290, 180
}

// NewAINode makes a node card at a scene point (its top left).
func NewAINode(role AIRole, x, y float64) *Element {
	w, h := AINodeSize(role)
	e := NewElement(KindRectangle, x, y, w, h)
	if role == AIImageInput {
		e.Kind = KindImage
	}
	e.Roughness = 0
	e.StrokeWidth = 1
	e.StrokeColor = "#868e96"
	e.FillColor = "#ffffff"
	e.FillStyle = FillSolid
	n := &AINode{Role: role}
	if role == AIBob3D {
		n.Params.Bob = model3d.NewBobOptions()
	}
	if role == AIConcat {
		n.Params.Template = "{all}"
	}
	_ = SetAINode(e, n)
	return e
}

// AIInput is what one linked slot feeds into a node, in slot order.
type AIInput struct {
	From string
	// Slot is the input's slot name; Group is its slot group: "prompt"
	// replaces the node's instruction, "mask" is an edit's mask.
	Slot, Group string
	// Kind is "text", "image", "frame" (a region to picture), "node" (an
	// upstream node's current output) or "note" (a [[document]] to read).
	Kind   string
	Text   string
	FileID string
	Note   string
	Mask   bool
}

// ElementText is the text an element shows: its own or its bound label's.
func (s *Scene) ElementText(e *Element) string {
	if e == nil {
		return ""
	}
	if e.Kind == KindText {
		if e.OriginalText != "" {
			return e.OriginalText
		}
		return e.Text
	}
	if t := s.ElementByID(e.BoundTextID()); t != nil && !t.IsDeleted {
		return s.ElementText(t)
	}
	return ""
}

// WikiTarget is the document an element's link names, or "".
func WikiTarget(link string) string {
	link = strings.TrimSpace(link)
	if strings.HasPrefix(link, "[[") && strings.HasSuffix(link, "]]") {
		name := strings.TrimSuffix(strings.TrimPrefix(link, "[["), "]]")
		name, _, _ = strings.Cut(name, "|")
		return strings.TrimSpace(name)
	}
	return ""
}

// AIInputs are the inputs of a node, by its slots' order. Links to
// elements that are gone and text sources without text are left out.
func (s *Scene) AIInputs(id string) []AIInput {
	n := AINodeOf(s.ElementByID(id))
	if n == nil {
		return nil
	}
	var out []AIInput
	for _, sl := range AISlots(s.AIInputNode(n)) {
		if sl.Disabled {
			continue
		}
		from := s.AILinkSource(n, sl.Name)
		if from == nil || from.ID == id {
			continue
		}
		in := AIInput{From: from.ID, Slot: sl.Name, Group: sl.Group, Mask: sl.Group == "mask"}
		switch {
		case from.Kind == KindImage:
			// Imported picture nodes read the original asset even when only
			// the downstream node runs; they have no generated output history.
			in.Kind, in.FileID = "image", from.FileID
		case IsAINode(from):
			in.Kind = "node"
		case from.IsFrame():
			in.Kind, in.Text = "frame", s.frameText(from.ID)
		default:
			in.Kind, in.Text = "text", s.ElementText(from)
			if note := WikiTarget(from.Link); note != "" && strings.TrimSpace(in.Text) == "" {
				in.Kind, in.Note = "note", note
			}
		}
		if in.Kind == "text" && strings.TrimSpace(in.Text) == "" {
			continue
		}
		out = append(out, in)
	}
	return out
}

// AIHasImageInput reports whether node id has at least one live non-mask image
// input connected. Image generation nodes only default size and aspect ratio
// to "follow input image" when this is true.
func (s *Scene) AIHasImageInput(id string) bool {
	n := AINodeOf(s.ElementByID(id))
	if n == nil {
		return false
	}
	for _, sl := range AISlots(s.AIInputNode(n)) {
		if sl.Disabled || !AIValidConnection(AITypeImage, sl.Type) || sl.Group == "mask" {
			continue
		}
		if from := s.AILinkSource(n, sl.Name); from != nil && from.ID != id {
			return true
		}
	}
	return false
}

// frameText is the text inside a frame, top to bottom, as annotations for
// the picture of its region.
func (s *Scene) frameText(id string) string {
	type line struct {
		y, x float64
		text string
	}
	var lines []line
	for _, e := range s.Elements {
		if e.IsDeleted || e.FrameID != id || e.Kind == KindText && e.ContainerID != "" {
			continue
		}
		if t := strings.TrimSpace(s.ElementText(e)); t != "" {
			lines = append(lines, line{e.Y, e.X, t})
		}
	}
	slices.SortStableFunc(lines, func(a, b line) int {
		if a.y != b.y {
			if a.y < b.y {
				return -1
			}
			return 1
		}
		if a.x < b.x {
			return -1
		}
		if a.x > b.x {
			return 1
		}
		return 0
	})
	var out []string
	for _, l := range lines {
		out = append(out, l.text)
	}
	return strings.Join(out, "\n")
}

// AIDependencies are each node's upstream nodes.
func (s *Scene) AIDependencies() map[string][]string {
	deps := map[string][]string{}
	for _, e := range s.Elements {
		if !IsAINode(e) {
			continue
		}
		deps[e.ID] = nil
		n := AINodeOf(e)
		for _, sl := range AISlots(n) {
			if from := s.AILinkSource(n, sl.Name); IsAINode(from) && !slices.Contains(deps[e.ID], from.ID) {
				deps[e.ID] = append(deps[e.ID], from.ID)
			}
		}
	}
	return deps
}

// AIDownstream returns every downstream AI node ID reachable from startIDs,
// excluding startIDs themselves, in BFS order.
// Adapted from OpenTV's findDownstreamNodeIds (Apache-2.0).
func (s *Scene) AIDownstream(startIDs []string) []string {
	if len(startIDs) == 0 {
		return nil
	}
	outgoing := map[string][]string{}
	for _, e := range s.Elements {
		n := AINodeOf(e)
		if n == nil {
			continue
		}
		for _, sl := range AISlots(s.AIInputNode(n)) {
			if sl.Disabled {
				continue
			}
			if from := s.AILinkSource(n, sl.Name); from != nil && from.ID != e.ID {
				if !slices.Contains(outgoing[from.ID], e.ID) {
					outgoing[from.ID] = append(outgoing[from.ID], e.ID)
				}
			}
		}
	}
	visited := make(map[string]bool, len(startIDs))
	queue := make([]string, 0, len(startIDs))
	for _, id := range startIDs {
		if id != "" && !visited[id] {
			visited[id] = true
			queue = append(queue, id)
		}
	}
	var downstream []string
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		for _, next := range outgoing[cur] {
			if !visited[next] {
				visited[next] = true
				downstream = append(downstream, next)
				queue = append(queue, next)
			}
		}
	}
	return downstream
}

// MarkAIDownstreamStale marks completed downstream AI nodes reachable from
// changedIDs (and optionally targetIDs themselves when includeSelf is true)
// as stale so the user can see and re-run outdated outputs.
// Adapted from OpenTV's markDownstreamStale / markInputsStale (Apache-2.0).
func (s *Scene) MarkAIDownstreamStale(changedIDs []string, includeSelf bool, reason string) []string {
	var targets []string
	if includeSelf {
		targets = append(targets, changedIDs...)
	}
	targets = append(targets, s.AIDownstream(changedIDs)...)
	if len(targets) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(targets))
	var staleIDs []string
	for _, id := range targets {
		if seen[id] {
			continue
		}
		seen[id] = true
		e := s.ElementByID(id)
		n := AINodeOf(e)
		if n == nil || len(n.Outputs) == 0 || n.Role == AIImageInput || n.Role == AI3DInput || n.Role == AICompare || n.Role == AIModel || n.Role == AILoRA {
			continue
		}
		staleIDs = append(staleIDs, id)
		if n.Stale && n.StaleReason == reason {
			continue
		}
		next := *n
		next.Stale = true
		next.StaleReason = reason
		_ = SetAINode(e, &next)
	}
	return staleIDs
}

// MarkAIImageDownstreamStale marks downstream nodes that consume sourceID as
// an image input (not raw 3D geometry) as stale, along with their descendants.
func (s *Scene) MarkAIImageDownstreamStale(sourceID, reason string) []string {
	if sourceID == "" {
		return nil
	}
	var direct []string
	for _, e := range s.Elements {
		n := AINodeOf(e)
		if n == nil || e.ID == sourceID {
			continue
		}
		for _, sl := range AISlots(s.AIInputNode(n)) {
			if sl.Disabled || sl.Group == "model3d" || !AIValidConnection(AITypeImage, sl.Type) {
				continue
			}
			if from := s.AILinkSource(n, sl.Name); from != nil && from.ID == sourceID {
				direct = append(direct, e.ID)
				break
			}
		}
	}
	if len(direct) == 0 {
		return nil
	}
	return s.MarkAIDownstreamStale(direct, true, reason)
}

// AIStaleNodeIDs returns the IDs of all AI nodes with stale completed outputs.
func (s *Scene) AIStaleNodeIDs() []string {
	var out []string
	for _, e := range s.Elements {
		if n := AINodeOf(e); n != nil && n.Stale && len(n.Outputs) > 0 {
			out = append(out, e.ID)
		}
	}
	return out
}

// AIQuickSpawnPosition computes a non-overlapping canvas position to the right
// (downstream) or left (upstream) of anchor for a newly spawned node.
// Adapted from OpenTV's computeQuickSpawnPosition (Apache-2.0).
func (s *Scene) AIQuickSpawnPosition(anchor *Element, downstream bool, w, h float64) Point {
	const (
		gapX = 110.0
		padX = 24.0
		gapY = 48.0
	)
	if anchor == nil {
		return Point{}
	}
	cx := math.Round(anchor.X + anchor.W + gapX)
	if !downstream {
		cx = math.Round(anchor.X - w - gapX)
	}
	cy := math.Round(anchor.Y)
	maxIter := len(s.Elements) + 1
	for range maxIter {
		nextY := math.Inf(-1)
		for _, e := range s.Elements {
			if e == nil || e.IsDeleted || e.ID == anchor.ID || e.IsLinear() || (e.Kind == KindText && e.ContainerID != "") {
				continue
			}
			box := ElementBounds(e)
			if cx < box.X+box.W+padX && box.X < cx+w+padX && cy < box.Y+box.H+gapY && box.Y < cy+h+gapY {
				pushY := math.Round(box.Y + box.H + gapY)
				if pushY > nextY {
					nextY = pushY
				}
			}
		}
		if math.IsInf(nextY, -1) {
			break
		}
		cy = math.Max(cy+1, nextY)
	}
	return Point{cx, cy}
}

// AIBranchNode creates an A/B comparison sibling of sourceID right below it,
// preserving all incoming links and generation parameters while clearing outputs.
// Adapted from OpenTV's branchNode workflow (Apache-2.0).
func (s *Scene) AIBranchNode(sourceID, titleSuffix string) *Element {
	src := s.ElementByID(sourceID)
	n := AINodeOf(src)
	if src == nil || n == nil || src.Locked {
		return nil
	}
	clone := src.Clone()
	clone.ID = NewID()
	clone.GroupIDs = nil
	clone.BoundElements = nil
	clone.Locked = false
	const gapY = 48.0
	cy := math.Round(src.Y + src.H + gapY)
	for range len(s.Elements) + 1 {
		nextY := math.Inf(-1)
		for _, e := range s.Elements {
			if e == nil || e.IsDeleted || e.IsLinear() || (e.Kind == KindText && e.ContainerID != "") {
				continue
			}
			box := ElementBounds(e)
			if clone.X < box.X+box.W+24 && box.X < clone.X+clone.W+24 && cy < box.Y+box.H+gapY && box.Y < cy+clone.H+gapY {
				pushY := math.Round(box.Y + box.H + gapY)
				if pushY > nextY {
					nextY = pushY
				}
			}
		}
		if math.IsInf(nextY, -1) {
			break
		}
		cy = math.Max(cy+1, nextY)
	}
	clone.Y = cy
	next := *n
	next.Links = slices.Clone(n.Links)
	next.Outputs = nil
	next.Current = 0
	next.InputHash = ""
	next.Stale = false
	next.StaleReason = ""
	next.Error = ""
	next.Runs = 0
	next.Task3D = nil
	next.Checkpoint = nil
	if titleSuffix != "" {
		if next.Title != "" {
			next.Title = next.Title + " · " + titleSuffix
		}
	}
	if err := SetAINode(clone, &next); err != nil {
		return nil
	}
	s.Elements = append(s.Elements, clone)
	return clone
}

// ErrAICycle is a set of nodes that feed each other.
var ErrAICycle = fmt.Errorf("whiteboard: AI nodes form a cycle")

// AIPlan orders the nodes to run: targets (all nodes when empty), with
// their upstream nodes when upstream is set, every node after the nodes it
// reads. A cycle among them is an error naming no order.
func (s *Scene) AIPlan(targets []string, upstream bool) ([]string, map[string][]string, error) {
	deps := s.AIDependencies()
	want := map[string]bool{}
	if len(targets) == 0 {
		for id := range deps {
			want[id] = true
		}
	}
	var visit func(string)
	visit = func(id string) {
		if want[id] {
			return
		}
		want[id] = true
		if upstream {
			for _, d := range deps[id] {
				visit(d)
			}
		}
	}
	for _, id := range targets {
		if _, ok := deps[id]; ok {
			visit(id)
		}
	}
	// Kahn's algorithm in scene order, so equal ranks keep a stable order.
	indegree := map[string]int{}
	for id := range want {
		for _, d := range deps[id] {
			if want[d] {
				indegree[id]++
			}
		}
	}
	var order []string
	done := map[string]bool{}
	for len(order) < len(want) {
		progressed := false
		for _, e := range s.Elements {
			id := e.ID
			if !want[id] || done[id] || indegree[id] > 0 {
				continue
			}
			done[id] = true
			order = append(order, id)
			progressed = true
			for other := range want {
				if slices.Contains(deps[other], id) {
					indegree[other]--
				}
			}
		}
		if !progressed {
			return nil, nil, ErrAICycle
		}
	}
	plan := map[string][]string{}
	for _, id := range order {
		for _, d := range deps[id] {
			if want[d] {
				plan[id] = append(plan[id], d)
			}
		}
	}
	return order, plan, nil
}

func (node *AINode) ModelScript() string {
	switch node.Role {
	case AIThree3D:
		return node.Params.Three.Script
	case AIBob3D:
		return node.Params.Bob.Script
	case AISculta3D:
		return node.Params.Sculta.Script
	}
	return ""
}

func (node *AINode) SetModelScript(script string) {
	switch node.Role {
	case AIThree3D:
		node.Params.Three.Script = script
	case AIBob3D:
		node.Params.Bob.Script = script
	case AISculta3D:
		node.Params.Sculta.Script = script
	}
}

func (node *AINode) ModelScriptExt() string {
	if node.Role == AIThree3D {
		return ".js"
	}
	return ".pipe"
}

// AIHash identifies a run's inputs: the node's settings and each input's
// content digest. A node whose hash is unchanged and has an output is not
// run again unless forced.
func AIHash(n *AINode, inputs []string) string {
	h := sha256.New()
	params := n.Params
	params.AutoSpread, params.ReferenceVoice, params.TextHeight = false, "", 0
	params.Preview3D = nil
	params.Bob.Report = ""
	cfg, _ := json.Marshal(struct {
		Role                           AIRole
		Connection, Model, Instruction string
		Note                           string
		Params                         AIParams
	}{n.Role, n.Connection, n.Model, n.Instruction, n.Note, params})
	h.Write(cfg)
	for _, in := range inputs {
		h.Write([]byte{0})
		h.Write([]byte(in))
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// ConcatTemplate fills a concat node's template with its text inputs.
func ConcatTemplate(template string, texts []string) string {
	if strings.TrimSpace(template) == "" {
		template = "{all}"
	}
	// One pass, so an input that contains "{2}" is not filled again.
	pairs := []string{"{all}", strings.Join(texts, "\n")}
	for i, t := range texts {
		pairs = append(pairs, fmt.Sprintf("{%d}", i+1), t)
	}
	out := strings.NewReplacer(pairs...).Replace(template)
	return out
}
