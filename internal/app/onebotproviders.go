package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
)

// aiKeyring is credentials/ai-api-key: each connection's API keys by its ID.
// Version 1 held one key per connection; it reads as a list of one.
// Disabled lists the keys of a connection the user turned off: kept, but
// never sent. Earlier builds ignore it and use every key.
type aiKeyring struct {
	Version  int                 `json:"version"`
	Keys     map[string][]string `json:"keys"`
	Disabled map[string][]string `json:"disabled,omitempty"`
}

// Active are the keys of the connection id that requests use.
func (k aiKeyring) Active(id string) []string {
	return slices.DeleteFunc(slices.Clone(k.Keys[id]), func(key string) bool { return slices.Contains(k.Disabled[id], key) })
}

// ActiveKeys are every connection's active keys, by connection ID.
func (k aiKeyring) ActiveKeys() map[string][]string {
	out := make(map[string][]string, len(k.Keys))
	for id := range k.Keys {
		out[id] = k.Active(id)
	}
	return out
}

// Legacy plaintext credentials are deliberately not reused. A malformed new
// keyring is an error, not permission to discard its other connections.
func (ob *qaState) readAIKeys() (aiKeyring, error) {
	out := aiKeyring{Version: 2, Keys: map[string][]string{}}
	if ob.secrets == nil {
		return out, errors.New(i18n.T("本地凭据存储不可用"))
	}
	data, err := ob.secrets.Get(apiKeySecret)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if !strings.HasPrefix(strings.TrimSpace(string(data)), "{") {
		return out, nil
	}
	var raw struct {
		Version  int                 `json:"version"`
		Keys     json.RawMessage     `json:"keys"`
		Disabled map[string][]string `json:"disabled"`
	}
	if err = json.Unmarshal(data, &raw); err != nil {
		return out, err
	}
	invalid := errors.New(i18n.T("OneBot 凭据格式无效"))
	switch raw.Version {
	case 1:
		var single map[string]string
		if json.Unmarshal(raw.Keys, &single) != nil || single == nil {
			return out, invalid
		}
		for id, key := range single {
			out.Keys[id] = []string{key}
		}
	case 2:
		if json.Unmarshal(raw.Keys, &out.Keys) != nil || out.Keys == nil {
			return out, invalid
		}
		out.Disabled = raw.Disabled
	default:
		return out, invalid
	}
	return out, nil
}

func (ob *qaState) writeAIKeys(keys aiKeyring) error {
	if len(keys.Keys) == 0 {
		return ob.secrets.Delete(apiKeySecret)
	}
	keys.Version = 2
	data, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	return ob.secrets.Set(apiKeySecret, data)
}

func (ob *qaState) qaSettings() agent.Settings {
	c := ob.host.preferences().AI.Current()
	if c == nil {
		return agent.Settings{}
	}
	if c.Protocol == agent.ChatGPT {
		return ob.host.chatGPT().chatGPTSettings()
	}
	q := ob
	if !q.keyRead || q.keyID != c.ID {
		q.keyRead = true
		q.keyID = c.ID
		q.keys = nil
		keys, err := ob.readAIKeys()
		q.keyErr = err
		if err == nil {
			q.keys, q.keysOff = keys.Keys[c.ID], keys.Disabled[c.ID]
		}
	}
	active := slices.DeleteFunc(slices.Clone(q.keys), func(key string) bool { return slices.Contains(q.keysOff, key) })
	s := agent.Settings{ConnectionID: c.ID, BaseURL: strings.TrimSpace(c.BaseURL), Model: c.Model, APIKeys: active, KeyStrategy: c.KeyStrategy, Protocol: c.ProtocolFor(c.Model), Vendor: c.Vendor, Parameters: c.Parameters}
	if len(active) > 0 {
		s.APIKey = active[0]
	}
	if c.Parameters.Temperature != nil {
		value := *c.Parameters.Temperature
		s.Parameters.Temperature = &value
	}
	if m := c.CurrentModel(); m != nil {
		s.Capabilities = m.Capabilities
		s.MatchReasoning()
		if !m.Enabled {
			s.Model = ""
		}
	} else {
		s.Model = ""
	}
	return s
}

