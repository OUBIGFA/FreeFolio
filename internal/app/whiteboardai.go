package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/mosstts"
	"github.com/OUBIGFA/FreeFolio/internal/svgasset"
	"path"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

// whiteboardAIHost is what whiteboard AI nodes need from the window: model
// services, local resources, image windows and attachments.
type whiteboardAIHost interface {
	backgroundResult(func() func())
	boardChanged(*document)
	boardOptionsWith(theme *ui.Theme, d *document) editor.BoardOptions
	chatGPT() *chatGPTState
	configDir() string
	filePicker() func(done func(paths []string))
	findNamedFrom(id, name string) (*space.Space, string, bool)
	imageWindows() *boardImageFeature
	modelWindows() *model3DFeature
	notify(format string, args ...any)
	optionalResources() *resourceState
	pickBoardNodeImage(d *document, nodeID string)
	preferences() *prefs.Prefs
	providerFactory() func(agent.Settings) agent.Provider
	readAIKeys() (aiKeyring, error)
	savePrefs()
	trashItem(p string) error
	voiceLibrary() *voiceLibraryState
	window() *mygo.Window
	writeAssetFor(d *document, dir, name string, data []byte) (string, error)
}

// whiteboardAIFeature runs whiteboard AI nodes and lists their models.
type whiteboardAIFeature struct {
	host       whiteboardAIHost
	runHistory *boardAIRunHistoryStore
}

// The whiteboard's AI nodes run on OneBot's connections: the same
// providers, keys, ChatGPT sign-ins and enabled models, never a separate
// configuration. Which model a node uses is the whiteboard's own choice,
// and OneBot's chat and image models are OneBot's: choosing one on either
// side never changes the other. Generated pictures and videos are attachments of the
// board, written with the space's attachment rules.

const boardAISystem = "You are OneBot working inside the user's FreeFolio whiteboard. The user's instruction comes first, then the inputs connected to this node, in order. Answer with the requested content only, without preamble or commentary. Use the language of the instruction unless asked otherwise."

