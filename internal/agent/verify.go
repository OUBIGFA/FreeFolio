package agent

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// IsNonChatMediaModel reports whether m is an image- or video-generation model
// that should not be probed with a streaming chat completion during key checks.
// Capabilities declared by the provider or models.dev take precedence; known
// media model ID families are used only as a fallback for key-test routing so
// capabilities themselves are never invented.
func IsNonChatMediaModel(protocol string, m ModelInfo) bool {
	if protocol == Media || protocol == Hunyuan3D {
		return true
	}
	if slices.Contains(m.Capabilities.Output, MediaImage) || slices.Contains(m.Capabilities.Output, MediaVideo) {
		return true
	}
	if len(m.Capabilities.Output) > 0 && !slices.Contains(m.Capabilities.Output, "text") {
		return true
	}
	id := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(m.ID), "models/"))
	switch {
	case strings.HasPrefix(id, "imagen"),
		strings.HasPrefix(id, "veo"),
		strings.HasPrefix(id, "dall-e"),
		strings.HasPrefix(id, "gpt-image-"),
		strings.HasPrefix(id, "sora-"),
		strings.HasPrefix(id, "gemini-nano-banana"):
		return true
	case protocol == Gemini && (strings.HasSuffix(id, "-image") || strings.Contains(id, "-image-")):
		return true
	}
	return false
}

func isOpenRouterService(vendor, baseURL string) bool {
	if strings.EqualFold(strings.TrimSpace(vendor), "openrouter") {
		return true
	}
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "openrouter.ai" || strings.HasSuffix(host, ".openrouter.ai")
}

// VerifyModelAccess authenticates the connection and key against the protocol's
// lightweight read-only endpoint (zero generation cost). Used when the selected
// model is a non-chat image/video model on Gemini, Anthropic, OpenRouter,
// Ollama, or OpenAI-compatible services so key checks do not send invalid chat
// requests or burn paid media quota.
func (s Settings) VerifyModelAccess(ctx context.Context) error {
	if err := s.CheckService(); err != nil {
		return err
	}
	base := strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
	switch s.Protocol {
	case Gemini:
		model := strings.TrimPrefix(strings.TrimSpace(s.Model), "models/")
		if model != "" {
			data, err := s.readJSON(ctx, http.MethodGet, base+"/models/"+url.PathEscape(model), nil)
			if err == nil {
				if str(data["name"]) == "" && str(data["baseModelId"]) == "" {
					return errors.New("service returned an invalid model record")
				}
				return nil
			}
			// Some Gemini gateways only implement /models listing and return
			// 404 on single-model GET; fall back to a bounded list check so
			// valid keys on those gateways still verify accurately.
			var api *APIError
			if !errors.As(err, &api) || api.Status != http.StatusNotFound {
				return err
			}
		}
		data, err := s.readJSON(ctx, http.MethodGet, base+"/models?pageSize=1", nil)
		if err != nil {
			return err
		}
		if _, ok := data["models"].([]any); !ok {
			return errors.New("service returned an invalid model list")
		}
		return nil
	case Anthropic:
		data, err := s.readJSON(ctx, http.MethodGet, base+"/models?limit=1", nil)
		if err != nil {
			return err
		}
		if _, ok := data["data"].([]any); !ok {
			return errors.New("service returned an invalid model list")
		}
		return nil
	case Ollama:
		data, err := s.readJSON(ctx, http.MethodGet, base+"/api/tags", nil)
		if err != nil {
			return err
		}
		if _, ok := data["models"].([]any); !ok {
			return errors.New("service returned an invalid model list")
		}
		return nil
	default:
		// OpenRouter's /models endpoint is public; /key requires a valid API key.
		if isOpenRouterService(s.Vendor, s.BaseURL) {
			data, err := s.readJSON(ctx, http.MethodGet, base+"/key", nil)
			if err != nil {
				return err
			}
			if _, ok := data["data"].(map[string]any); !ok {
				return errors.New("service returned an invalid key response")
			}
			return nil
		}
		data, err := s.readJSON(ctx, http.MethodGet, base+"/models", nil)
		if err != nil {
			return err
		}
		if _, ok := data["data"].([]any); !ok {
			return errors.New("service returned an invalid model list")
		}
		return nil
	}
}