// splitAPIKeys reads the keys pasted into the field: one or several,
// separated by commas, spaces or lines, as gateways list them.
func splitAPIKeys(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == '，' || r == ';' || unicode.IsSpace(r) })
}

// saveAIKey adds the field's keys to the connection's, skipping any it
// already has.
func (ob *qaState) saveAIKey() error {
	added := splitAPIKeys(ob.keyInput)
	if len(added) == 0 {
		return nil
	}
	c := ob.host.preferences().AI.Current()
	if c == nil {
		return errors.New(i18n.T("请先添加供应商"))
	}
	keys, err := ob.readAIKeys()
	var list []string
	if err == nil {
		list = keys.Keys[c.ID]
		for _, key := range added {
			if !slices.Contains(list, key) {
				list = append(list, key)
			}
		}
		keys.Keys[c.ID] = list
		err = ob.writeAIKeys(keys)
	}
	if err != nil {
		ob.host.notify("无法保存 API Key：%s", err.Error())
		return fmt.Errorf(i18n.T("无法保存 API Key：%s"), err.Error())
	}
	ob.keys, ob.keysOff, ob.keyID, ob.keyRead, ob.keyErr, ob.keyInput = list, keys.Disabled[c.ID], c.ID, true, nil, ""
	return nil
}

// setAIKeyEnabled turns one key of the current connection on or off; an
// off key stays saved but no request uses it.
func (ob *qaState) setAIKeyEnabled(key string, on bool) {
	c := ob.host.preferences().AI.Current()
	if c == nil {
		return
	}
	keys, err := ob.readAIKeys()
	if err == nil {
		off := slices.DeleteFunc(slices.Clone(keys.Disabled[c.ID]), func(k string) bool { return k == key })
		if !on {
			off = append(off, key)
		}
		if keys.Disabled == nil {
			keys.Disabled = map[string][]string{}
		}
		if len(off) == 0 {
			delete(keys.Disabled, c.ID)
		} else {
			keys.Disabled[c.ID] = off
		}
		err = ob.writeAIKeys(keys)
	}
	if err != nil {
		ob.host.notify("无法保存 API Key：%s", err.Error())
		return
	}
	ob.keyRead = false
	ob.qaSettings()
}

func (ob *qaState) deleteAIKey(id string) error {
	keys, err := ob.readAIKeys()
	if err != nil {
		return err
	}
	delete(keys.Keys, id)
	delete(keys.Disabled, id)
	return ob.writeAIKeys(keys)
}

// removeAIKey removes one key of the current connection.
func (ob *qaState) removeAIKey(key string) {
	c := ob.host.preferences().AI.Current()
	if c == nil {
		return
	}
	keys, err := ob.readAIKeys()
	if err == nil {
		list := slices.DeleteFunc(slices.Clone(keys.Keys[c.ID]), func(k string) bool { return k == key })
		if len(list) == 0 {
			delete(keys.Keys, c.ID)
		} else {
			keys.Keys[c.ID] = list
		}
		if off := slices.DeleteFunc(slices.Clone(keys.Disabled[c.ID]), func(k string) bool { return k == key }); len(off) == 0 {
			delete(keys.Disabled, c.ID)
		} else {
			keys.Disabled[c.ID] = off
		}
		err = ob.writeAIKeys(keys)
	}
	if err != nil {
		ob.host.notify("无法移除 API Key：%s", err.Error())
		return
	}
	ob.keyRead = false
	delete(ob.keyShown, key)
	ob.qaSettings()
}

