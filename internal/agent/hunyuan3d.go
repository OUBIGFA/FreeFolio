package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

const Hunyuan3D = "hunyuan-3d"

type ThreeDRequest struct {
	Prompt     string
	Image      []byte
	ViewImages map[string][]byte
	Options    model3d.Options
	TaskID     string
}
type ThreeDAsset struct {
	Format string
	Data   []byte
}

// Pin3DKey applies the connection strategy once, then matches the same key on
// resume. Only its fingerprint is kept with a task, never the credential itself.
func (s Settings) Pin3DKey(fingerprint string) (Settings, string, error) {
	keys := []string{s.APIKey}
	if len(s.APIKeys) > 0 {
		keys = s.keyOrder()
	}
	for _, key := range keys {
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
		if fingerprint == "" || fingerprint == hash {
			s.APIKey = key
			s.APIKeys = nil
			return s, hash, nil
		}
	}
	return s, "", errors.New("the API key used by this 3D task is no longer configured")
}

// Hunyuan3DModel is the documented model, not inferred from a model-list name.
func Hunyuan3DModel() ModelInfo {
	return ModelInfo{ID: "hy-3d-3.6", Name: "Hy3D 3.6", Enabled: true, Source: "https://cloud.tencent.com/document/product/1823/141364", Capabilities: Capabilities{Tools: Unsupported, Input: []string{"text", "image"}, Output: []string{"3d"}}}
}

func threeDBody(req ThreeDRequest) (map[string]any, error) {
	p := req.Options
	mode := p.Input
	if mode == "" {
		mode = "text"
		if len(req.Image) > 0 || p.Views[0] != "" {
			mode = "image"
		}
	}
	if !slices.Contains([]string{"text", "image", "multi"}, mode) {
		return nil, errors.New("invalid 3D input mode")
	}
	body := map[string]any{"model": "hy-3d-3.6"}
	validURL := func(s string) bool {
		u, err := url.Parse(s)
		return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
	}
	validateImage := func(raw []byte) error {
		cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
		if err != nil || !slices.Contains([]string{"jpeg", "png", "webp"}, format) || len(raw) > 6<<20 || cfg.Width < 128 || cfg.Height < 128 || cfg.Width > 5000 || cfg.Height > 5000 {
			return errors.New("3D image must be PNG, JPEG or WebP, 128–5000 pixels per side and at most 6 MiB")
		}
		return nil
	}
	switch mode {
	case "text":
		if strings.TrimSpace(req.Prompt) == "" || utf8.RuneCountInString(req.Prompt) > 1024 || len(req.Image) > 0 {
			return nil, errors.New("3D text input requires 1 to 1024 characters and no images")
		}
		body["prompt"] = req.Prompt
	case "image":
		if strings.TrimSpace(req.Prompt) != "" {
			return nil, errors.New("3D image input cannot include a text prompt")
		}
		if len(req.Image) > 0 {
			if p.Views[0] != "" {
				return nil, errors.New("choose one input image or URL")
			}
			if err := validateImage(req.Image); err != nil {
				return nil, err
			}
			body["image_base64"] = base64.StdEncoding.EncodeToString(req.Image)
		} else {
			if !validURL(p.Views[0]) {
				return nil, errors.New("3D image URL must use HTTPS")
			}
			body["image_url"] = p.Views[0]
		}
	case "multi":
		if req.Prompt != "" {
			return nil, errors.New("3D multi-view input cannot include a text prompt")
		}
		frontRaw := req.ViewImages["front"]
		if len(frontRaw) == 0 {
			frontRaw = req.Image
		}
		if len(frontRaw) > 0 {
			if p.Views[0] != "" {
				return nil, errors.New("choose one input image or URL")
			}
			if err := validateImage(frontRaw); err != nil {
				return nil, err
			}
			body["image_base64"] = base64.StdEncoding.EncodeToString(frontRaw)
		} else {
			if !validURL(p.Views[0]) {
				return nil, errors.New("3D multi-view input requires a front view image or HTTPS URL")
			}
			body["image_url"] = p.Views[0]
		}
		var views []any
		for i, name := range []string{"back", "left", "right", "top", "bottom", "left_front", "right_front"} {
			raw := req.ViewImages[name]
			value := p.Views[i+1]
			if len(raw) > 0 && value != "" {
				return nil, errors.New("choose one input image or URL")
			}
			if len(raw) > 0 {
				if err := validateImage(raw); err != nil {
					return nil, err
				}
				views = append(views, map[string]string{"view_type": name, "view_image_base64": base64.StdEncoding.EncodeToString(raw)})
			} else if value != "" {
				if !validURL(value) {
					return nil, errors.New("3D view URL must use HTTPS")
				}
				views = append(views, map[string]string{"view_type": name, "view_image_url": value})
			}
		}
		if len(views) == 0 {
			return nil, errors.New("3D multi-view input requires another view besides the front")
		}
		body["multi_view_images"] = views
	}
	kind := p.GenerateType
	if kind == "" {
		kind = "Normal"
	}
	if kind != "Normal" && kind != "Geometry" {
		return nil, errors.New("invalid 3D generation type")
	}
	body["generate_type"] = kind
	faces := p.FaceCount
	if faces == 0 {
		faces = 2000000
	}
	if faces < 1000 || faces > 2000000 {
		return nil, errors.New("3D target face count must be 1000 to 2000000")
	}
	body["face_count"] = faces
	body["face_strict_mode"] = p.StrictFaces
	if p.Style != "" {
		if mode != "text" || !slices.Contains([]string{"qinghuaci", "china_style", "sculpture", "cartoon", "cyberpunk"}, p.Style) {
			return nil, errors.New("3D style requires text input and a supported style")
		}
		body["style"] = p.Style
	}
	if kind == "Normal" {
		size := p.TextureSize
		if size == "" {
			size = "4k"
		}
		format := p.TextureFormat
		if format == "" {
			format = "jpeg"
		}
		if !slices.Contains([]string{"2k", "4k", "8k"}, size) || !slices.Contains([]string{"png", "jpeg", "jpg", "webp"}, format) {
			return nil, errors.New("unsupported 3D texture size or format")
		}
		body["enable_pbr"] = p.PBR
		body["seam_less"] = p.Seamless
		body["tex_res"] = size
		body["tex_fmt"] = format
		body["bake_lighting"] = p.BakeLighting
		if p.AO < 0 || p.AO > 1 || p.AO != p.AO || p.AO != 0 && mode != "multi" {
			return nil, errors.New("3D ambient occlusion requires multi-view input and strength 0 to 1")
		}
		if mode == "multi" {
			body["ao_strength"] = p.AO
		}
	}
	if p.ResultFormat != "" {
		if !slices.Contains([]string{"stl", "usdz", "fbx"}, p.ResultFormat) {
			return nil, errors.New("unsupported 3D export format")
		}
		body["result_format"] = p.ResultFormat
	}
	return body, nil
}

