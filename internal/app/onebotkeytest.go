package app

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
)

type keyTestMode int

const (
	keyTestChat keyTestMode = iota
	keyTestService
	keyTestMedia
	keyTestConfig
)

// keyTest is the last test of one API key of the current provider.
type keyTest struct {
	busy bool
	err  error
	took time.Duration
	mode keyTestMode
	gen  uint64
}

// keyTestTimeout bounds one key's test.
const keyTestTimeout = 30 * time.Second

// keyTestModel picks the enabled model used to verify the connection's API
// keys. It prefers a chat-capable text model (starting with the active model)
// so streaming chat probes never hit image/video models; when only media
// models are enabled, it returns that model with isChat=false so callers use
// lightweight authenticated verification (or the explicit media test for
// Media-protocol connections). Returns (nil, false) when no model is enabled.
func (ob *qaState) keyTestModel(c *prefs.AIConnection) (*agent.ModelInfo, bool) {
	if c == nil || c.Protocol == agent.ChatGPT || c.Protocol == agent.Hunyuan3D {
		return nil, false
	}
	if c.Protocol == agent.Media {
		if cur := c.CurrentModel(); cur != nil && cur.Enabled {
			return cur, false
		}
		for i := range c.Models {
			if c.Models[i].Enabled {
				return &c.Models[i], false
			}
		}
		return nil, false
	}
	var firstEnabled, firstChat *agent.ModelInfo
	if cur := c.CurrentModel(); cur != nil && cur.Enabled {
		if !agent.IsNonChatMediaModel(c.Protocol, *cur) {
			return cur, true
		}
		firstEnabled = cur
	}
	for i := range c.Models {
		m := &c.Models[i]
		if !m.Enabled {
			continue
		}
		if firstEnabled == nil {
			firstEnabled = m
		}
		if firstChat == nil && !agent.IsNonChatMediaModel(c.Protocol, *m) {
			firstChat = m
		}
	}
	if firstChat != nil {
		return firstChat, true
	}
	return firstEnabled, false
}

// keyTestSettings builds the base agent.Settings for key testing and reports
// whether the selected test model accepts chat probes.
func (ob *qaState) keyTestSettings(c *prefs.AIConnection) (agent.Settings, *agent.ModelInfo, bool) {
	base := ob.qaSettings()
	m, isChat := ob.keyTestModel(c)
	if m != nil {
		base.Model = m.ID
		base.Protocol = c.ProtocolFor(m.ID)
		base.Capabilities = m.Capabilities
	} else if c != nil && c.Protocol != agent.Hunyuan3D {
		base.Model = ""
		base.Capabilities = agent.Capabilities{}
	}
	return base, m, isChat
}

// testAIKeys tests each of keys alone, all at once; "" tests a service that
// needs no key. Chat models send one minimal message and stop on the first
// delta; non-chat image/video models on multi-modal providers (such as Gemini
// Nano Banana / Imagen / Veo) verify through the protocol's authenticated
// read-only endpoint instead of failing or spending media quota.
func (ob *qaState) testAIKeys(keys ...string) {
	c := ob.host.preferences().AI.Current()
	if c == nil || c.Protocol == agent.ChatGPT {
		return
	}
	q := ob
	base, testModel, isChat := ob.keyTestSettings(c)
	sig := base.Signature()
	if q.keyTestFor != sig {
		q.keyTestFor, q.keyTests = sig, nil
	}
	if q.keyTests == nil {
		q.keyTests = map[string]keyTest{}
	}
	for _, key := range keys {
		if q.keyTests[key].busy {
			continue
		}
		q.keyTestGen++
		gen := q.keyTestGen
		q.keyTests[key] = keyTest{busy: true, gen: gen}
		s := base
		s.APIKey, s.APIKeys, s.Parameters, s.Session = key, nil, agent.Parameters{}, ""
		var provider agent.Provider
		if isChat && s.Protocol != agent.Media && s.Protocol != agent.Hunyuan3D && s.Check() == nil {
			provider = s.NewProvider()
			if q.provider != nil {
				provider = q.provider(s)
			}
		}
		hasModel := testModel != nil
		run := func() (time.Duration, keyTestMode, error) {
			if s.Protocol == agent.Hunyuan3D {
				return 0, keyTestConfig, s.Check()
			}
			if s.Protocol == agent.Media {
				if err := s.Check(); err != nil {
					return 0, keyTestMedia, err
				}
				start := time.Now()
				if !agent.SupportsMedia(s.Protocol, s.Vendor, s.Capabilities, agent.MediaImage) {
					ctx, cancel := context.WithTimeout(context.Background(), keyTestTimeout)
					defer cancel()
					_, err := s.DiscoverModels(ctx)
					return time.Since(start), keyTestService, err
				}
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				defer cancel()
				_, err := s.GenerateMedia(ctx, agent.MediaRequest{Kind: agent.MediaImage, Prompt: "A blue circle on a white background", Count: 1}, nil)
				return time.Since(start), keyTestMedia, err
			}
			if err := s.Check(); err != nil {
				return 0, keyTestChat, err
			}
			if !isChat && hasModel {
				ctx, cancel := context.WithTimeout(context.Background(), keyTestTimeout)
				defer cancel()
				start := time.Now()
				err := s.VerifyModelAccess(ctx)
				return time.Since(start), keyTestService, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), keyTestTimeout)
			defer cancel()
			var answered atomic.Bool
			start := time.Now()
			_, err := provider.Complete(ctx, agent.Request{Messages: []agent.Message{{Role: agent.User, Text: "Hi"}}}, func(agent.Delta) {
				answered.Store(true)
				cancel()
			})
			if answered.Load() {
				err = nil
			}
			return time.Since(start), keyTestChat, err
		}
		done := func(took time.Duration, mode keyTestMode, err error) {
			if q.keyTestFor != sig || q.keyTests[key].gen != gen {
				return
			}
			q.keyTests[key] = keyTest{err: err, took: took, mode: mode, gen: gen}
		}
		if q.sync || ob.host.window() == nil {
			took, mode, err := run()
			done(took, mode, err)
			continue
		}
		go func() {
			took, mode, err := run()
			windowUpdate(ob.host.window())(func() { done(took, mode, err) })
		}()
	}
}

// ensureConnectionActiveModel promotes the first enabled chat model when
// conn.Model was cleared or unchecked while other models remain enabled.
func ensureConnectionActiveModel(conn *prefs.AIConnection) {
	if conn == nil {
		return
	}
	if cur := conn.CurrentModel(); cur != nil && cur.Enabled {
		return
	}
	for i := range conn.Models {
		if conn.Models[i].Enabled && !agent.IsNonChatMediaModel(conn.Protocol, conn.Models[i]) {
			conn.Model = conn.Models[i].ID
			return
		}
	}
	conn.Model = ""
}

// keyTestsCurrent are the key tests made with the provider as it is set
// now: a change of address or model leaves the earlier ones behind.
func (ob *qaState) keyTestsCurrent() map[string]keyTest {
	c := ob.host.preferences().AI.Current()
	if c == nil {
		return nil
	}
	base, _, _ := ob.keyTestSettings(c)
	if ob.keyTestFor != base.Signature() {
		return nil
	}
	return ob.keyTests
}

// keyTestsBusy reports a test still running for the current provider.
func (ob *qaState) keyTestsBusy() bool {
	for _, r := range ob.keyTestsCurrent() {
		if r.busy {
			return true
		}
	}
	return false
}

// keyTestOf is the last test of key for the current provider.
func (ob *qaState) keyTestOf(key string) (keyTest, bool) {
	r, ok := ob.keyTestsCurrent()[key]
	return r, ok
}