func (ob *qaState) addAIConnection(preset string) {
	p := agent.PresetOf(preset)
	protocol := p.Protocol
	if protocol == "" {
		protocol = agent.Chat
	}
	base, name := p.BaseURL, p.Name
	if p.Protocol == agent.ChatGPT {
		for suffix := 2; slices.ContainsFunc(ob.host.preferences().AI.Connections, func(c prefs.AIConnection) bool { return c.Name == name }); suffix++ {
			name = fmt.Sprintf("%s %d", p.Name, suffix)
		}
	}
	c := prefs.AIConnection{ID: model.NewID(), Name: name, Vendor: preset, Protocol: protocol, BaseURL: base}
	if protocol == agent.Hunyuan3D {
		c.Model = "hy-3d-3.6"
		c.Models = []agent.ModelInfo{agent.Hunyuan3DModel()}
	}
	ob.host.preferences().AI.Connections = append(ob.host.preferences().AI.Connections, c)
	ob.selectAIConnection(c.ID)
	ob.settingsTab = oneBotProviderTab
}

func (ob *qaState) selectAIConnection(id string) {
	if ob.host.preferences().AI.Find(id) == nil {
		return
	}
	ob.cancelModelFetch()
	ob.host.preferences().AI.Active = id
	ob.keyRead = false
	ob.keyInput = ""
	ob.manualName = ""
	ob.modelSearch = ""
	ob.capabilityModel = ""
	ob.clearModelsFor = ""
	ob.modelsFor = ""
	ob.modelsErr = nil
	ob.catalogErr = nil
	ob.host.savePrefs()
	loaded := ob.host.chatGPT().loaded[id]
	ob.host.chatGPT().loadChatGPTSession(id, false)
	if loaded && ob.host.preferences().AI.Current().Protocol == agent.ChatGPT && ob.host.chatGPT().chatGPTSession().Sharing {
		ob.fetchModels()
	}
}

// useDefaultModel switches OneBot to its default model, as each new
// conversation begins.
func (ob *qaState) useDefaultModel() {
	ai := &ob.host.preferences().AI
	previous := ai.Active
	changed, connChanged := ai.UseDefaultModel()
	if !changed {
		return
	}
	if connChanged {
		// Selecting the provider again resets its settings state.
		next := ai.Active
		ai.Active = previous
		ob.selectAIConnection(next)
	}
	ob.host.savePrefs()
}

// ensureDefaultModelFallback falls back to DefaultModel only when the user's
// currently selected model or provider is missing or disabled.
func (ob *qaState) ensureDefaultModelFallback() {
	ai := &ob.host.preferences().AI
	previous := ai.Active
	changed, connChanged := ai.EnsureDefaultFallback()
	if !changed {
		if ai.DefaultModel == nil || ob.qaReady() == nil {
			return
		}
		// Avoid switching away while a ChatGPT login is in flight or when the
		// credential store itself could not be read.
		if ob.keyErr != nil {
			return
		}
		if cur := ai.Current(); cur != nil && cur.Protocol == agent.ChatGPT && ob.host.chatGPT().busyID == cur.ID {
			return
		}
		prevModel := ""
		if cur := ai.Current(); cur != nil {
			prevModel = cur.Model
		}
		changed, connChanged = ai.UseDefaultModel()
		if !changed {
			return
		}
		if connChanged {
			next := ai.Active
			ai.Active = previous
			ob.selectAIConnection(next)
		}
		if ob.qaReady() != nil {
			// DefaultModel is not ready either; keep the user's original choice.
			if connChanged {
				ob.selectAIConnection(previous)
			}
			if cur := ai.Find(previous); cur != nil {
				cur.Model = prevModel
			}
			return
		}
		ob.host.savePrefs()
		return
	}
	if connChanged {
		next := ai.Active
		ai.Active = previous
		ob.selectAIConnection(next)
	}
	ob.host.savePrefs()
}