// Generate3D submits once and then only polls that task. A retry with TaskID never
// submits again. The callback lets the caller retain the ID before polling.
func (s Settings) Generate3D(ctx context.Context, req ThreeDRequest, progress func(id, status string)) (assets []ThreeDAsset, err error) {
	if s.Protocol != Hunyuan3D || s.Model != "hy-3d-3.6" {
		return nil, ErrMediaUnsupported
	}
	if err := s.Check(); err != nil {
		return nil, err
	}
	if progress == nil {
		progress = func(string, string) {}
	}
	if len(s.APIKeys) > 0 {
		s.APIKey = s.APIKeys[0]
	}
	// Service JSON can include an error even with HTTP 200. Keep credentials
	// out of both those errors and failed-job messages saved in the board.
	defer func() {
		if err != nil && s.APIKey != "" && strings.Contains(err.Error(), s.APIKey) {
			if api, ok := err.(*APIError); ok {
				copy := *api
				copy.Message = redact3DError(copy.Message, s.APIKey)
				err = &copy
			} else {
				err = errors.New(redact3DError(err.Error(), s.APIKey))
			}
		}
	}()
	id := strings.TrimSpace(req.TaskID)
	if id == "" {
		body, err := threeDBody(req)
		if err != nil {
			return nil, err
		}
		// The pinned key owns the entire task, including later resume.
		result, err := s.postJSON(ctx, s.base()+"/3d/submit", body)
		if err != nil {
			return nil, err
		}
		id = str(result["id"])
		if id == "" {
			return nil, errors.New("3D service did not return a task ID")
		}
		progress(id, str(result["status"]))
	}
	for attempt := 0; attempt < maxMediaPolls; attempt++ {
		if err := s.wait(ctx, attempt); err != nil {
			return nil, err
		}
		result, err := s.postJSON(ctx, s.base()+"/3d/query", map[string]any{"model": s.Model, "id": id})
		if err != nil {
			return nil, err
		}
		status := str(result["status"])
		progress(id, status)
		switch status {
		case "queued", "in_progress":
			continue
		case "failed":
			return nil, fmt.Errorf("3D generation failed: %s", redact3DError(str(object(result["error"])["message"]), s.APIKey))
		case "completed":
			var assets []ThreeDAsset
			seen := map[string]bool{}
			for _, raw := range array(result["data"]) {
				item := object(raw)
				format := strings.ToLower(str(item["type"]))
				if !slices.Contains([]string{"glb", "obj", "stl", "usdz", "fbx"}, format) || seen[format] {
					continue
				}
				seen[format] = true
				asset, err := s.download(ctx, str(item["url"]))
				if err != nil {
					return nil, err
				}
				if len(asset.Data) == 0 {
					return nil, errors.New("empty 3D result")
				}
				if err := model3d.ValidateAsset(format, asset.Data); err != nil {
					return nil, err
				}
				assets = append(assets, ThreeDAsset{Format: format, Data: asset.Data})
			}
			if len(assets) == 0 {
				return nil, errors.New("3D service returned no model file")
			}
			// Prefer a GLB as the displayed result; companion formats remain available.
			slices.SortStableFunc(assets, func(a, b ThreeDAsset) int {
				if a.Format == "glb" && b.Format != "glb" {
					return -1
				}
				if b.Format == "glb" && a.Format != "glb" {
					return 1
				}
				return 0
			})
			return assets, nil
		default:
			return nil, fmt.Errorf("unknown 3D task status %q", status)
		}
	}
	return nil, errors.New("3D task is still pending; retry to query the same task")
}

func redact3DError(text, key string) string {
	if key != "" {
		return strings.ReplaceAll(text, key, "[redacted]")
	}
	return text
}
