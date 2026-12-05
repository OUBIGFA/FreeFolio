package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/clipper"
	"github.com/OUBIGFA/FreeFolio/internal/database"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/templates"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

type clipHost interface {
	appConfig() Config
	backgroundResult(func() func())
	invokeOnMain(context.Context, func() (any, error)) (any, error)
	spaces() *space.State
	preferences() *prefs.Prefs
	qaFeature() *qaState
	isLiveWindow() bool
	resolveTargetSpace(string) (*space.Space, error)
	treeOf(*space.Space) ([]*vault.Node, error)
	spaceTemplates(*space.Space) []templates.Template
	openDBStoreForControl(*space.Space, string) (*database.Store, *document, error)
	readMarkdownForControl(*space.Space, string) (string, bool, error)
	commitMarkdownForControl(*space.Space, string, string) error
	ctlDocCreate([]byte) (any, error)
	ctlDocOrganize([]byte) (any, error)
	ctlDatabaseRecords([]byte) (any, error)
	finishDocPostActions(*space.Space, string, bool, bool, bool)
	writeAssetFor(*document, string, string, []byte) (string, error)
}

type clipperFeature struct {
	host   clipHost
	busy   bool
	status string
}

// organize edits only the saved note's tags and destination. It uses the same
// protected control operations as normal document editing and moving.
func (cf *clipperFeature) organize(raw []byte) (any, error) {
	var p struct {
		Space, Path string
		Dir         *string
		Tags        *[]string
	}
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	sp, err := cf.host.resolveTargetSpace(p.Space)
	if err != nil {
		return nil, err
	}
	if !vault.IsMarkdown(p.Path) {
		return nil, errors.New("organizing a clip requires a Markdown note")
	}
	text, _, err := cf.host.readMarkdownForControl(sp, p.Path)
	if err != nil {
		return nil, err
	}
	if p.Dir != nil {
		if _, err = vault.Resolve(sp.Root, *p.Dir); err != nil {
			return nil, err
		}
	}
	if p.Tags != nil {
		next := database.ApplyFrontmatter(text, func(fm *database.FrontmatterDoc) {
			fm.Set("tags", database.FMValue{Kind: database.FMList, List: *p.Tags})
		})
		if err = cf.host.commitMarkdownForControl(sp, p.Path, next); err != nil {
			return nil, err
		}
	}
	rel := p.Path
	if p.Dir != nil && path.Dir(rel) != strings.TrimSuffix(*p.Dir, "/") && !(path.Dir(rel) == "." && *p.Dir == "") {
		data, _ := json.Marshal(map[string]any{"space": sp.ID, "path": rel, "op": "move", "toDir": *p.Dir})
		result, e := cf.host.ctlDocOrganize(data)
		if e != nil {
			return nil, fmt.Errorf("tags saved but move failed: %w", e)
		}
		if m, ok := result.(map[string]any); ok {
			if target, ok := m["to"].(string); ok {
				rel = target
			}
		}
	}
	return map[string]any{"space": sp.Name, "spaceId": sp.ID, "path": rel}, nil
}

func (cf *clipperFeature) ping() (any, error) {
	activeID, name := "", ""
	if sp := cf.host.spaces().ActiveSpace(); sp != nil {
		activeID, name = sp.ID, sp.Name
	}
	return map[string]any{"version": Version, "protocol": clipper.ProtocolVersion, "live": cf.host.isLiveWindow(), "activeSpaceId": activeID, "activeSpaceName": name, "hostName": clipper.HostName, "aiReady": cf.host.qaFeature().qaReady() == nil, "aiModel": cf.host.qaFeature().qaSettings().Model}, nil
}