// applyConversationModel restores a conversation's remembered model when valid,
// or falls back to DefaultModel if that model or provider is no longer usable.
func (ob *qaState) applyConversationModel(ref *prefs.AIModelRef) {
	if ref == nil {
		ob.ensureDefaultModelFallback()
		return
	}
	ai := &ob.host.preferences().AI
	previous := ai.Active
	changed, connChanged, ok := ai.SelectModelRef(ref)
	if !ok {
		ob.useDefaultModel()
		return
	}
	if !changed {
		return
	}
	if connChanged {
		next := ai.Active
		ai.Active = previous
		ob.selectAIConnection(next)
	}
	ob.host.savePrefs()
}

func (ob *qaState) removeAIConnection() {
	id := ob.host.preferences().AI.Active
	if id == "" {
		return
	}
	if c := ob.host.preferences().AI.Current(); c != nil && c.Protocol == agent.ChatGPT {
		ob.host.chatGPT().disconnectChatGPT(true)
		return
	}
	if err := ob.deleteAIKey(id); err != nil {
		ob.host.notify("无法移除 API Key：%s", err.Error())
		return
	}
	ob.cancelModelFetch()
	ob.host.preferences().AI.Connections = slices.DeleteFunc(ob.host.preferences().AI.Connections, func(c prefs.AIConnection) bool { return c.ID == id })
	if ref := ob.host.preferences().AI.RenameModel; ref != nil && ref.Connection == id {
		ob.host.preferences().AI.RenameModel = nil
	}
	if ref := ob.host.preferences().AI.ImageModel; ref != nil && ref.Connection == id {
		ob.host.preferences().AI.ImageModel = nil
	}
	ob.host.preferences().AI.Active = ""
	ob.keyRead = false
	ob.keyInput = ""
	if changed, _ := ob.host.preferences().AI.UseDefaultModel(); changed {
		next := ob.host.preferences().AI.Active
		ob.host.preferences().AI.Active = ""
		ob.selectAIConnection(next)
	} else if len(ob.host.preferences().AI.Connections) > 0 {
		ob.selectAIConnection(ob.host.preferences().AI.Connections[0].ID)
	} else {
		ob.host.savePrefs()
	}
}

func modelsKey(s agent.Settings) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s.ConnectionID+"\x00"+s.Protocol+"\x00"+s.BaseURL+"\x00"+s.APIKey)))
}
func (ob *qaState) modelListSettings() agent.Settings {
	s := ob.qaSettings()
	if key := strings.TrimSpace(ob.keyInput); key != "" {
		s.APIKey = key
	}
	return s
}
func (ob *qaState) cancelModelFetch() {
	if ob.modelsCancel != nil {
		ob.modelsCancel()
		ob.modelsCancel = nil
	}
	ob.modelsEpoch++
	ob.modelsBusy = false
}
func (ob *qaState) dropStaleModels() {
	if ob.modelsFor != "" && ob.modelsFor != modelsKey(ob.qaSettings()) {
		ob.cancelModelFetch()
		ob.modelsFor = ""
		ob.modelsErr = nil
	}
}