// boardAIModels lists the enabled models able to run a node of the role.
func (wa *whiteboardAIFeature) boardAIModels(role whiteboard.AIRole) (out []editor.BoardAIModel) {
	if role == whiteboard.AIOutpaint || role == whiteboard.AIReframe {
		return wa.boardAIModels(whiteboard.AIImage)
	}
	if role == whiteboard.AIPromptRefine {
		return wa.boardAIModels(whiteboard.AIText)
	}
	if role == whiteboard.AICrop || role == whiteboard.AIResize || role == whiteboard.AIAdjust || role == whiteboard.AIComposite {
		return nil
	}
	wa.host.optionalResources().ensureResourcesInspected()
	defer func() {
		for i := range out {
			out[i] = wa.boardModelAvailability(out[i])
		}
		if role == whiteboard.AIThree3D {
			pack, supported := localresource.ThreePack()
			for index := range out {
				if !supported {
					out[index].Unavailable = i18n.T("此平台暂不支持 Three.js 建模")
				} else if !wa.host.optionalResources().installed[pack.ID] {
					out[index].NeedsDownload = true
					out[index].Unavailable = i18n.T("请在设置的可选资源中下载 Three.js")
				}
			}
		}
		if role == whiteboard.AISculta3D {
			pack, supported := localresource.ScultaPack()
			for index := range out {
				if !supported {
					out[index].Unavailable = i18n.T("此平台暂不支持 Sculta 建模")
				} else if !wa.host.optionalResources().installed[pack.ID] {
					out[index].NeedsDownload = true
					out[index].Unavailable = i18n.T("请在设置的可选资源中下载 Sculta")
				}
			}
		}
		if role == whiteboard.AIBob3D {
			root := wa.host.optionalResources().resourceDirectory()
			supported, ready := bobEngineInstalled(root, wa.host.optionalResources().installed)
			for i := range out {
				if !supported {
					out[i].Unavailable = i18n.T("此平台暂不支持 Bob 3D 建模")
				} else if !ready {
					out[i].NeedsDownload = true
					out[i].Unavailable = i18n.T("请在设置的可选资源中下载 Bob 引擎")
				}
			}
		}
	}()
	if role == whiteboard.AIModel {
		wa.host.optionalResources().ensureResourcesInspected()
		for _, p := range localresource.ComfyPacks {
			connection := ""
			if p.Kind == "zimage" {
				connection = "comfyui-zimage"
			} else if p.Kind == "qwen-image" {
				connection = "comfyui-qwen-image"
			} else {
				continue
			}
			out = append(out, editor.BoardAIModel{Connection: connection, ConnectionName: "ComfyUI", Model: p.ModelID, Name: p.Name, Local: true, NeedsDownload: !wa.host.optionalResources().installed[p.ID]})
		}
		return out
	}
	if role == whiteboard.AILoRA {
		for _, preset := range wa.boardEnhancementPresets() {
			if preset.Model.BaseModel != "" {
				out = append(out, preset.Model)
			}
		}
		return out
	}
	if role == whiteboard.AICutout {
		for _, model := range localresource.Models {
			out = append(out, editor.BoardAIModel{Connection: "local", Model: model.ID, Name: model.Name})
		}
		wa.host.optionalResources().ensureResourcesInspected()
		caps := wa.host.optionalResources().comfyCaps
		for _, pack := range localresource.ComfyPacks {
			installed := wa.host.optionalResources().installed[pack.ID]
			switch pack.Kind {
			case "rmbg3":
				if installed || (caps != nil && caps.RMBG3Native && len(caps.RMBG3Models) > 0) {
					out = append(out, editor.BoardAIModel{Connection: "comfyui-rmbg3", ConnectionName: "ComfyUI", Model: pack.ModelID, Name: pack.Name})
				}
			case "sa2va":
				if installed || (caps != nil && caps.Sa2VANode != "") {
					out = append(out, editor.BoardAIModel{Connection: "comfyui-sa2va", ConnectionName: "ComfyUI", Model: pack.ModelID, Name: pack.Name})
				}
			}
		}
		if caps != nil {
			for _, model := range caps.CutoutModels {
				out = append(out, editor.BoardAIModel{Connection: "comfyui", ConnectionName: "ComfyUI", Model: model, Name: model})
			}
		}
		return out
	}
	if role == whiteboard.AIRetopo {
		return []editor.BoardAIModel{
			{Connection: "local-remesh", Model: "autoremesher", Name: "AutoRemesher", Local: true},
			{Connection: "local-remesh", Model: "openclare", Name: "openclare", Local: true},
		}
	}
	if role == whiteboard.AIUpscale {
		for _, model := range localresource.UpscaleModels {
			label := model.Name
			switch model.ID {
			case "realesrgan-x4plus":
				label = model.Name + " · " + i18n.T("通用写实")
			case "realesrgan-x4plus-anime":
				label = model.Name + " · " + i18n.T("动漫插画")
			}
			out = append(out, editor.BoardAIModel{Connection: "local-ncnn", Model: model.ID, Name: label})
		}
		wa.host.optionalResources().ensureResourcesInspected()
		caps := wa.host.optionalResources().comfyCaps
		for _, pack := range localresource.ComfyPacks {
			if pack.Kind == "seedvr2" && (wa.host.optionalResources().installed[pack.ID] || (caps != nil && caps.SeedVR2Native && slices.Contains(caps.SeedVR2Models, path.Base(pack.Files[0].RelPath)))) {
				out = append(out, editor.BoardAIModel{
					Connection:     "comfyui-seedvr2",
					ConnectionName: "ComfyUI",
					Model:          pack.ModelID,
					Name:           pack.Name + " · " + i18n.T("重绘放大"),
				})
			}
		}
		if caps != nil {
			for _, model := range caps.UpscaleModels {
				out = append(out, editor.BoardAIModel{Connection: "comfyui", ConnectionName: "ComfyUI", Model: model, Name: model})
			}
		}
		for _, preset := range wa.boardEnhancementPresets() {
			if preset.Role != role {
				continue
			}
			found := false
			for _, m := range out {
				if m.Connection == preset.Model.Connection && m.Model == preset.Model.Model {
					found = true
					break
				}
			}
			if !found {
				out = append(out, preset.Model)
			}
		}
		return out
	}
	if role == whiteboard.AIImage || role == whiteboard.AIEnhance {
		wa.host.optionalResources().ensureResourcesInspected()
		caps := wa.host.optionalResources().comfyCaps
		for _, pack := range localresource.ComfyPacks {
			installed := wa.host.optionalResources().installed[pack.ID]
			switch pack.Kind {
			case "zimage":
				if role == whiteboard.AIImage && (installed || (caps != nil && (caps.ZImageNative || pack.ID == "z-image-gguf-q8" && caps.ZImageGGUF) && len(caps.ZImageModels) > 0)) {
					out = append(out, editor.BoardAIModel{Connection: "comfyui-zimage", ConnectionName: "ComfyUI", Model: pack.ModelID, Name: pack.Name, DefaultSize: "1024x1024", DefaultAspectRatio: "1:1"})
				}
			case "qwen-image":
				native := caps != nil && ((pack.ID == "qwen-image-2.1-turbo-int8" && caps.QwenImageNative) || (pack.ID == "qwen-image-2.1-int8" && caps.QwenImageBaseNative))
				if installed || (native && slices.Contains(caps.QwenImageModels, path.Base(pack.Files[0].RelPath))) {
					out = append(out, editor.BoardAIModel{Connection: "comfyui-qwen-image", ConnectionName: "ComfyUI", Model: pack.ModelID, Name: pack.Name, DefaultSize: "1024x1024", DefaultAspectRatio: "1:1"})
				}
			}
		}
	}
	for _, c := range wa.host.preferences().AI.Connections {
		for _, m := range c.Models {
			if !m.Enabled {
				continue
			}
			ok := false
			// A gateway's image and video models may use its media protocol.
			protocol := c.ProtocolFor(m.ID)
			switch role {
			case whiteboard.AIText, whiteboard.AIBob3D, whiteboard.AIThree3D, whiteboard.AISculta3D:
				ok = !c.GenerationOnly(m.ID)
			case whiteboard.AIImage:
				ok = agent.SupportsMedia(protocol, c.Vendor, m.Capabilities, agent.MediaImage)
			case whiteboard.AI3D:
				ok = c.Protocol == agent.Hunyuan3D && m.ID == "hy-3d-3.6"
			case whiteboard.AIVideo:
				ok = agent.SupportsMedia(protocol, c.Vendor, m.Capabilities, agent.MediaVideo)
			}
			if ok {
				item := editor.BoardAIModel{Connection: c.ID, ConnectionName: c.Name, Model: m.ID, Name: m.Name}
				// Ollama can also point to a remote host; only a loopback
				// Ollama connection identifies a model on this computer.
				if role == whiteboard.AIText || role == whiteboard.AIBob3D || role == whiteboard.AIThree3D || role == whiteboard.AISculta3D {
					item.TextControls = agent.NodeParameters(protocol, c.Vendor, m.ID, m.Capabilities, c.Parameters)
				}
				item.Local = c.Protocol == agent.Ollama && agent.IsLocal(c.BaseURL)
				if role == whiteboard.AIImage {
					item.DefaultSize, item.DefaultAspectRatio = agent.DefaultImageSizing(protocol, c.Vendor, m.ID)
					if c.Protocol == agent.Gemini && !strings.HasPrefix(strings.TrimPrefix(m.ID, "models/"), "imagen") {
						item.ImageSizes = agent.GeminiImageSizes(m.ID)
					}
				}
				out = append(out, item)
			}
		}
	}
	for _, preset := range wa.boardEnhancementPresets() {
		if preset.Role == role {
			out = append(out, preset.Model)
		}
	}
	if role == whiteboard.AIThree3D {
		out = append(out, editor.BoardAIModel{Connection: "local-threejs", ConnectionName: "Three.js", Model: "threejs", Name: i18n.T("仅运行脚本"), Local: true})
	}
	if role == whiteboard.AIBob3D {
		out = append(out, editor.BoardAIModel{
			Connection:     "local-bob",
			ConnectionName: "Bob",
			Model:          "bob-script",
			Name:           i18n.T("仅运行脚本"),
			Local:          true,
		})
	}
	return out
}

func (wa *whiteboardAIFeature) boardAIDefault(role whiteboard.AIRole) editor.BoardAIModel {
	models := wa.boardAIModels(role)
	if role == whiteboard.AIThree3D || role == whiteboard.AIBob3D {
		for _, entry := range models {
			if entry.Connection == "local-threejs" || entry.Connection == "local-bob" {
				return entry
			}
		}
	}
	if ref, ok := wa.host.preferences().AI.Whiteboard[string(role)]; ok {
		for _, m := range models {
			if m.Connection == ref.Connection && m.Model == ref.Model && !m.NeedsDownload && m.Unavailable == "" {
				return m
			}
		}
	}
	for _, model := range models {
		if !model.NeedsDownload && model.Unavailable == "" && (!(role == whiteboard.AIImage || role == whiteboard.AIEnhance) || model.BaseModel == "") {
			return model
		}
	}
	return editor.BoardAIModel{}
}

