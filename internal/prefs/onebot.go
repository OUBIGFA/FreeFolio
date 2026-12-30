package prefs

import (
	"fmt"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
)

// AI starts a new OneBot configuration; legacy single-provider fields are not
// decoded. Credentials remain in the dedicated secret store, keyed by ID.
type AI struct {
	Assistants  []Assistant    `json:"assistants,omitempty"`
	Active      string         `json:"active,omitempty"`
	Connections []AIConnection `json:"connections,omitempty"`
	Direct      bool           `json:"direct,omitempty"`
	Candidates  int            `json:"candidates,omitempty"`
	// ChatGPTWelcomeSeen records the first-use plan disclosure, never identity.
	ChatGPTWelcomeSeen bool `json:"chatGPTWelcomeSeen,omitempty"`
	// NoAutoAttachOpenDoc keeps whole-space scope when OneBot opens with a
	// document open; zero (false) auto-associates the open document by default.
	NoAutoAttachOpenDoc bool `json:"noAutoAttachOpenDoc,omitempty"`
	// NoAutoRename disables automatic AI task naming after the first turn;
	// zero (false) enables automatic naming by default.
	NoAutoRename bool `json:"noAutoRename,omitempty"`
	// RenameModel optionally pins a dedicated provider and model for OneBot
	// task renaming; when nil or empty, renaming uses the conversation's model.
	RenameModel *AIModelRef `json:"renameModel,omitempty"`
	// AutoCompact summarizes older turns automatically before the model's
	// context limit; zero (false) keeps it opt-in while preserving overflow fallback.
	AutoCompact bool `json:"autoCompact,omitempty"`
	// Whiteboard holds the connection and model each kind of whiteboard AI
	// node last used, which new nodes of the kind start with. It never
	// changes OneBot's own choices.
	Whiteboard map[string]AIModelRef `json:"whiteboard,omitempty"`
	// ImageModel optionally pins the provider and model OneBot's
	// generate_image tool uses, apart from the whiteboard's; nil uses the
	// first enabled image model.
	ImageModel *AIModelRef `json:"imageModel,omitempty"`
	// DefaultModel optionally pins the conversation model each new OneBot
	// conversation and each launch start with; nil keeps the model last
	// chosen.
	DefaultModel *AIModelRef `json:"defaultModel,omitempty"`
	// RunningSendMode controls what happens when the user sends a message while
	// OneBot is actively executing a turn: ""/"ask" prompts the user to choose
	// between inserting (steering) and queueing, "steer" inserts directly into
	// the running conversation, and "queue" appends to the follow-up queue.
	RunningSendMode string `json:"runningSendMode,omitempty"`
	// PromptSuggestions enables optional next-turn prompt suggestions after an
	// assistant reply finishes; zero (false) keeps it off to avoid extra API calls.
	PromptSuggestions bool `json:"promptSuggestions,omitempty"`
}

// OneBot mid-run delivery modes.
const (
	OneBotSendAsk   = "ask"
	OneBotSendSteer = "steer"
	OneBotSendQueue = "queue"
)

// EffectiveRunningSendMode returns the normalized mid-run delivery mode.
func (a AI) EffectiveRunningSendMode() string {
	switch a.RunningSendMode {
	case OneBotSendSteer, OneBotSendQueue:
		return a.RunningSendMode
	default:
		return OneBotSendAsk
	}
}

// Assistant is a reusable local role. The connection and document permissions
// remain properties of the current conversation.
type Assistant struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Prompt string `json:"prompt"`
	Avatar string `json:"avatar,omitempty"`
}

func (a AI) Assistant(id string) *Assistant {
	for _, profile := range a.Assistants {
		if profile.ID == id {
			return &profile
		}
	}
	return nil
}

// AutoAttachOpenDoc reports whether opening OneBot while a document is open
// scopes it to that document instead of the whole space.
func (a AI) AutoAttachOpenDoc() bool { return !a.NoAutoAttachOpenDoc }

// AutoRename reports whether OneBot automatically names a new conversation
// after its first completed turn.
func (a AI) AutoRename() bool { return !a.NoAutoRename }

// AIModelRef names a model of a connection.
type AIModelRef struct {
	Connection string `json:"connection"`
	Model      string `json:"model"`
}

type AIConnection struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Vendor   string `json:"vendor,omitempty"`
	Protocol string `json:"protocol"`
	// MediaProtocol is the protocol image and video models of this
	// connection use, as a gateway offering chat and image models behind one
	// address and key; empty keeps them on Protocol.
	MediaProtocol string            `json:"mediaProtocol,omitempty"`
	BaseURL       string            `json:"baseURL"`
	Model         string            `json:"model,omitempty"`
	Models        []agent.ModelInfo `json:"models,omitempty"`
	Parameters    agent.Parameters  `json:"parameters,omitempty"`
	// KeyStrategy picks among several API keys: agent.KeyRoundRobin,
	// agent.KeyRandom or agent.KeyFailover. The keys are credentials.
	KeyStrategy string `json:"keyStrategy,omitempty"`
}

