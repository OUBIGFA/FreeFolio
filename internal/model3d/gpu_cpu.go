//go:build !windows && !goffi_static

package model3d

import (
	"context"
	"errors"
	"image"
)

// Session renders a Model on platforms built without the wgpu backend
// (avoiding fakecgo symbol collision with MyGo's purego on Linux/macOS
// unless built with -tags goffi_static).
type Session struct {
	model  *Model
	closed bool
}

// NewSession creates a CPU-backed 3D rendering session.
func (m *Model) NewSession() (*Session, error) {
	if m == nil {
		return nil, errors.New("nil 3D model")
	}
	return &Session{model: m}, nil
}

// GPU reports whether this session renders on hardware GPU.
func (s *Session) GPU() bool { return false }

// Backend returns the active renderer backend name.
func (s *Session) Backend() string { return "CPU" }

// Close marks the session closed.
func (s *Session) Close() {
	if s != nil {
		s.closed = true
	}
}

// RenderInto renders one frame into dst (reusing its backing buffer when sized).
func (s *Session) RenderInto(ctx context.Context, v View, dst *image.RGBA) (*image.RGBA, error) {
	if s == nil || s.closed {
		return nil, errors.New("3D render session closed")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateView(v); err != nil {
		return nil, err
	}
	im, err := s.model.renderCPU(ctx, v)
	if err != nil {
		return nil, err
	}
	return nrgbaToRGBA(im, dst), nil
}

func renderOneShotGPU(ctx context.Context, m *Model, v View) (*image.NRGBA, error) {
	return nil, errors.New("gpu backend disabled on this build")
}