func (wa *whiteboardAIFeature) rememberBoardAIModel(role whiteboard.AIRole, m editor.BoardAIModel) {
	if wa.host.preferences().AI.Whiteboard == nil {
		wa.host.preferences().AI.Whiteboard = map[string]prefs.AIModelRef{}
	}
	wa.host.preferences().AI.Whiteboard[string(role)] = prefs.AIModelRef{Connection: m.Connection, Model: m.Model}
	wa.host.savePrefs()
}

// connectionSettings are the settings of a connection and model, as
// qaSettings makes them for OneBot's current one.
func (wa *whiteboardAIFeature) connectionSettings(c *prefs.AIConnection, model string, keys map[string][]string) agent.Settings {
	s := agent.Settings{ConnectionID: c.ID, BaseURL: strings.TrimSpace(c.BaseURL), Model: model, KeyStrategy: c.KeyStrategy, Protocol: c.ProtocolFor(model), Vendor: c.Vendor, Parameters: c.Parameters}
	if c.Protocol == agent.ChatGPT {
		wa.host.chatGPT().ensureChatGPT()
		s.Vendor, s.BaseURL = "chatgpt", "https://api.openai.com/v1"
		if session, ok := wa.host.chatGPT().sessions[c.ID]; ok && (session.Sharing || session.Pending) {
			s.TokenSource = wa.host.chatGPT().client.Source(c.ID)
		}
	} else {
		s.APIKeys = slices.Clone(keys[c.ID])
		if len(s.APIKeys) > 0 {
			s.APIKey = s.APIKeys[0]
		}
	}
	if c.Parameters.Temperature != nil {
		v := *c.Parameters.Temperature
		s.Parameters.Temperature = &v
	}
	for _, m := range c.Models {
		if m.ID == model {
			s.Capabilities = m.Capabilities
		}
	}
	return s
}

// boardAI lends a board document OneBot's connections.
func (wa *whiteboardAIFeature) boardAI(d *document) *editor.BoardAI {
	full := func(ref string) (string, error) { return boardAttachmentPath(d, ref) }
	read := func(rel string) ([]byte, error) {
		f, err := full(rel)
		if err != nil {
			return nil, err
		}
		return readBoardBytes(f, 256<<20)
	}
	ai := &editor.BoardAI{NativeSpecs: func() localresource.ComfyInputSpecs {
		caps := wa.host.optionalResources().comfyCaps
		if caps != nil {
			return caps.InputSpecs
		}
		return nil
	}, Models: wa.boardAIModels, Unavailable: wa.boardRoleUnavailable, Presets: wa.boardEnhancementPresets, Default: wa.boardAIDefault, Remember: wa.rememberBoardAIModel, ReadFile: read}
	ai.Open3D = func(rel string) { wa.host.modelWindows().open(rel, func() ([]byte, error) { return read(rel) }) }
	ai.Save3D = func(rel string) { wa.save3DAsset(rel, read) }
	ai.SaveModelScript = wa.saveModelScript
	ai.ImportModelScript = wa.importModelScript
	ai.Import3D = func(at whiteboard.Point) { wa.pickBoard3D(d, "", at) }
	ai.Replace3D = func(nodeID string) { wa.pickBoard3D(d, nodeID, whiteboard.Point{}) }
	ai.PickReferenceAudio = func(nodeID string) { wa.pickReferenceAudio(d, nodeID) }
	wa.wireVoices(d, ai)
	ai.CopySVG = func(rel string, done func(string, error)) { wa.copySVG(d, rel, read, done) }
	ai.ReplaceImage = func(nodeID string) { wa.host.pickBoardNodeImage(d, nodeID) }
	ai.OpenImage = func(id string, edit bool) { wa.host.imageWindows().openBoardImage(d, id, edit) }
	ai.OpenHistoryImage = func(id string, index int) { wa.host.imageWindows().openBoardImageAt(d, id, false, index) }
	ai.SaveImage = func(rel string) {
		wa.host.imageWindows().saveBoardImageAs(wa.host.window(), rel, read, func(err error) {
			if err != nil {
				wa.host.notify("另存为失败；%v", err)
			}
		})
	}
	ai.Prepare = func() (*editor.BoardAIRunner, error) { return wa.boardAIRunner(d) }
	ai.LoadRunHistory = func() []editor.BoardAIRunRecord { return wa.loadBoardAIRunHistory(d) }
	ai.SaveRunHistory = func(records []editor.BoardAIRunRecord) { wa.saveBoardAIRunHistory(d, records) }
	ai.OpenFile = func(rel string) {
		if f, err := full(rel); err == nil {
			if knownAttachment(d.space, f) && !isImage(f) && !isVideoFile(f) {
				mygo.Shell.ShowItemInFolder(f)
			} else {
				mygo.Shell.OpenPath(f)
			}
		}
	}
	ai.OpenVideo = func(rel string) (*ui.VideoPlayer, error) {
		f, err := full(rel)
		if err != nil {
			return nil, err
		}
		return video.Open(f)
	}
	if wa.host.window() != nil {
		ai.ImportCanvas = func(done func([]byte, error)) {
			win := wa.host.window()
			go func() {
				files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: i18n.T("导入 JSON Canvas"), Filters: []mygo.FileFilter{{Name: "JSON Canvas", Extensions: []string{"canvas"}}}})
				if err != nil || len(files) == 0 {
					return
				}
				data, err := readBoardBytes(files[0], whiteboard.MaxSceneBytes)
				win.Update(func() { done(data, err) })
			}()
		}
	}
	return ai
}

