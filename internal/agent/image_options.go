package agent

import (
	"slices"
	"strings"
)

// ImageControls describes a single route. Tiers and pixel sizes are mutually
// exclusive. A pixel size already determines both axes, including the aspect.
type ImageControls struct {
	Tiers, Pixels, Ratios, Quality           []string
	Thinking, Background, Format, Complexity bool
	NoSize                                   bool
}

const GeminiNanoBanana21 = "gemini-nano-banana-2.1"

// Google lists image thinking levels separately from text model reasoning.
// https://aistudio.google.com/docs/image-generation#thinking-levels
func geminiImageControls(id string, c Capabilities) ImageControls {
	id = strings.TrimSuffix(strings.TrimPrefix(id, "models/"), "-preview")
	opts := ImageControls{
		Tiers:  []string{"1K", "2K", "4K"},
		Ratios: []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "4:5", "5:4", "21:9"},
	}
	switch id {
	case GeminiNanoBanana3, GeminiNanoBanana21:
		opts.Quality = []string{"minimal", "medium", "high"}
		if id == GeminiNanoBanana3 {
			opts.Tiers = append(opts.Tiers, "8K")
			opts.Background = true
		}
	case "gemini-3.1-flash-image":
		opts.Tiers = []string{"512", "1K", "2K", "4K"}
		opts.Quality = []string{"minimal", "high"}
	case "gemini-3.1-flash-lite-image":
		opts.Tiers = []string{"1K"}
		opts.Quality = []string{"minimal", "high"}
	case "gemini-2.5-flash-image":
		opts.Tiers = []string{"1K"}
	}
	switch id {
	case GeminiNanoBanana3, GeminiNanoBanana21, "gemini-3.1-flash-image":
		opts.Ratios = append(opts.Ratios, "4:1", "1:4", "8:1", "1:8")
	}
	if c.Reasoning == Unsupported {
		opts.Quality = nil
	} else if len(c.Efforts) != 0 {
		opts.Quality = slices.DeleteFunc(opts.Quality, func(level string) bool { return !slices.Contains(c.Efforts, level) })
	}
	opts.Thinking = len(opts.Quality) > 0
	return opts
}

// ImageOptions follows the effective media protocol, including connections
// whose image requests use a different protocol than their conversations.
func ImageOptions(protocol, vendor, model string, c Capabilities) ImageControls {
	id := strings.TrimPrefix(model, "models/")
	if protocol == Gemini {
		if strings.HasPrefix(id, "imagen") {
			return ImageControls{NoSize: true, Ratios: []string{"1:1", "16:9", "9:16", "4:3", "3:4"}}
		}
		return geminiImageControls(id, c)
	}
	if vendor == "xai" && (protocol == Chat || protocol == Media) {
		opts := ImageControls{
			Tiers:  []string{"1K", "2K"},
			Ratios: []string{"auto", "1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "2:1", "1:2", "19.5:9", "9:19.5", "20:9", "9:20", "21:9", "5:2"},
		}
		if id == "grok-imagine-image-2.0" {
			opts.Quality = []string{"low", "medium"}
		}
		return opts
	}
	if protocol == Chat && vendor == "openrouter" {
		if strings.HasPrefix(id, "google/gemini-") {
			opts := geminiImageControls(strings.TrimPrefix(id, "google/"), c)
			// OpenRouter exposes reasoning.effort, not Gemini's thinkingConfig.
			opts.Background = false
			if len(c.Efforts) == 0 {
				opts.Quality, opts.Thinking = nil, false
			}
			return opts
		}
		return ImageControls{Tiers: []string{"1K", "2K", "4K"}, Ratios: []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3"}, Quality: []string{"low", "medium", "high"}}
	}
	opts := ImageControls{Pixels: []string{"auto", "1024x1024", "1536x1024", "1024x1536"}, Quality: []string{"low", "medium", "high"}}
	switch {
	case protocol == Responses:
		opts.Format = true
	case strings.HasPrefix(id, "gpt-image-"):
		opts.Format = true
		if strings.HasPrefix(id, "gpt-image-2") {
			opts.Pixels = append(opts.Pixels, "1536x864", "864x1536", "1792x1024", "1024x1792", "2048x2048", "3840x2160", "2160x3840")
		}
		switch id {
		case "gpt-image-2.5-sunburst", "gpt-image-2.5-flare", "gpt-image-2.6-sunburst", "gpt-image-2.6-flare":
			opts.Quality = append(opts.Quality, "xhigh", "max")
			opts.Background, opts.Complexity = true, true
		}
	case id == "dall-e-3":
		opts.Pixels = []string{"1024x1024", "1792x1024", "1024x1792"}
		opts.Quality = []string{"standard", "hd"}
	case id == "dall-e-2":
		opts.Pixels = []string{"1024x1024", "512x512", "256x256"}
		opts.Quality = nil
	default:
		// Keep the existing options for third-party Images-compatible gateways.
		opts.Pixels = append(opts.Pixels, "1792x1024", "1024x1792")
		opts.Quality = append(opts.Quality, "standard", "hd")
	}
	return opts
}
