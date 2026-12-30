package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	Chat      = "openai-chat"
	Responses = "openai-responses"
	ChatGPT   = "chatgpt"
	Anthropic = "anthropic"
	Gemini    = "gemini"
	Ollama    = "ollama"
)

// Support is tri-state: missing metadata must not become a false capability.
type Support string

const (
	Unknown     Support = ""
	Supported   Support = "yes"
	Unsupported Support = "no"
)

type Capabilities struct {
	Tools            Support  `json:"tools,omitempty"`
	Reasoning        Support  `json:"reasoning,omitempty"`
	Temperature      Support  `json:"temperature,omitempty"`
	StructuredOutput Support  `json:"structuredOutput,omitempty"`
	Input            []string `json:"input,omitempty"`
	Output           []string `json:"output,omitempty"`
	Context          int      `json:"context,omitempty"`
	MaxOutput        int      `json:"maxOutput,omitempty"`
	Efforts          []string `json:"efforts,omitempty"`
}

func (c Capabilities) Accepts(modality string) bool { return slices.Contains(c.Input, modality) }

// Parameters belong to a connection; nil temperature means provider default.
type Parameters struct {
	MaxOutput      int      `json:"maxOutput,omitempty"`
	Temperature    *float64 `json:"temperature,omitempty"`
	Reasoning      string   `json:"reasoning,omitempty"`
	ThinkingBudget int      `json:"thinkingBudget,omitempty"`
}

type ModelInfo struct {
	ID           string       `json:"id"`
	BaseModelID  string       `json:"baseModelId,omitempty"`
	Name         string       `json:"name,omitempty"`
	Enabled      bool         `json:"enabled,omitempty"`
	Capabilities Capabilities `json:"capabilities"`
	Source       string       `json:"source,omitempty"`
	Updated      string       `json:"updated,omitempty"`
	UserOverride bool         `json:"userOverride,omitempty"`
}