// boardAIRunner captures the settings and credentials of every connection
// on the main thread; the runner's calls then run off it.
func (wa *whiteboardAIFeature) boardAIRunner(d *document) (*editor.BoardAIRunner, error) {
	keyring, keyErr := wa.host.readAIKeys()
	settings := map[string]agent.Settings{}
	for i := range wa.host.preferences().AI.Connections {
		c := &wa.host.preferences().AI.Connections[i]
		for _, m := range c.Models {
			settings[c.ID+"\x00"+m.ID] = wa.connectionSettings(c, m.ID, keyring.ActiveKeys())
		}
	}
	find := func(n whiteboard.AINode) (agent.Settings, error) {
		if keyErr != nil {
			return agent.Settings{}, keyErr
		}
		s, ok := settings[n.Connection+"\x00"+n.Model]
		if !ok {
			return s, errors.New(i18n.T("节点的模型已不在 OneBot 设置中，请重新选择"))
		}
		return s, nil
	}
	providerFor := wa.host.providerFactory()
	sp, rel := d.space, d.rel
	post := func(fn func()) { fn() }
	if wa.host.window() != nil {
		post = wa.host.window().Update
	}
	r := &editor.BoardAIRunner{}
	autoCompact := wa.host.preferences().AI.AutoCompact
	r.Text = func(ctx context.Context, job editor.BoardAIJob) (string, error) {
		s, err := find(job.Node)
		if err != nil {
			return "", err
		}
		if s.Protocol == agent.Media {
			return "", errors.New(i18n.T("图像/视频供应商不能生成文字，请为文本节点选择对话模型"))
		}
		s, err = s.WithNodeParameters(job.Node.Params.Native)
		if err != nil {
			return "", err
		}
		var provider agent.Provider = s.NewProvider()
		if providerFor != nil {
			provider = providerFor(s)
		}
		msg := agent.Message{Role: agent.User, Text: job.Prompt}
		for _, img := range job.Images {
			msg.Parts = append(msg.Parts, agent.ContentPart{Type: "image", MIME: img.MIME, Data: "data:" + img.MIME + ";base64," + base64.StdEncoding.EncodeToString(img.Data), Name: img.Label})
		}
		history := []agent.Message{msg}
		if job.Resume && job.Node.Checkpoint.HasProgress() && job.Node.Role != whiteboard.AIThree3D && job.Node.Role != whiteboard.AISculta3D {
			if saved := agentMessagesFromCheckpoint(job.Node.Checkpoint.History); len(saved) > 0 {
				history = saved
			}
			if strings.TrimSpace(job.Node.Checkpoint.PartialText) != "" {
				if len(history) == 0 || history[len(history)-1].Role != agent.Assistant {
					history = append(history, agent.Message{Role: agent.Assistant, Text: job.Node.Checkpoint.PartialText})
				}
			}
			history = append(history, agent.Message{Role: agent.User, Text: "Continue immediately from where the previous response stopped without repeating text already written."})
		}
		system := boardAISystem
		if job.Node.Role == whiteboard.AIThree3D {
			system = threeModelSystem
		} else if job.Node.Role == whiteboard.AISculta3D {
			system = "Generate complete Sculta-Pipe parametric CAD models from the user's modeling request. Follow the official Sculta specification supplied in the request. Return the complete model source for local validation."
		}
		maxOut := effectiveMaxOutput(s)
		ag := &agent.Agent{
			Provider:         provider,
			System:           system,
			Retries:          2,
			EmptyRetries:     1,
			SelfHeal:         true,
			ContextWindow:    s.Capabilities.Context,
			MaxOutputTokens:  maxOut,
			MaxContinuations: 3,
			Compaction:       agent.CompactionConfig{Enabled: autoCompact, ContextWindow: s.Capabilities.Context, MaxOutputTokens: maxOut},
		}
		res, err := ag.RunSession(ctx, history, job.OnEvent)
		if err != nil {
			partial := strings.TrimSpace(res.Partial.Text)
			if partial == "" {
				partial = strings.TrimSpace(res.CombinedText)
			}
			if job.Checkpoint != nil && (partial != "" || len(res.History) > 0) {
				saved := agent.NeutralHistory(res.History)
				if partial != "" && (len(saved) == 0 || saved[len(saved)-1].Role != agent.Assistant) {
					saved = append(saved, agent.Message{Role: agent.Assistant, Text: partial})
				}
				reason := err.Error()
				if ctx.Err() != nil {
					reason = "canceled"
				}
				job.Checkpoint(whiteboard.AICheckpoint{
					PartialText: partial,
					History:     checkpointMessagesFromAgent(saved),
					Stage:       "text",
					Step:        res.Steps,
					Reason:      reason,
				})
			}
			return "", err
		}
		finalText := res.FinalText()
		if job.Resume && job.Node.Checkpoint.HasProgress() && job.Node.Role != whiteboard.AIThree3D && job.Node.Role != whiteboard.AISculta3D && strings.TrimSpace(job.Node.Checkpoint.PartialText) != "" {
			prefix := job.Node.Checkpoint.PartialText
			if !strings.HasPrefix(finalText, prefix) {
				finalText = prefix + finalText
			}
		}
		if strings.TrimSpace(finalText) == "" {
			return "", errors.New(i18n.T("服务没有返回结果"))
		}
		return finalText, nil
	}
	resourceDir := wa.host.optionalResources().resourceDirectory()
	comfyMgr := wa.host.optionalResources().comfyManager()
	comfyCfg := wa.host.optionalResources().comfyConfig()
	r.Media = func(ctx context.Context, job editor.BoardAIJob, progress func(string)) ([]editor.BoardAIMedia, error) {
		if job.Node.Role == whiteboard.AI3D {
			return wa.generate3D(ctx, d, job, progress, find, comfyMgr, comfyCfg)
		}
		if job.Node.Role == whiteboard.AIThree3D {
			return wa.runThree3D(ctx, d, job, progress, r, resourceDir)
		}
		if job.Node.Role == whiteboard.AISculta3D {
			return wa.runSculta(ctx, d, job, progress, r, resourceDir)
		}
		if job.Node.Role == whiteboard.AIBob3D {
			return wa.runBob3D(ctx, d, job, progress, find, providerFor, resourceDir)
		}
		if job.Node.Role == whiteboard.AIRetopo {
			return wa.remesh3D(ctx, d, job, progress, resourceDir)
		}
		if job.Node.Connection == "local-moss" {
			options, err := localresource.MossNativeOptions(job.Node.Params.Native)
			if err != nil {
				return nil, err
			}
			var seedBytes [8]byte
			_, _ = rand.Read(seedBytes[:])
			seed := binary.LittleEndian.Uint64(seedBytes[:])
			if job.Node.Params.Seed != nil {
				seed = uint64(*job.Node.Params.Seed)
			}
			if progress != nil {
				progress(i18n.T("正在本机生成"))
			}
			reference := job.Audio
			if len(reference) > 0 {
				reference, err = speechReferenceWAV(reference)
				if err != nil {
					return nil, err
				}
			}
			data, err := localresource.GenerateSpeech(ctx, resourceDir, mosstts.Request{Text: job.Prompt, Voice: job.Node.Params.Speaker, Reference: reference, Seed: seed, Options: options})
			if err != nil {
				return nil, err
			}
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			asset, err := wa.host.writeAssetFor(d, path.Dir(rel), "generated-speech.wav", data)
			if err != nil {
				return nil, err
			}
			return []editor.BoardAIMedia{{Output: whiteboard.AIOutput{Kind: "audio", Path: asset, MIME: "audio/wav"}, Data: data}}, nil
		}
		if job.Node.Role == whiteboard.AISVG {
			if job.Node.Connection != "comfyui-svg" || len(job.Images) != 1 {
				return nil, errors.New(i18n.T("请连接一张输入图片"))
			}
			data, err := comfyMgr.GenerateSVG(ctx, comfyCfg, job.Images[0].Data, boardComfyOptions(job.Node.Params))
			if err != nil {
				return nil, err
			}
			if err = svgasset.Validate(data); err != nil {
				return nil, err
			}
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			asset, err := wa.host.writeAssetFor(d, path.Dir(rel), "generated-vector.svg", data)
			if err != nil {
				return nil, err
			}
			return []editor.BoardAIMedia{{Output: whiteboard.AIOutput{Kind: "svg", Path: asset, MIME: "image/svg+xml"}, Data: data}}, nil
		}

		if job.Node.Connection == "comfyui-media" {
			if comfyCfg.Dir == "" && comfyCfg.URL == "" {
				return nil, errors.New(i18n.T("请先在设置的可选资源中配置 ComfyUI 目录或服务地址"))
			}
			pack, ok := localresource.ComfyPack(job.Node.Model)
			if !ok || (job.Node.Role == whiteboard.AIAudio) != strings.HasPrefix(pack.Kind, "audio-") || (job.Node.Role == whiteboard.AIVideo) != strings.HasPrefix(pack.Kind, "video-") {
				return nil, errors.New(i18n.T("模型与节点类型不匹配"))
			}
			p := job.Node.Params
			req := localresource.ComfyMediaRequest{Model: job.Node.Model, Prompt: job.Prompt, Lyrics: p.Lyrics, Speaker: p.Speaker, Language: p.Language, Seconds: p.Seconds, BPM: p.BPM, KeyScale: p.KeyScale, TimeSignature: p.TimeSignature, VoiceStyle: p.VoiceStyle, Size: p.Size, FPS: p.FPS, Options: boardComfyOptions(p)}
			if len(job.Images) > 1 {
				return nil, errors.New(i18n.T("请只连接一张首帧图片"))
			}
			if len(job.Images) == 1 {
				req.Image = job.Images[0].Data
			}
			if progress != nil {
				progress(i18n.T("正在本机生成"))
			}
			result, err := comfyMgr.GenerateLocalMedia(ctx, comfyCfg, req)
			if err != nil {
				return nil, err
			}
			kind, mime, ext := "audio", "audio/flac", ".flac"
			if job.Node.Role == whiteboard.AIVideo {
				kind, mime, ext = "video", "video/mp4", ".mp4"
			}
			if strings.ToLower(path.Ext(result.Filename)) != ext {
				return nil, errors.New(i18n.T("生成文件格式不正确"))
			}
			asset, err := wa.host.writeAssetFor(d, path.Dir(rel), "generated-"+kind+ext, result.Data)
			if err != nil {
				return nil, err
			}
			return []editor.BoardAIMedia{{Output: whiteboard.AIOutput{Kind: kind, Path: asset, MIME: mime, Prompt: job.Prompt}, Data: result.Data}}, nil
		}

		if job.Node.Role == whiteboard.AICutout {
			if len(job.Images) != 1 {
				return nil, errors.New(i18n.T("请连接一张输入图片"))
			}
			var data []byte
			var err error
			switch job.Node.Connection {
			case "comfyui-rmbg3":
				if comfyCfg.Dir == "" && comfyCfg.URL == "" {
					return nil, errors.New(i18n.T("请先在设置的可选资源中配置 ComfyUI 目录或服务地址"))
				}
				data, err = comfyMgr.CutoutRMBG3(ctx, comfyCfg, job.Prompt, job.Images[0].Data, boardComfyOptions(job.Node.Params))
			case "comfyui-sa2va":
				if comfyCfg.Dir == "" && comfyCfg.URL == "" {
					return nil, errors.New(i18n.T("请先在设置的可选资源中配置 ComfyUI 目录或服务地址"))
				}
				data, err = comfyMgr.CutoutSa2VA(ctx, comfyCfg, job.Node.Model, job.Prompt, job.Images[0].Data, boardComfyOptions(job.Node.Params))
			case "comfyui":
				if comfyCfg.Dir == "" && comfyCfg.URL == "" {
					return nil, errors.New(i18n.T("请先在设置的可选资源中配置 ComfyUI 目录或服务地址"))
				}
				data, err = comfyMgr.Cutout(ctx, comfyCfg, job.Node.Model, job.Images[0].Data, boardComfyOptions(job.Node.Params))
			default:
				model, ok := localresource.Model(job.Node.Model)
				engine, supported := localresource.Runtime()
				if !supported {
					return nil, errors.New(i18n.T("此平台暂不支持本地抠图"))
				}
				if !ok || !localresource.Present(resourceDir, model) || !localresource.Present(resourceDir, engine) {
					return nil, errors.New(i18n.T("请在设置的可选资源中下载抠图模型和运行库"))
				}
				data, err = localresource.Cutout(ctx, resourceDir, model.ID, job.Images[0].Data)
			}
			if err != nil {
				return nil, err
			}
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			url, err := wa.host.writeAssetFor(d, path.Dir(rel), "cutout.png", data)
			if err != nil {
				return nil, err
			}
			return []editor.BoardAIMedia{{Output: whiteboard.AIOutput{Kind: "image", Path: url, MIME: "image/png"}, Data: data}}, nil
		}
		if job.Node.Role == whiteboard.AICrop || job.Node.Role == whiteboard.AIResize || job.Node.Role == whiteboard.AIAdjust || job.Node.Role == whiteboard.AIComposite || (job.Node.Role == whiteboard.AIReframe && job.Node.Params.ReframeMode != "" && job.Node.Params.ReframeMode != "ai") {
			var data []byte
			var err error
			prefix := "image-op"
			switch job.Node.Role {
			case whiteboard.AICrop:
				prefix = "crop"
				data, err = runLocalCrop(job.Images[0].Data, job.Node.Params)
			case whiteboard.AIResize:
				prefix = "resize"
				data, err = runLocalResize(job.Images[0].Data, job.Node.Params)
			case whiteboard.AIAdjust:
				prefix = "adjust"
				data, err = runLocalAdjust(job.Images[0].Data, job.Node.Params)
			case whiteboard.AIComposite:
				prefix = "composite"
				raws := make([][]byte, len(job.Images))
				for i, im := range job.Images {
					raws[i] = im.Data
				}
				data, err = runLocalComposite(raws, job.Node.Params)
			case whiteboard.AIReframe:
				prefix = "reframe"
				data, err = runLocalReframe(job.Images[0].Data, job.Node.Params)
			}
			if err != nil {
				return nil, err
			}
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			url, err := wa.host.writeAssetFor(d, path.Dir(rel), prefix+".png", data)
			if err != nil {
				return nil, err
			}
			return []editor.BoardAIMedia{{Output: whiteboard.AIOutput{Kind: "image", Path: url, MIME: "image/png"}, Data: data}}, nil
		}
		if job.Node.Role == whiteboard.AIOutpaint || job.Node.Role == whiteboard.AIReframe {
			if len(job.Images) != 1 {
				return nil, errors.New(i18n.T("请连接一张输入图片"))
			}
			var canvasPNG, maskPNG []byte
			var err error
			var autoHint string
			if job.Node.Role == whiteboard.AIOutpaint {
				var summary string
				canvasPNG, maskPNG, summary, err = buildOutpaintCanvasAndMask(job.Images[0].Data, job.Node.Params)
				autoHint = fmt.Sprintf("Outpaint and seamlessly extend the image outward along the %s. Keep the original inner image content, lighting, colors, perspective, and style consistent with no visible seams.", summary)
			} else {
				aspect := job.Node.Params.AspectRatio
				if strings.TrimSpace(aspect) == "" {
					aspect = "16:9"
				}
				canvasPNG, maskPNG, err = buildReframeCanvasAndMask(job.Images[0].Data, aspect)
				autoHint = fmt.Sprintf("Reframe and seamlessly outpaint the image to fit the %s aspect ratio canvas. Preserve the original subject, lighting, perspective, and style while naturally filling the extended borders.", aspect)
			}
			if err != nil {
				return nil, err
			}
			job.Images = []editor.BoardAIImage{{MIME: "image/png", Data: canvasPNG}}
			job.Mask = &editor.BoardAIImage{MIME: "image/png", Data: maskPNG}
			if strings.TrimSpace(job.Prompt) != "" {
				job.Prompt = autoHint + "\n" + strings.TrimSpace(job.Prompt)
			} else {
				job.Prompt = autoHint
			}
		}
		if job.Node.Role == whiteboard.AIUpscale {
			if len(job.Images) != 1 {
				return nil, errors.New(i18n.T("请连接一张输入图片"))
			}
			var data []byte
			var err error
			switch job.Node.Connection {
			case "", "local-ncnn":
				model, ok := localresource.UpscaleModel(job.Node.Model)
				engine, supported := localresource.UpscaleRuntime()
				if !supported {
					return nil, errors.New(i18n.T("此平台暂不支持本地图片放大"))
				}
				if !ok || !localresource.Present(resourceDir, engine) {
					return nil, errors.New(i18n.T("请在设置的可选资源中下载图片放大资源"))
				}
				data, err = localresource.Upscale(ctx, resourceDir, model.ID, job.Node.Params.Scale, job.Images[0].Data, boardComfyOptions(job.Node.Params))
			case "comfyui-seedvr2":
				if comfyCfg.Dir == "" && comfyCfg.URL == "" {
					return nil, errors.New(i18n.T("请先在设置的可选资源中配置 ComfyUI 目录或服务地址"))
				}
				data, err = comfyMgr.UpscaleSeedVR2Model(ctx, comfyCfg, job.Node.Model, job.Node.Params.Scale, job.Images[0].Data, boardComfyOptions(job.Node.Params))
			case "comfyui":
				if comfyCfg.Dir == "" && comfyCfg.URL == "" {
					return nil, errors.New(i18n.T("请先在设置的可选资源中配置 ComfyUI 目录或服务地址"))
				}
				data, err = comfyMgr.Upscale(ctx, comfyCfg, job.Node.Model, job.Node.Params.Scale, job.Images[0].Data)
			default:
				return nil, errors.New(i18n.T("不支持的图片放大提供方"))
			}
			if err != nil {
				return nil, err
			}
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			url, err := wa.host.writeAssetFor(d, path.Dir(rel), "upscale.png", data)
			if err != nil {
				return nil, err
			}
			return []editor.BoardAIMedia{{Output: whiteboard.AIOutput{Kind: "image", Path: url, MIME: "image/png"}, Data: data}}, nil
		}
		if job.Node.Connection == "comfyui-ming" || job.Node.Connection == "comfyui-layers" {
			if comfyCfg.Dir == "" && comfyCfg.URL == "" {
				return nil, errors.New(i18n.T("请先配置 ComfyUI"))
			}
			if job.Node.Connection == "comfyui-layers" && job.Node.Role != whiteboard.AILayers || job.Node.Connection == "comfyui-ming" && job.Node.Role != whiteboard.AIImage {
				return nil, errors.New(i18n.T("所选本地模型不可用，请重新选择"))
			}
			if job.Mask != nil {
				return nil, errors.New(i18n.T("此模型不支持遮罩"))
			}
			p := job.Node.Params
			req := localresource.DesignRequest{Model: job.Node.Model, Prompt: job.Prompt, Size: p.Size, AspectRatio: p.AspectRatio, Count: p.Count, Layers: p.Layers, Resolution: p.LayerResolution, Options: boardComfyOptions(p)}
			for _, img := range job.Images {
				req.Images = append(req.Images, img.Data)
			}
			imgs, err := comfyMgr.GenerateDesign(ctx, comfyCfg, req)
			if err != nil {
				return nil, err
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			out := make([]editor.BoardAIMedia, 0, len(imgs))
			for i, data := range imgs {
				name := fmt.Sprintf("design-%d.png", i+1)
				if job.Node.Role == whiteboard.AILayers {
					name = fmt.Sprintf("layer-%02d.png", i+1)
				}
				url, err := wa.host.writeAssetFor(d, path.Dir(rel), name, data)
				if err != nil {
					return nil, err
				}
				out = append(out, editor.BoardAIMedia{Output: whiteboard.AIOutput{Kind: "image", Path: url, MIME: "image/png"}, Data: data})
			}
			return out, nil
		}
		if job.Node.ImageHistory() && (job.Node.Connection == "comfyui-zimage" || job.Node.Connection == "comfyui-qwen-image") {
			if job.Node.Model == "qwen-detail" {
				return nil, errors.New(i18n.T("Detail Enhancer 已移除，请选择其他 LoRA"))
			}
			if comfyCfg.Dir == "" && comfyCfg.URL == "" {
				return nil, errors.New(i18n.T("请先在设置的可选资源中配置 ComfyUI 目录或服务地址"))
			}
			p := job.Node.Params
			req := localresource.ComfyImageRequest{
				Prompt:      job.Prompt,
				Size:        p.Size,
				AspectRatio: p.AspectRatio,
				Count:       p.Count,
				Options:     boardComfyOptions(p),
			}
			if pack, ok := localresource.ComfyPackByModel(job.Node.Model); ok && pack.BaseModel != "" {
				req.BaseModel = pack.BaseModel
				req.LoRA, req.Strength = pack.ID, pack.DefaultStrength
				req.AutoTrigger = p.LoRAAutoTrigger
				if p.LoRAStrength != nil {
					req.Strength = *p.LoRAStrength
				}
				if strings.TrimSpace(req.Prompt) == "" {
					req.Prompt = pack.Instruction
				}
			} else if !ok || (pack.Kind != "zimage" && pack.Kind != "qwen-image") {
				return nil, errors.New(i18n.T("所选本地模型不可用，请重新选择"))
			} else {
				req.BaseModel = pack.ModelID
			}
			req.Enhance = job.Node.Role == whiteboard.AIEnhance
			for _, img := range job.Images {
				req.Images = append(req.Images, img.Data)
			}
			if job.ModelFlow != nil {
				merged := map[string]any{}
				for k, v := range job.ModelFlow.Native {
					merged[k] = v
				}
				for k, v := range req.Options.Native {
					merged[k] = v
				}
				req.Options.Native = merged
				req.LoRA = ""
				for _, patch := range job.ModelFlow.LoRAs {
					if patch.ID == "qwen-detail" {
						return nil, errors.New(i18n.T("Detail Enhancer 已移除，请选择其他 LoRA"))
					}
					pack, ok := localresource.ComfyPack(patch.ID)
					if !ok || pack.BaseModel != job.Node.Model {
						return nil, errors.New(i18n.T("LoRA 与连接的底模不匹配"))
					}
					strength := pack.DefaultStrength
					if patch.Strength != nil {
						strength = *patch.Strength
					}
					req.LoRAs = append(req.LoRAs, localresource.ComfyLoRA{ID: pack.ID, Strength: strength, AutoTrigger: patch.AutoTrigger})
					if strings.TrimSpace(req.Prompt) == "" {
						req.Prompt = pack.Instruction
					}
				}
			}
			var imgs [][]byte
			var err error
			if job.Node.Connection == "comfyui-zimage" {
				imgs, err = comfyMgr.GenerateZImage(ctx, comfyCfg, req)
			} else {
				imgs, err = comfyMgr.GenerateQwenImage21(ctx, comfyCfg, req)
			}
			if err != nil {
				return nil, err
			}
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			out := make([]editor.BoardAIMedia, 0, len(imgs))
			for i, imgData := range imgs {
				name := fmt.Sprintf("ai-image-%d.png", i+1)
				url, err := wa.host.writeAssetFor(d, path.Dir(rel), name, imgData)
				if err != nil {
					return out, err
				}
				out = append(out, editor.BoardAIMedia{Output: whiteboard.AIOutput{Kind: "image", Path: url, MIME: "image/png"}, Data: imgData})
			}
			return out, nil
		}
		s, err := find(job.Node)
		if err != nil {
			return nil, err
		}
		kind := agent.MediaImage
		if job.Node.Role == whiteboard.AIVideo {
			kind = agent.MediaVideo
		}
		p := job.Node.Params
		req := agent.MediaRequest{Kind: kind, Prompt: job.Prompt, Size: p.Size, AspectRatio: p.AspectRatio, Count: p.Count, Quality: p.Quality, Seconds: p.Seconds, Extra: p.Extra}
		if err := boardReferenceImageSize(s, &req, job.Images); err != nil {
			return nil, err
		}
		part := func(img editor.BoardAIImage) agent.ContentPart {
			return agent.ContentPart{Type: "image", MIME: img.MIME, Data: "data:" + img.MIME + ";base64," + base64.StdEncoding.EncodeToString(img.Data)}
		}
		for _, img := range job.Images {
			req.Images = append(req.Images, part(img))
		}
		if job.Mask != nil {
			m := part(*job.Mask)
			req.Mask = &m
		}
		res, err := s.GenerateMedia(ctx, req, func(pr agent.MediaProgress) {
			text := pr.Status
			if pr.Percent > 0 {
				text = fmt.Sprintf("%d%%", pr.Percent)
			}
			progress(text)
		})
		if job.OnEvent != nil && (res.Reasoning != "" || res.Text != "") {
			job.OnEvent(agent.Event{Kind: agent.StepDone, Message: agent.Message{Text: res.Text, Reasoning: res.Reasoning}})
		}
		if err != nil {
			return nil, err
		}
		var out []editor.BoardAIMedia
		for i, asset := range res.Assets {
			ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "image/gif": ".gif", "video/mp4": ".mp4", "video/webm": ".webm", "video/quicktime": ".mov"}[asset.MIME]
			if ext == "" {
				return out, fmt.Errorf(i18n.T("服务返回了不支持的文件类型：%s"), asset.MIME)
			}
			name := fmt.Sprintf("ai-%s-%d%s", kind, i+1, ext)
			url, err := wa.host.writeAssetFor(d, path.Dir(rel), name, asset.Data)
			if err != nil {
				return out, err
			}
			outKind := "image"
			if strings.HasPrefix(asset.MIME, "video/") {
				outKind = "video"
			}
			out = append(out, editor.BoardAIMedia{Output: whiteboard.AIOutput{Kind: outKind, Path: url, MIME: asset.MIME, Prompt: asset.RevisedPrompt}, Data: asset.Data})
		}
		return out, nil
	}
	r.Note = func(name string) (string, error) {
		type found struct {
			rel string
			ok  bool
		}
		ch := make(chan found, 1)
		post(func() {
			target, file, ok := wa.host.findNamedFrom(sp.ID, name)
			ch <- found{file, ok && target == sp}
		})
		f := <-ch
		if !f.ok {
			return "", fmt.Errorf(i18n.T("找不到笔记 [[%s]]"), name)
		}
		text, err := readFile(sp, f.rel)
		if err != nil {
			return "", err
		}
		if vault.IsWhiteboard(f.rel) {
			s, err := whiteboard.Decode(text)
			if err != nil {
				return "", err
			}
			var lines []string
			for _, l := range s.MarkdownSummary() {
				lines = append(lines, l.Text)
			}
			text = strings.Join(lines, "\n")
		}
		if r := []rune(text); len(r) > 60000 {
			text = string(r[:60000]) + "\n…"
		}
		return text, nil
	}
	return r, nil
}

