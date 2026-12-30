package agent

import "strings"

// Automatic prompt caching breakpoint injection adapted from OpenCode's
// cache-policy (anomalyco/opencode, MIT, packages/ai/src/cache-policy.ts).
//
// Anthropic Messages API allows at most 4 ephemeral cache breakpoints per
// request. Placing them at the last tool definition, the system prompt, and
// the trailing conversation turns keeps the reusable prefix warm across
// multi-step agent runs without altering model semantics.

const anthropicMaxCacheBreakpoints = 4

func ephemeralCacheControl() map[string]any {
	return map[string]any{"type": "ephemeral"}
}

// applyAnthropicCacheControl injects up to 4 ephemeral cache_control markers
// onto an Anthropic Messages API request body (last tool, system block, and
// trailing cacheable message blocks).
func applyAnthropicCacheControl(body map[string]any) {
	budget := anthropicMaxCacheBreakpoints

	if tools, ok := body["tools"].([]any); ok && len(tools) > 0 && budget > 0 {
		if last := object(tools[len(tools)-1]); last != nil {
			if _, exists := last["cache_control"]; !exists {
				last["cache_control"] = ephemeralCacheControl()
				budget--
			}
		}
	}

	if sys, ok := body["system"].(string); ok && sys != "" && budget > 0 {
		body["system"] = []any{
			map[string]any{
				"type":          "text",
				"text":          sys,
				"cache_control": ephemeralCacheControl(),
			},
		}
		budget--
	}

	if budget <= 0 {
		return
	}
	msgs, ok := body["messages"].([]any)
	if !ok || len(msgs) == 0 {
		return
	}
	// Mark up to 2 trailing messages (latest turn + one prior boundary) so both
	// the newly appended tool results and the prior stable prefix hit cache.
	tailSlots := min(budget, 2)
	marked := 0
	for i := len(msgs) - 1; i >= 0 && marked < tailSlots; i-- {
		m := object(msgs[i])
		if m == nil {
			continue
		}
		if markAnthropicMessageCache(m) {
			marked++
		}
	}
}

func markAnthropicMessageCache(msg map[string]any) bool {
	parts, ok := msg["content"].([]any)
	if !ok || len(parts) == 0 {
		return false
	}
	for i := len(parts) - 1; i >= 0; i-- {
		part := object(parts[i])
		if part == nil {
			continue
		}
		typ := str(part["type"])
		if typ == "thinking" || typ == "redacted_thinking" {
			continue
		}
		if typ == "text" && str(part["text"]) == "" {
			continue
		}
		if _, exists := part["cache_control"]; exists {
			return false
		}
		part["cache_control"] = ephemeralCacheControl()
		return true
	}
	return false
}

// gatewayCacheTargets returns which OpenAI Chat Completions gateway targets
// accept inline ephemeral cache_control markers (e.g. OpenRouter Anthropic and
// Alibaba Qwen models). Gemini and native OpenAI models cache implicitly and
// must not receive explicit tail breakpoints.
func gatewayCacheTargets(vendor, baseURL, model string) (markSystem, markMessages bool) {
	isOpenRouter := vendor == "openrouter" || strings.Contains(strings.ToLower(baseURL), "openrouter.ai")
	if !isOpenRouter {
		return false, false
	}
	id := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(model), "~"))
	switch {
	case strings.HasPrefix(id, "anthropic/"):
		return true, true
	case strings.HasPrefix(id, "qwen/"), strings.HasPrefix(id, "alibaba/qwen"):
		return true, true
	default:
		return false, false
	}
}

// applyGatewayChatCacheControl injects OpenRouter-compatible cache_control
// markers into Chat Completions system and trailing message content parts.
func applyGatewayChatCacheControl(body map[string]any, vendor, baseURL, model string) {
	markSystem, markMessages := gatewayCacheTargets(vendor, baseURL, model)
	if !markSystem && !markMessages {
		return
	}
	msgs, ok := body["messages"].([]any)
	if !ok || len(msgs) == 0 {
		return
	}
	if markSystem {
		if first := object(msgs[0]); first != nil && str(first["role"]) == "system" {
			markChatMessageCache(first)
		}
	}
	if markMessages {
		for i := len(msgs) - 1; i >= 0; i-- {
			m := object(msgs[i])
			if m == nil || str(m["role"]) == "system" {
				continue
			}
			if markChatMessageCache(m) {
				break
			}
		}
	}
}

func markChatMessageCache(msg map[string]any) bool {
	switch c := msg["content"].(type) {
	case string:
		if c == "" {
			return false
		}
		msg["content"] = []any{
			map[string]any{
				"type":          "text",
				"text":          c,
				"cache_control": ephemeralCacheControl(),
			},
		}
		return true
	case []any:
		for i := len(c) - 1; i >= 0; i-- {
			part := object(c[i])
			if part == nil || str(part["type"]) != "text" || str(part["text"]) == "" {
				continue
			}
			part["cache_control"] = ephemeralCacheControl()
			return true
		}
	}
	return false
}