func (a *AI) Current() *AIConnection { return a.Find(a.Active) }

// CurrentModelValid reports whether the currently selected connection and
// model can be used for OneBot conversations.
func (a *AI) CurrentModelValid() bool {
	c := a.Current()
	if c == nil || strings.TrimSpace(c.Model) == "" || c.GenerationOnly(c.Model) {
		return false
	}
	if len(c.Models) == 0 {
		return true
	}
	return slices.ContainsFunc(c.Models, func(m agent.ModelInfo) bool {
		return m.ID == c.Model && m.Enabled
	})
}

// SelectModelRef selects ref when its connection and model are enabled for
// conversations, reporting whether selection changed, connection changed, and
// whether ref is valid.
func (a *AI) SelectModelRef(ref *AIModelRef) (changed, connChanged, ok bool) {
	if ref == nil {
		return false, false, false
	}
	c := a.Find(ref.Connection)
	if c == nil || strings.TrimSpace(ref.Model) == "" || c.GenerationOnly(ref.Model) {
		return false, false, false
	}
	if len(c.Models) > 0 && !slices.ContainsFunc(c.Models, func(m agent.ModelInfo) bool { return m.ID == ref.Model && m.Enabled }) {
		return false, false, false
	}
	if a.Active == c.ID && c.Model == ref.Model {
		return false, false, true
	}
	connChanged = a.Active != c.ID
	a.Active, c.Model = c.ID, ref.Model
	return true, connChanged, true
}

// EnsureDefaultFallback falls back to DefaultModel only when the currently
// selected model or provider is missing, disabled, or non-conversation.
func (a *AI) EnsureDefaultFallback() (changed, connChanged bool) {
	if a.CurrentModelValid() {
		return false, false
	}
	return a.UseDefaultModel()
}

// UseDefaultModel selects DefaultModel while it is an enabled conversation
// model, reporting whether the model and the connection changed. A default
// turned off or removed leaves the selection.
func (a *AI) UseDefaultModel() (changed, connChanged bool) {
	changed, connChanged, _ = a.SelectModelRef(a.DefaultModel)
	return changed, connChanged
}
func (a *AI) Find(id string) *AIConnection {
	for i := range a.Connections {
		if a.Connections[i].ID == id {
			return &a.Connections[i]
		}
	}
	return nil
}
func (c *AIConnection) CurrentModel() *agent.ModelInfo {
	for i := range c.Models {
		if c.Models[i].ID == c.Model {
			return &c.Models[i]
		}
	}
	return nil
}

// MediaProtocols are the protocols image and video models of a connection
// with the given protocol may use instead of it: those sharing its address
// and keys.
func MediaProtocols(protocol string) []string {
	switch protocol {
	case agent.Chat, agent.Responses:
		return []string{agent.Media}
	}
	return nil
}

// ProtocolFor is the protocol the model id uses: image and video models
// take the connection's media protocol when one is set, other models and
// connections without one take its protocol.
func (c *AIConnection) ProtocolFor(id string) string {
	if c.MediaProtocol == "" || !slices.Contains(MediaProtocols(c.Protocol), c.MediaProtocol) {
		return c.Protocol
	}
	for _, m := range c.Models {
		if m.ID == id && agent.IsNonChatMediaModel(c.Protocol, m) {
			return c.MediaProtocol
		}
	}
	return c.Protocol
}

// GenerationOnly reports whether the model id only generates media, so it
// stays out of conversation menus.
func (c *AIConnection) GenerationOnly(id string) bool {
	p := c.ProtocolFor(id)
	return p == agent.Media || p == agent.Hunyuan3D
}

// Validate prevents two connections from accidentally sharing credential
// identities, and rejects corrupt configuration rather than discarding it.
func (a *AI) Validate() error {
	profiles := map[string]bool{}
	for _, p := range a.Assistants {
		if p.ID == "" || profiles[p.ID] || strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Prompt) == "" {
			return fmt.Errorf("OneBot: invalid assistant profile %q", p.ID)
		}
		profiles[p.ID] = true
	}
	ids := map[string]bool{}
	for _, c := range a.Connections {
		if strings.TrimSpace(c.ID) == "" || ids[c.ID] {
			return fmt.Errorf("OneBot: invalid or duplicate connection ID %q", c.ID)
		}
		ids[c.ID] = true
		models := map[string]bool{}
		for _, m := range c.Models {
			if strings.TrimSpace(m.ID) == "" || models[m.ID] {
				return fmt.Errorf("OneBot: invalid or duplicate model ID %q", m.ID)
			}
			models[m.ID] = true
		}
	}
	if a.Active != "" && !ids[a.Active] {
		return fmt.Errorf("OneBot: selected connection does not exist")
	}
	return nil
}