func support(v any) Support {
	if b, ok := v.(bool); ok {
		if b {
			return Supported
		}
		return Unsupported
	}
	if m, ok := v.(map[string]any); ok {
		return support(m["supported"])
	}
	return Unknown
}
func object(v any) map[string]any { m, _ := v.(map[string]any); return m }
func number(v any) int            { f, _ := v.(float64); return int(f) }
func str(v any) string            { s, _ := v.(string); return s }
func texts(v any) []string {
	var out []string
	if a, ok := v.([]any); ok {
		for _, v := range a {
			if s := str(v); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func normalizeEffort(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "default":
		return ""
	case "none", "disabled":
		return "off"
	default:
		return strings.ToLower(strings.TrimSpace(v))
	}
}

func appendEffort(out []string, v string) []string {
	if norm := normalizeEffort(v); norm != "" && !slices.Contains(out, norm) {
		return append(out, norm)
	}
	return out
}

func parseReasoningOptions(raw any, c *Capabilities) bool {
	var opts []any
	switch v := raw.(type) {
	case []any:
		opts = v
	case map[string]any:
		opts = []any{v}
	default:
		return false
	}
	var efforts []string
	hasToggle, hasBudget, budgetZero := false, false, false
	for _, item := range opts {
		opt := object(item)
		switch strings.ToLower(strings.TrimSpace(str(opt["type"]))) {
		case "effort":
			for _, value := range texts(opt["values"]) {
				efforts = appendEffort(efforts, value)
			}
		case "toggle":
			hasToggle = true
		case "budget_tokens":
			hasBudget = true
			if minVal, ok := opt["min"].(float64); ok && minVal == 0 {
				budgetZero = true
			}
		}
	}
	if len(efforts) > 0 {
		if hasToggle && !slices.Contains(efforts, "off") {
			efforts = append([]string{"off"}, efforts...)
		}
		c.Efforts = efforts
		if c.Reasoning != Unsupported {
			c.Reasoning = Supported
		}
		return true
	}
	if hasToggle {
		c.Efforts = []string{"off", "on"}
		if c.Reasoning != Unsupported {
			c.Reasoning = Supported
		}
		return true
	}
	if hasBudget {
		if budgetZero {
			c.Efforts = []string{"off", "on"}
		} else {
			c.Efforts = []string{"on"}
		}
		if c.Reasoning != Unsupported {
			c.Reasoning = Supported
		}
		return true
	}
	return false
}

func parseEffortList(raw any) []string {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, item := range items {
		if s := str(item); s != "" {
			out = appendEffort(out, s)
			continue
		}
		if obj := object(item); obj != nil {
			if s := str(obj["effort"]); s != "" {
				out = appendEffort(out, s)
			} else if s := str(obj["value"]); s != "" {
				out = appendEffort(out, s)
			} else if s := str(obj["level"]); s != "" {
				out = appendEffort(out, s)
			}
		}
	}
	return out
}

// OpenCode's models.dev v2 adapter separates the provider default from
// explicit effort, toggle and budget controls. Keep v1 options as a fallback.
func parseModelReasoning(m map[string]any, c *Capabilities) bool {
	r := object(m["reasoning"])
	if supported, ok := r["supported"].(bool); ok {
		c.Reasoning = support(supported)
		if !supported {
			c.Efforts = nil
			return true
		}
		var opts []any
		if toggle, _ := r["toggle"].(bool); toggle {
			opts = append(opts, map[string]any{"type": "toggle"})
		}
		if values, ok := r["effort"].([]any); ok {
			opts = append(opts, map[string]any{"type": "effort", "values": values})
		}
		if budget, ok := r["budget"].(map[string]any); ok {
			opts = append(opts, map[string]any{"type": "budget_tokens", "min": budget["min"]})
		}
		if parseReasoningOptions(opts, c) {
			return true
		}
	}
	return parseReasoningOptions(m["reasoning_options"], c)
}

func parseProviderEfforts(m map[string]any, c *Capabilities) {
	if parseModelReasoning(m, c) {
		return
	}
	for _, key := range []string{"supported_reasoning_levels", "reasoning_efforts", "supported_reasoning_efforts", "supportedThinkingLevels", "thinkingLevels", "effort_levels"} {
		if efforts := parseEffortList(m[key]); len(efforts) > 0 {
			c.Efforts = efforts
			if c.Reasoning != Unsupported {
				c.Reasoning = Supported
			}
			return
		}
	}
	caps := object(m["capabilities"])
	for _, capKey := range []string{"effort", "thinking", "reasoning_effort"} {
		sub := object(caps[capKey])
		if sub == nil {
			continue
		}
		for _, field := range []string{"values", "levels", "supported_levels", "efforts"} {
			if efforts := parseEffortList(sub[field]); len(efforts) > 0 {
				c.Efforts = efforts
				if c.Reasoning != Unsupported {
					c.Reasoning = Supported
				}
				return
			}
		}
	}
}

// MergeModelInfo fills only unknown fields. The caller supplies the authority
// first: user overrides, then service metadata, then the public catalog.
func MergeModelInfo(primary, fallback ModelInfo) ModelInfo {
	if primary.ID != fallback.ID {
		return primary
	}
	if primary.UserOverride {
		return primary
	}
	if primary.BaseModelID == "" {
		primary.BaseModelID = fallback.BaseModelID
	}
	if primary.Name == "" {
		primary.Name = fallback.Name
	}
	a, b := &primary.Capabilities, fallback.Capabilities
	if a.Tools == Unknown {
		a.Tools = b.Tools
	}
	if a.Reasoning == Unknown {
		a.Reasoning = b.Reasoning
	}
	if a.Temperature == Unknown {
		a.Temperature = b.Temperature
	}
	if a.StructuredOutput == Unknown {
		a.StructuredOutput = b.StructuredOutput
	}
	if len(a.Input) == 0 {
		a.Input = slices.Clone(b.Input)
	}
	if len(a.Output) == 0 {
		a.Output = slices.Clone(b.Output)
	}
	if a.Context == 0 {
		a.Context = b.Context
	}
	if a.MaxOutput == 0 {
		a.MaxOutput = b.MaxOutput
	}
	if len(a.Efforts) == 0 {
		a.Efforts = slices.Clone(b.Efforts)
	}
	if fallback.Source != "" && !strings.Contains(primary.Source, fallback.Source) {
		primary.Source = strings.Trim(primary.Source+"; "+fallback.Source, "; ")
	}
	return primary
}

// MatchCatalogModel finds a catalog record by exact model ID or the service's
// declared baseModelId, returning a copy keyed to m.ID for MergeModelInfo.
func MatchCatalogModel(m ModelInfo, byID map[string]ModelInfo) (ModelInfo, bool) {
	if fallback, ok := byID[m.ID]; ok {
		return fallback, true
	}
	if base := strings.TrimPrefix(strings.TrimSpace(m.BaseModelID), "models/"); base != "" && base != m.ID {
		if fallback, ok := byID[base]; ok {
			fallback.ID = m.ID
			return fallback, true
		}
	}
	return ModelInfo{}, false
}

func normalizeModels(models []ModelInfo) []ModelInfo {
	byID := map[string]ModelInfo{}
	for _, m := range models {
		m.ID = strings.TrimSpace(m.ID)
		if m.ID == "" {
			continue
		}
		if old, ok := byID[m.ID]; ok {
			m = MergeModelInfo(old, m)
		}
		byID[m.ID] = m
	}
	out := make([]ModelInfo, 0, len(byID))
	for _, m := range byID {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s Settings) httpClient() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 120 * time.Second}
}

func (s Settings) prepareRequest(ctx context.Context, method, endpoint string, body any) (*http.Request, *http.Client, string, error) {
	if s.Protocol == ChatGPT {
		if err := s.CheckService(); err != nil {
			return nil, nil, "", err
		}
		base := strings.TrimRight(s.BaseURL, "/")
		if !(method == http.MethodGet && endpoint == base+"/models" || method == http.MethodPost && endpoint == base+"/responses") {
			return nil, nil, "", ErrBadAddress
		}
		token, err := s.TokenSource.AccessToken(ctx)
		if err != nil {
			return nil, nil, "", err
		}
		s.APIKey = token
	}
	var data []byte
	var err error
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return nil, nil, "", err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if method == http.MethodPost && s.Protocol == Responses {
		applyOpenCodeHeaders(req, s.Session)
	}
	switch s.Protocol {
	case Anthropic:
		req.Header.Set("x-api-key", s.APIKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	case Gemini:
		req.Header.Set("x-goog-api-key", s.APIKey)
	default:
		if s.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+s.APIKey)
		}
	}
	client := *sessionHTTPClient(s.httpClient())
	if s.Protocol == ChatGPT {
		// An OAuth grant is restricted to the official resource. Never forward
		// its bearer token to a redirected endpoint, including the same host.
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return req, &client, s.APIKey, nil
}

func (s Settings) checkStatus(res *http.Response, secret string) error {
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return nil
	}
	err := apiError(res, secret)
	if api, ok := err.(*APIError); ok {
		api.Protocol = s.Protocol
	}
	return err
}