func (ob *qaState) fetchModels() {
	q := ob
	if q.modelsBusy {
		return
	}
	c := ob.host.preferences().AI.Current()
	if c == nil {
		return
	}
	if strings.TrimSpace(q.keyInput) != "" {
		if err := ob.saveAIKey(); err != nil {
			q.modelsErr = err
			return
		}
	}
	s := ob.qaSettings()
	if err := s.CheckService(); err != nil {
		q.modelsErr = err
		return
	}
	ob.cancelModelFetch()
	epoch := q.modelsEpoch
	id, key := c.ID, modelsKey(s)
	q.modelsFor = key
	q.modelsBusy = true
	q.modelsErr = nil
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	q.modelsCancel = cancel
	load := q.listModels
	var catalogErr error
	if load == nil {
		load = func(s agent.Settings) ([]agent.ModelInfo, error) {
			models, err := s.DiscoverModels(ctx)
			if err != nil {
				return nil, err
			}
			if s.Protocol != agent.ChatGPT && s.Protocol != agent.Hunyuan3D && s.Vendor != "" && s.Vendor != "custom" && s.Vendor != "ollama" {
				var catalog []agent.ModelInfo
				catalog, catalogErr = agent.FetchCatalog(ctx, s.Vendor)
				if catalogErr == nil {
					byID := map[string]agent.ModelInfo{}
					for _, m := range catalog {
						byID[m.ID] = m
					}
					for i, m := range models {
						if fallback, ok := agent.MatchCatalogModel(m, byID); ok {
							models[i] = agent.MergeModelInfo(m, fallback)
						}
					}
				}
			}
			return models, nil
		}
	}
	done := func(models []agent.ModelInfo, err error) {
		defer cancel()
		if q.modelsEpoch != epoch {
			return
		}
		q.modelsBusy = false
		q.modelsCancel = nil
		c := ob.host.preferences().AI.Find(id)
		if c == nil || ob.host.preferences().AI.Active != id || modelsKey(ob.qaSettings()) != key {
			q.modelsFor = ""
			return
		}
		q.modelsErr = err
		q.catalogErr = catalogErr
		if s.Protocol == agent.ChatGPT {
			ob.host.chatGPT().loadChatGPTSession(id, true)
		}
		if err != nil {
			return
		}
		old := map[string]agent.ModelInfo{}
		for _, m := range c.Models {
			old[m.ID] = m
		}
		var merged []agent.ModelInfo
		seen := map[string]bool{}
		for _, m := range models {
			if m.ID == "" || seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			if prior, ok := old[m.ID]; ok {
				if prior.UserOverride {
					m = prior
				} else {
					m = agent.MergeModelInfo(m, prior)
					m.Enabled = prior.Enabled
				}
			}
			merged = append(merged, m)
		}
		for _, m := range c.Models {
			if s.Protocol != agent.ChatGPT && !seen[m.ID] && (m.Enabled || m.Source == "user") {
				merged = append(merged, m)
			}
		}
		if s.Protocol != agent.ChatGPT {
			slices.SortFunc(merged, func(a, b agent.ModelInfo) int { return strings.Compare(a.ID, b.ID) })
		}
		c.Models = merged
		if s.Protocol == agent.ChatGPT && !seen[c.Model] {
			c.Model = ""
		}
		q.models = models
		ob.host.savePrefs()
	}
	if q.sync || ob.host.window() == nil {
		done(load(s))
		return
	}
	go func() { models, err := load(s); windowUpdate(ob.host.window())(func() { done(models, err) }) }()
}

func (ob *qaState) fetchModelCapabilities() {
	c := ob.host.preferences().AI.Current()
	if c == nil || c.Protocol == agent.ChatGPT || ob.modelsBusy {
		return
	}
	s := ob.qaSettings()
	id := c.ID
	ob.cancelModelFetch()
	epoch := ob.modelsEpoch
	ob.modelsBusy = true
	ob.catalogErr = nil
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	ob.modelsCancel = cancel
	done := func(models []agent.ModelInfo, err error) {
		defer cancel()
		if ob.modelsEpoch != epoch {
			return
		}
		ob.modelsBusy = false
		ob.modelsCancel = nil
		ob.catalogErr = err
		c := ob.host.preferences().AI.Find(id)
		if err != nil || c == nil {
			return
		}
		byID := map[string]agent.ModelInfo{}
		for _, m := range models {
			byID[m.ID] = m
		}
		for i, m := range c.Models {
			if fallback, ok := agent.MatchCatalogModel(m, byID); ok {
				c.Models[i] = agent.MergeModelInfo(m, fallback)
			}
		}
		ob.host.savePrefs()
	}
	if ob.sync || ob.host.window() == nil {
		done(agent.FetchCatalog(ctx, s.Vendor))
		return
	}
	go func() {
		models, err := agent.FetchCatalog(ctx, s.Vendor)
		windowUpdate(ob.host.window())(func() { done(models, err) })
	}()
}

