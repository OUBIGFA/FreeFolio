package agent

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// Preset is a model service the settings offer by name, its address
// filled in. The user still chooses the model, as services rename theirs
// often.
type Preset struct {
	ID, Name string
	BaseURL  string
	Protocol string
	// Local services need no API key.
	Local bool
	// Example is a model name to show as the field's placeholder.
	Example string
}

// Presets supply official endpoints. Model IDs and capabilities are discovered
// from the service and models.dev instead of being guessed from their names.
var Presets = []Preset{
	{ID: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1", Protocol: Responses},
	{ID: "chatgpt", Name: "ChatGPT", BaseURL: "https://api.openai.com/v1", Protocol: ChatGPT},
	{ID: "anthropic", Name: "Anthropic", BaseURL: "https://api.anthropic.com/v1", Protocol: Anthropic},
	{ID: "google", Name: "Google Gemini", BaseURL: "https://generativelanguage.googleapis.com/v1beta", Protocol: Gemini},
	{ID: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com", Example: "deepseek-v4-pro"},
	{ID: "openrouter", Name: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1"},
	{ID: "mistral", Name: "Mistral", BaseURL: "https://api.mistral.ai/v1"},
	{ID: "groq", Name: "Groq", BaseURL: "https://api.groq.com/openai/v1"},
	{ID: "xai", Name: "xAI", BaseURL: "https://api.x.ai/v1"},
	{ID: "moonshotai", Name: "Moonshot", BaseURL: "https://api.moonshot.ai/v1"},
	{ID: "alibaba", Name: "Alibaba Model Studio", BaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1"},
	{ID: "zai", Name: "Z.AI", BaseURL: "https://api.z.ai/api/paas/v4"},
	{ID: "hunyuan-3d", Name: "腾讯混元 3D", BaseURL: "https://tokenhub.tencentmaas.com/v1/api", Protocol: Hunyuan3D, Example: "hy-3d-3.6"},
	{ID: "openai-media", Name: "OpenAI 绘画与视频", BaseURL: "https://api.openai.com/v1", Protocol: Media, Example: "gpt-image-1"},
	{ID: "ollama", Name: "Ollama", BaseURL: "http://localhost:11434", Protocol: Ollama, Local: true},
	{ID: "lmstudio", Name: "LM Studio", BaseURL: "http://127.0.0.1:1234/v1", Local: true},
	{ID: Custom, Name: "自定义"},
}

// Custom is the preset of a service the user gives the address of.
const Custom = "custom"

// PresetOf is the preset with the ID, Custom's when there is none.
func PresetOf(id string) Preset {
	for _, p := range Presets {
		if p.ID == id {
			return p
		}
	}
	return Presets[len(Presets)-1]
}

// Settings are what is needed to ask a model.
type Settings struct {
	Session                string
	BaseURL, Model, APIKey string
	// APIKeys are all of the connection's keys, APIKey being the first; with
	// more than one, KeyStrategy picks the key of each request.
	APIKeys         []string
	KeyStrategy     string
	ConnectionID    string
	Protocol        string
	Vendor          string
	Parameters      Parameters
	Capabilities    Capabilities
	Client          *http.Client
	includeThoughts bool
	// TokenSource resolves the selected account on the request goroutine. OAuth
	// tokens never pass through preferences or the API-key editor.
	TokenSource interface {
		AccessToken(context.Context) (string, error)
	}
	// Wait waits between polls of a long media generation; tests replace it
	// so they never sleep.
	Wait func(ctx context.Context, attempt int) error
}

// Errors of settings that cannot be used.
var (
	ErrNoModel       = errors.New("no model is set")
	ErrNoKey         = errors.New("no API key is set")
	ErrBadAddress    = errors.New("the address must start with https:// (http:// only for this computer)")
	ErrChatGPTSignIn = errors.New("sign in with ChatGPT first")
)

// IsLocal accepts loopback and literal private IP addresses, which may use HTTP
// and needs no key.
func IsLocal(base string) bool {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// Check reports why the settings cannot be used, or nil. Documents go to
// the service, so public endpoints require HTTPS.
func (s Settings) Check() error {
	if err := s.CheckService(); err != nil {
		return err
	}
	if strings.TrimSpace(s.Model) == "" {
		return ErrNoModel
	}
	return nil
}

// CheckService reports why the service cannot be reached with the settings,
// whatever the model: enough to list its models.
func (s Settings) CheckService() error {
	u, err := url.Parse(strings.TrimSpace(s.BaseURL))
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || (u.Scheme != "https" && !(u.Scheme == "http" && IsLocal(s.BaseURL))) {
		return ErrBadAddress
	}
	if s.Protocol == ChatGPT {
		if strings.TrimRight(s.BaseURL, "/") != "https://api.openai.com/v1" && !IsLocal(s.BaseURL) {
			return ErrBadAddress
		}
		if s.TokenSource == nil {
			return ErrChatGPTSignIn
		}
		return nil
	}
	if strings.TrimSpace(s.APIKey) == "" && !IsLocal(s.BaseURL) {
		return ErrNoKey
	}
	return nil
}

// Provider is the Chat Completions service of the settings. DeepSeek's
// thinking models need their reasoning sent back with tool calls.
func (s Settings) Provider() *ChatCompletions {
	u, _ := url.Parse(strings.TrimSpace(s.BaseURL))
	replay := u != nil && (u.Hostname() == "api.deepseek.com" || strings.HasSuffix(u.Hostname(), ".deepseek.com"))
	return &ChatCompletions{Session: openCodeSession(s.BaseURL, s.Session), BaseURL: strings.TrimSpace(s.BaseURL), Model: strings.TrimSpace(s.Model), APIKey: strings.TrimSpace(s.APIKey), ReplayReasoning: replay, Client: s.Client, Parameters: s.Parameters, Capabilities: s.Capabilities, Vendor: s.Vendor}
}