// oneBotImageModels are the provider image models OneBot's
// generate_image tool can use: enabled, set up and runnable now.
func (wa *whiteboardAIFeature) oneBotImageModels() []editor.BoardAIModel {
	var out []editor.BoardAIModel
	for _, m := range wa.boardAIModels(whiteboard.AIImage) {
		if wa.host.preferences().AI.Find(m.Connection) != nil && m.Model != "" && !m.NeedsDownload && m.Unavailable == "" {
			out = append(out, m)
		}
	}
	return out
}

// oneBotImageModel is OneBot's own image model: the one chosen in its
// settings while it is still available, else the first available.
func (wa *whiteboardAIFeature) oneBotImageModel() (editor.BoardAIModel, bool) {
	models := wa.oneBotImageModels()
	if ref := wa.host.preferences().AI.ImageModel; ref != nil {
		for _, m := range models {
			if m.Connection == ref.Connection && m.Model == ref.Model {
				return m, true
			}
		}
	}
	if len(models) == 0 {
		return editor.BoardAIModel{}, false
	}
	return models[0], true
}

// chatImageTool lets OneBot's conversation make pictures with OneBot's own
// image model (oneBotImageModel), saved as an attachment of the open
// document d. It is nil without such a model.
func (wa *whiteboardAIFeature) chatImageTool(d *document) *agent.Tool {
	if d == nil || d.ed.ReadOnly || d.loadErr != nil {
		return nil
	}
	m, ok := wa.oneBotImageModel()
	if !ok {
		return nil
	}
	c := wa.host.preferences().AI.Find(m.Connection)
	keyring, err := wa.host.readAIKeys()
	if err != nil {
		return nil
	}
	s := wa.connectionSettings(c, m.Model, keyring.ActiveKeys())
	rel := d.rel
	sizeHelp := "size is WxH or auto."
	if len(m.ImageSizes) > 0 {
		sizeHelp = "size is " + strings.Join(m.ImageSizes, ", ") + "; aspect_ratio sets the shape, for example 16:9. Omit either for the model default."
	}
	return &agent.Tool{
		Spec:    agent.ToolSpec{Name: "generate_image", Description: "Generate a picture with the user's image model (" + m.Model + ") and save it beside the open document " + rel + ". Returns a Markdown image reference relative to that document, which the edit tools can insert. " + sizeHelp, Parameters: schema(`"prompt":{"type":"string"},"size":{"type":"string"},"aspect_ratio":{"type":"string"}`, "prompt")},
		Mutates: true,
		Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
			var args struct {
				Prompt, Size string
				AspectRatio  string `json:"aspect_ratio"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			res, err := s.GenerateMedia(ctx, agent.MediaRequest{Kind: agent.MediaImage, Prompt: args.Prompt, Size: args.Size, AspectRatio: args.AspectRatio, Count: 1}, nil)
			if err != nil {
				return "", err
			}
			var refs []string
			for i, asset := range res.Assets {
				ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "image/gif": ".gif"}[asset.MIME]
				if ext == "" {
					return "", fmt.Errorf("unsupported image type %s", asset.MIME)
				}
				url, err := wa.host.writeAssetFor(d, path.Dir(rel), fmt.Sprintf("onebot-image-%d%s", i+1, ext), asset.Data)
				if err != nil {
					return "", err
				}
				refs = append(refs, "![]("+url+")")
			}
			return "saved: " + strings.Join(refs, " "), nil
		},
	}
}

// Keep the saved controls identical across native image and media requests.
func effectiveMaxOutput(s agent.Settings) int {
	if s.Parameters.MaxOutput > 0 {
		return s.Parameters.MaxOutput
	}
	return s.Capabilities.MaxOutput
}

func checkpointMessagesFromAgent(msgs []agent.Message) []whiteboard.AICheckpointMessage {
	if len(msgs) == 0 {
		return nil
	}
	out := make([]whiteboard.AICheckpointMessage, 0, len(msgs))
	for _, m := range msgs {
		if m.Role != agent.User && m.Role != agent.Assistant {
			continue
		}
		if strings.TrimSpace(m.Text) == "" {
			continue
		}
		out = append(out, whiteboard.AICheckpointMessage{Role: string(m.Role), Text: m.Text})
	}
	return out
}

func agentMessagesFromCheckpoint(msgs []whiteboard.AICheckpointMessage) []agent.Message {
	if len(msgs) == 0 {
		return nil
	}
	out := make([]agent.Message, 0, len(msgs))
	for _, m := range msgs {
		role := agent.Role(m.Role)
		if role != agent.User && role != agent.Assistant {
			continue
		}
		if strings.TrimSpace(m.Text) == "" {
			continue
		}
		out = append(out, agent.Message{Role: role, Text: m.Text})
	}
	return out
}

func boardComfyOptions(p whiteboard.AIParams) localresource.ComfyOptions {
	return localresource.ComfyOptions{Seed: p.Seed, Steps: p.Steps, Guidance: p.Guidance, NegativePrompt: p.NegativePrompt, ColorCorrection: p.ColorCorrection, MaskThreshold: p.MaskThreshold, Sensitivity: p.Sensitivity, MaskBlur: p.MaskBlur, MaskOffset: p.MaskOffset, Native: p.Native}
}