// enrichMissingModelCapabilities refreshes models.dev metadata in the
// background once at startup for enabled models whose saved record lacks
// catalog capabilities (for example newly aliased provider models).
func (ob *qaState) enrichMissingModelCapabilities() {
	if ob.sync || ob.host.window() == nil {
		return
	}
	var vendors []string
	for _, c := range ob.host.preferences().AI.Connections {
		if c.Protocol == agent.ChatGPT || c.Protocol == agent.Hunyuan3D || c.Vendor == "" || c.Vendor == "custom" || c.Vendor == "ollama" {
			continue
		}
		needsCatalog := false
		for _, m := range c.Models {
			if m.Enabled && !m.UserOverride && !strings.Contains(m.Source, "models.dev") {
				needsCatalog = true
				break
			}
		}
		if needsCatalog && !slices.Contains(vendors, c.Vendor) {
			vendors = append(vendors, c.Vendor)
		}
	}
	if len(vendors) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		fetched := map[string]map[string]agent.ModelInfo{}
		for _, vendor := range vendors {
			models, err := agent.FetchCatalog(ctx, vendor)
			if err != nil || len(models) == 0 {
				continue
			}
			byID := map[string]agent.ModelInfo{}
			for _, m := range models {
				byID[m.ID] = m
			}
			fetched[vendor] = byID
		}
		if len(fetched) == 0 {
			return
		}
		windowUpdate(ob.host.window())(func() {
			changed := false
			conns := ob.host.preferences().AI.Connections
			for ci := range conns {
				byID, ok := fetched[conns[ci].Vendor]
				if !ok {
					continue
				}
				for mi, m := range conns[ci].Models {
					if m.UserOverride {
						continue
					}
					if fallback, found := agent.MatchCatalogModel(m, byID); found {
						merged := agent.MergeModelInfo(m, fallback)
						if !reflect.DeepEqual(merged, m) {
							conns[ci].Models[mi] = merged
							changed = true
						}
					}
				}
			}
			if changed {
				ob.host.savePrefs()
			}
		})
	}()
}

func (ob *qaState) addManualAIModel() {
	c := ob.host.preferences().AI.Current()
	id := strings.TrimSpace(ob.manualName)
	if c == nil || id == "" {
		return
	}
	for i := range c.Models {
		if c.Models[i].ID == id {
			c.Models[i].Enabled = true
			if !agent.IsNonChatMediaModel(c.Protocol, c.Models[i]) {
				c.Model = id
			}
			ob.manualName = ""
			ob.host.savePrefs()
			return
		}
	}
	added := agent.ModelInfo{ID: id, Name: id, Enabled: true, Source: "user"}
	c.Models = append(c.Models, added)
	if !agent.IsNonChatMediaModel(c.Protocol, added) {
		c.Model = id
	}
	ob.manualName = ""
	ob.host.savePrefs()
}

func (ob *qaState) clearProviderModels() {
	conn := ob.host.preferences().AI.Current()
	if conn == nil || ob.clearModelsFor != conn.ID {
		return
	}
	ob.cancelModelFetch()
	conn.Models, conn.Model = nil, ""
	ob.models, ob.modelsErr, ob.catalogErr = nil, nil, nil
	ob.modelsFor, ob.modelSearch, ob.capabilityModel, ob.clearModelsFor = "", "", "", ""
	for role, model := range ob.host.preferences().AI.Whiteboard {
		if model.Connection == conn.ID {
			delete(ob.host.preferences().AI.Whiteboard, role)
		}
	}
	if ref := ob.host.preferences().AI.RenameModel; ref != nil && ref.Connection == conn.ID {
		ob.host.preferences().AI.RenameModel = nil
	}
	if ref := ob.host.preferences().AI.ImageModel; ref != nil && ref.Connection == conn.ID {
		ob.host.preferences().AI.ImageModel = nil
	}
	ob.host.savePrefs()
}