// save routes all mutations through the existing control path, including its
// read-only, composition, undo and external-change protections.
func (cf *clipperFeature) save(raw []byte) (any, error) {
	var p struct {
		Space, Mode, Dir, Path, Title, Content, DailyPosition, AppendPosition string
		Frontmatter                                                           map[string]any
		Fields                                                                map[string]any
		Icon, Cover, Template                                                 string
		Pin, Favorite, Open                                                   bool
	}
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	sp, err := cf.host.resolveTargetSpace(p.Space)
	if err != nil {
		return nil, err
	}
	if sp.IsExternal() {
		return nil, errors.New("select a regular space for web clips")
	}
	mode := strings.ToLower(strings.TrimSpace(p.Mode))
	if mode == "" {
		mode = "create"
	}
	// The extension retains this identity for later organization, even if the
	// active space changes after saving. Generic control results omit the ID.
	withTarget := func(result any, err error) (any, error) {
		if err != nil {
			return nil, err
		}
		reply := result.(map[string]any)
		reply["spaceId"], reply["mode"] = sp.ID, mode
		return reply, nil
	}
	if mode == "create" {
		args := map[string]any{"space": sp.ID, "dir": p.Dir, "title": clipper.SafeDocTitle(p.Title), "content": p.Content, "frontmatter": p.Frontmatter, "icon": p.Icon, "cover": p.Cover, "template": p.Template, "pin": p.Pin, "favorite": p.Favorite, "open": p.Open}
		data, _ := json.Marshal(args)
		return withTarget(cf.host.ctlDocCreate(data))
	}
	if mode == "database" {
		data, _ := json.Marshal(map[string]any{"space": sp.ID, "path": p.Path, "op": "add", "title": clipper.SafeDocTitle(p.Title), "body": p.Content, "fields": p.Fields})
		return withTarget(cf.host.ctlDatabaseRecords(data))
	}
	if mode != "append" && mode != "daily" {
		return nil, fmt.Errorf("unsupported clip mode %q", p.Mode)
	}
	rel, position := p.Path, p.AppendPosition
	if mode == "daily" {
		templates.English = i18n.English()
		rel, position = templates.PathFor(time.Now()), p.DailyPosition
		data, _ := json.Marshal(map[string]any{"space": sp.ID, "daily": true})
		if _, err := cf.host.ctlDocCreate(data); err != nil {
			return nil, err
		}
	}
	if !vault.IsMarkdown(rel) {
		return nil, errors.New("append requires a Markdown document")
	}
	current, _, err := cf.host.readMarkdownForControl(sp, rel)
	if err != nil {
		return nil, err
	}
	next := insertClipChunk(current, p.Content, position)
	next = applyMetadataPatch(next, strPtrIfNotEmpty(p.Icon), strPtrIfNotEmpty(p.Cover), nil, nil, p.Frontmatter)
	if err := cf.host.commitMarkdownForControl(sp, rel, next); err != nil {
		return nil, err
	}
	cf.host.finishDocPostActions(sp, rel, p.Pin, p.Favorite, p.Open)
	return map[string]any{"space": sp.Name, "spaceId": sp.ID, "path": rel, "title": vault.Title(rel), "mode": mode}, nil
}

func insertClipChunk(existing, chunk, position string) string {
	if strings.TrimSpace(chunk) == "" {
		return existing
	}
	if position != "top" {
		return strings.TrimRight(existing, "\r\n") + "\n\n" + strings.TrimSpace(chunk) + "\n"
	}
	_, body, hasFM, _ := database.SplitFrontmatter(existing)
	prefix := ""
	if hasFM {
		prefix = existing[:len(existing)-len(body)]
	} else {
		body = existing
	}
	if strings.HasPrefix(body, "# ") {
		if at := strings.IndexByte(body, '\n'); at >= 0 {
			prefix += body[:at+1]
			body = body[at+1:]
		}
	}
	return prefix + "\n" + strings.TrimSpace(chunk) + "\n\n" + strings.TrimLeft(body, "\r\n")
}

func (cf *clipperFeature) uploadAsset(raw []byte) (any, error) {
	var p struct{ Space, DocDir, DocPath, Filename, MimeType, DataBase64 string }
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	sp, err := cf.host.resolveTargetSpace(p.Space)
	if err != nil {
		return nil, err
	}
	if sp.IsExternal() {
		return nil, errors.New("select a regular space for web clips")
	}
	encoded := strings.TrimSpace(p.DataBase64)
	if strings.HasPrefix(encoded, "data:") {
		_, encoded, _ = strings.Cut(encoded, ";base64,")
	}
	if base64.StdEncoding.DecodedLen(len(encoded)) > clipper.MaxAssetBytes+1024 {
		return nil, errors.New("clip image exceeds size limit")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	_, name, err := clipper.ValidateImage(p.Filename, p.MimeType, data)
	if err != nil {
		return nil, err
	}
	rel := p.DocPath
	if rel == "" {
		rel = path.Join(p.DocDir, "Web Clip.md")
	}
	if _, err := vault.Resolve(sp.Root, rel); err != nil {
		return nil, err
	}
	url, err := cf.host.writeAssetFor(&document{space: sp, rel: rel}, path.Dir(rel), name, data)
	if err != nil {
		return nil, err
	}
	return map[string]any{"space": sp.Name, "relUrl": url, "storedPath": url, "bytes": len(data)}, nil
}