// request executes short non-streaming metadata/JSON requests using the bounded
// metadata client. Streaming completions must use streamRequest instead.
func (s Settings) request(ctx context.Context, method, endpoint string, body any) (*http.Response, error) {
	req, client, secret, err := s.prepareRequest(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if err := s.checkStatus(res, secret); err != nil {
		defer res.Body.Close()
		return nil, err
	}
	return res, nil
}

// streamRequest executes a streaming model request through the shared
// streaming transport and idle watchdog without imposing a wall-clock timeout.
func (s Settings) streamRequest(
	ctx context.Context,
	method, endpoint string,
	body any,
	read func(ctx context.Context, res *http.Response, body io.Reader) error,
) error {
	req, client, secret, err := s.prepareRequest(ctx, method, endpoint, body)
	if err != nil {
		return err
	}
	// Use the shared streaming transport when no custom client was supplied.
	if s.Client == nil {
		streamClient := *defaultStreamClient
		streamClient.CheckRedirect = client.CheckRedirect
		client = &streamClient
	}
	return doStreamRequest(ctx, client, req, func(streamCtx context.Context, res *http.Response, r io.Reader) error {
		if err := s.checkStatus(res, secret); err != nil {
			return err
		}
		return read(streamCtx, res, r)
	})
}

func (s Settings) readJSON(ctx context.Context, method, endpoint string, body any) (map[string]any, error) {
	res, err := s.request(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<20+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 16<<20 {
		return nil, errors.New("model metadata response is too large")
	}
	var out map[string]any
	err = json.Unmarshal(data, &out)
	return out, err
}

// DiscoverModels reads the native service endpoint, including all bounded
// pagination. It never infers capabilities from a model's marketing name.
func (s Settings) DiscoverModels(ctx context.Context) ([]ModelInfo, error) {
	if err := s.CheckService(); err != nil {
		return nil, err
	}
	if s.Protocol == Hunyuan3D {
		return []ModelInfo{Hunyuan3DModel()}, nil
	}
	if s.Protocol == ChatGPT {
		return s.chatGPTModels(ctx)
	}
	base := strings.TrimRight(s.BaseURL, "/")
	endpoint := base + "/models"
	if s.Protocol == Ollama {
		endpoint = base + "/api/tags"
	}
	var models []ModelInfo
	seen := map[string]bool{}
	for page := 0; page < 100; page++ {
		if seen[endpoint] {
			return nil, errors.New("model pagination repeated a cursor")
		}
		seen[endpoint] = true
		data, err := s.readJSON(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		field := "data"
		if s.Protocol == Gemini || s.Protocol == Ollama {
			field = "models"
		}
		items, ok := data[field].([]any)
		if !ok {
			return nil, errors.New("service returned an invalid model list")
		}
		for _, raw := range items {
			m := object(raw)
			id := str(m["id"])
			if id == "" {
				id = str(m["name"])
			}
			if s.Protocol == Gemini {
				id = strings.TrimPrefix(id, "models/")
			}
			if id == "" {
				return nil, errors.New("service returned a model without an ID")
			}
			info := ModelInfo{ID: id, Name: str(m["display_name"]), Source: base, Updated: time.Now().UTC().Format(time.RFC3339)}
			if baseID := strings.TrimSpace(str(m["baseModelId"])); baseID != "" {
				if s.Protocol == Gemini {
					baseID = strings.TrimPrefix(baseID, "models/")
				}
				info.BaseModelID = baseID
			}
			if info.Name == "" {
				info.Name = str(m["displayName"])
			}
			if info.Name == "" {
				info.Name = str(m["name"])
			}
			c := &info.Capabilities
			c.Context = number(m["context_length"])
			c.MaxOutput = number(object(m["top_provider"])["max_completion_tokens"])
			if n := number(m["max_input_tokens"]); n > 0 {
				c.Context = n
			}
			if n := number(m["max_tokens"]); n > 0 {
				c.MaxOutput = n
			}
			if n := number(m["inputTokenLimit"]); n > 0 {
				c.Context = n
			}
			if n := number(m["outputTokenLimit"]); n > 0 {
				c.MaxOutput = n
			}
			caps := object(m["capabilities"])
			c.Reasoning = support(caps["thinking"])
			if c.Reasoning == Unknown {
				c.Reasoning = support(m["thinking"])
			}
			c.Tools = support(caps["tool_use"])
			c.StructuredOutput = support(caps["structured_outputs"])
			parseProviderEfforts(m, c)
			arch := object(m["architecture"])
			c.Input = texts(arch["input_modalities"])
			c.Output = texts(arch["output_modalities"])
			if support(caps["vision"]) == Supported {
				c.Input = []string{"text", "image"}
			}
			if params, exists := m["supported_parameters"]; exists {
				p := texts(params)
				c.Tools = Unsupported
				c.Temperature = Unsupported
				c.Reasoning = Unsupported
				c.StructuredOutput = Unsupported
				for _, k := range p {
					switch k {
					case "tools":
						c.Tools = Supported
					case "temperature":
						c.Temperature = Supported
					case "reasoning", "reasoning_effort":
						c.Reasoning = Supported
					case "structured_outputs", "response_format":
						c.StructuredOutput = Supported
					}
				}
			}
			if s.Protocol == Gemini {
				if c.Temperature == Unknown && (m["temperature"] != nil || m["maxTemperature"] != nil) {
					c.Temperature = Supported
				}
				methods := texts(m["supportedGenerationMethods"])
				// Imagen answers predict and Veo predictLongRunning: the
				// method is the service's own statement of what it makes.
				switch {
				case slices.Contains(methods, "generateContent"):
				case slices.Contains(methods, "predictLongRunning"):
					c.Output = []string{MediaVideo}
				case slices.Contains(methods, "predict"):
					c.Output = []string{MediaImage}
				default:
					continue
				}
				// generateContent alone does not specify output modalities;
				// preserve unknown until official metadata/catalog supplies them.
			}
			if s.Protocol == Ollama {
				show, err := s.readJSON(ctx, http.MethodPost, base+"/api/show", map[string]any{"model": id})
				if err != nil {
					return nil, fmt.Errorf("model %s: %w", id, err)
				}
				for _, cap := range texts(show["capabilities"]) {
					switch cap {
					case "tools":
						c.Tools = Supported
					case "thinking":
						c.Reasoning = Supported
						if len(c.Efforts) == 0 {
							c.Efforts = []string{"off", "on"}
						}
					case "vision":
						c.Input = []string{"text", "image"}
					case "completion":
						c.Output = []string{"text"}
					}
				}
				for key, v := range object(show["model_info"]) {
					if strings.HasSuffix(key, ".context_length") {
						c.Context = number(v)
					}
				}
			}
			models = append(models, info)
		}
		next := str(data["nextPageToken"])
		if next != "" {
			endpoint = base + "/models?pageToken=" + url.QueryEscape(next)
			continue
		}
		if more, _ := data["has_more"].(bool); more {
			cursor := str(data["last_id"])
			if cursor == "" {
				return nil, errors.New("model pagination has no cursor")
			}
			endpoint = base + "/models?after_id=" + url.QueryEscape(cursor)
			continue
		}
		return normalizeModels(models), nil
	}
	return nil, errors.New("model pagination exceeded 100 pages")
}

// ParseCatalog uses the public models.dev schema, also used by OpenCode. Only
// exact provider/model matches are used, never fuzzy names or inferred flags.
func ParseCatalog(data []byte, vendor string) ([]ModelInfo, error) {
	var catalog map[string]struct {
		Models map[string]json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, err
	}
	provider, ok := catalog[vendor]
	if !ok {
		return nil, fmt.Errorf("no catalog entry for %s", vendor)
	}
	parseEntry := func(id string, m map[string]any) (ModelInfo, string, bool) {
		if typ := str(m["type"]); typ != "" && typ != "chat" && typ != "image" && typ != "video" {
			return ModelInfo{}, "", false
		}
		lim, modal := object(m["limit"]), object(m["modalities"])
		c := Capabilities{Tools: support(m["tool_call"]), Reasoning: support(m["reasoning"]), Temperature: support(m["temperature"]), StructuredOutput: support(m["structured_output"]), Input: texts(modal["input"]), Output: texts(modal["output"]), Context: number(lim["context"]), MaxOutput: number(lim["output"])}
		parseModelReasoning(m, &c)
		return ModelInfo{ID: id, Name: str(m["name"]), Capabilities: c, Source: "https://models.dev", Updated: str(m["last_updated"])}, str(m["canonical_model_id"]), true
	}
	var out []ModelInfo
	byID := map[string]ModelInfo{}
	canonicals := map[string]string{}
	for id, raw := range provider.Models {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		// models.dev distinguishes native image models from chat models.
		// Keep their declared modalities so OneBot can offer them for generation.
		info, canonical, keep := parseEntry(id, m)
		if !keep {
			continue
		}
		byID[id] = info
		if canonical != "" {
			canonicals[id] = canonical
		}
	}
	prefix := vendor + "/"
	for id, canonical := range canonicals {
		if targetID, ok := strings.CutPrefix(canonical, prefix); ok && targetID != id {
			if target, exists := byID[targetID]; exists {
				target.ID = id
				byID[id] = MergeModelInfo(byID[id], target)
			}
		}
	}
	// Resolve declared cross-provider canonical aliases (e.g. google/gemini-4-helium
	// -> canonical_model_id: google/gemini-helium) when the alias preserves the
	// target's reasoning options and carries no gateway modifier suffix.
	aliasCandidates := map[string]ModelInfo{}
	for otherVendor, other := range catalog {
		if otherVendor == vendor {
			continue
		}
		for rawID, raw := range other.Models {
			alias, ok := strings.CutPrefix(rawID, prefix)
			if !ok || alias == "" || strings.Contains(alias, ":") || strings.Contains(alias, "/") {
				continue
			}
			if _, exists := byID[alias]; exists {
				continue
			}
			var m map[string]any
			if json.Unmarshal(raw, &m) != nil {
				continue
			}
			targetID, ok := strings.CutPrefix(str(m["canonical_model_id"]), prefix)
			if !ok || targetID == alias {
				continue
			}
			target, exists := byID[targetID]
			if !exists {
				continue
			}
			aliasInfo, _, keep := parseEntry(alias, m)
			if !keep {
				continue
			}
			if target.Capabilities.Reasoning == Supported && aliasInfo.Capabilities.Reasoning == Unsupported {
				continue
			}
			if _, hasOpts := m["reasoning_options"]; (hasOpts || len(aliasInfo.Capabilities.Efforts) > 0) && !slices.Equal(aliasInfo.Capabilities.Efforts, target.Capabilities.Efforts) {
				continue
			}
			inherited := target
			inherited.ID = alias
			inherited.Capabilities.Input = slices.Clone(target.Capabilities.Input)
			inherited.Capabilities.Output = slices.Clone(target.Capabilities.Output)
			inherited.Capabilities.Efforts = slices.Clone(target.Capabilities.Efforts)
			if _, seen := aliasCandidates[alias]; !seen {
				aliasCandidates[alias] = inherited
			}
		}
	}
	for _, info := range byID {
		out = append(out, info)
	}
	for _, info := range aliasCandidates {
		out = append(out, info)
	}
	// Fall back to Google's model cards only for exact IDs missing from the catalog.
	if vendor == "google" {
		for _, model := range []struct {
			id, name  string
			maxOutput int
			input     []string
		}{
			{GeminiNanoBanana3, "Nano Banana 3", 65536, []string{"text", "image", "video"}},
			{GeminiNanoBanana21, "Nano Banana 2.1", 32768, []string{"text", "image", "video", "pdf"}},
		} {
			if slices.ContainsFunc(out, func(m ModelInfo) bool { return m.ID == model.id }) {
				continue
			}
			c := Capabilities{Tools: Unsupported, Reasoning: Supported, StructuredOutput: Unsupported, Input: model.input, Output: []string{"text", "image"}, Context: 131072, MaxOutput: model.maxOutput, Efforts: geminiImageControls(model.id, Capabilities{}).Quality}
			out = append(out, ModelInfo{ID: model.id, Name: model.name, Capabilities: c, Source: "https://ai.google.dev/gemini-api/docs/models/" + model.id, Updated: "2026-12"})
		}
	}
	return normalizeModels(out), nil
}

func FetchCatalog(ctx context.Context, vendor string) ([]ModelInfo, error) {
	s := Settings{}
	res, err := s.request(ctx, http.MethodGet, "https://models.dev/api.json", nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 32<<20+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 32<<20 {
		return nil, errors.New("model catalog is too large")
	}
	return ParseCatalog(data, vendor)
}
