package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/clipper"
	"github.com/OUBIGFA/FreeFolio/internal/database"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/templates"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"path"
	"slices"
	"strings"
)

type clipSpaceContext struct {
	ID             string                `json:"id"`
	Name           string                `json:"name"`
	Icon           string                `json:"icon,omitempty"`
	Symbol         string                `json:"symbol,omitempty"`
	Color          string                `json:"color,omitempty"`
	AttachmentsDir string                `json:"attachmentsDir,omitempty"`
	PerDocAssets   bool                  `json:"perDocAssets,omitempty"`
	Active         bool                  `json:"active"`
	Folders        []string              `json:"folders"`
	Templates      []string              `json:"templates"`
	Docs           []string              `json:"docs"`
	Databases      []clipDatabaseContext `json:"databases"`
}

type clipDatabaseContext struct {
	Path       string                `json:"path"`
	Title      string                `json:"title"`
	Icon       string                `json:"icon,omitempty"`
	RecordsDir string                `json:"recordsDir"`
	Properties []clipDatabasePropDTO `json:"properties"`
}

type clipDatabasePropDTO struct {
	ID       string                  `json:"id"`
	Key      string                  `json:"key"`
	Name     string                  `json:"name"`
	Type     string                  `json:"type"`
	ReadOnly bool                    `json:"readOnly,omitempty"`
	Options  []clipDatabaseOptionDTO `json:"options,omitempty"`
}

type clipDatabaseOptionDTO struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

func (cf *clipperFeature) context() (any, error) {
	active := cf.host.spaces().ActiveSpace()
	activeID := ""
	if active != nil {
		activeID = active.ID
	}
	spacesOut := make([]clipSpaceContext, 0, len(cf.host.spaces().Spaces))
	for _, sp := range cf.host.spaces().Spaces {
		if sp == nil || sp.IsExternal() {
			continue
		}
		th := space.ThemeOf(sp)
		primaryColor := ""
		if len(th.Colors) > 0 {
			primaryColor = th.Colors[0]
		}
		nodes, _ := cf.host.treeOf(sp)
		var folders []string
		var docs []string
		var dbPaths []string
		var walk func(list []*vault.Node)
		walk = func(list []*vault.Node) {
			for _, n := range list {
				if n == nil {
					continue
				}
				if n.Dir {
					folders = append(folders, n.Path)
					walk(n.Children)
					continue
				}
				if vault.IsDatabase(n.Path) {
					dbPaths = append(dbPaths, n.Path)
					continue
				}
				if vault.IsMarkdown(n.Path) {
					docs = append(docs, n.Path)
				}
			}
		}
		walk(nodes)
		slices.Sort(folders)
		slices.Sort(docs)
		slices.Sort(dbPaths)

		tmpls := cf.host.spaceTemplates(sp)
		tmplNames := make([]string, 0, len(tmpls))
		for _, t := range tmpls {
			tmplNames = append(tmplNames, t.Name)
		}

		dbs := make([]clipDatabaseContext, 0, len(dbPaths))
		for _, dbRel := range dbPaths {
			st, _, err := cf.host.openDBStoreForControl(sp, dbRel)
			if err != nil || st == nil {
				continue
			}
			cur := st.Database()
			if cur == nil {
				continue
			}
			props := make([]clipDatabasePropDTO, 0, len(cur.Properties))
			for _, prop := range cur.Properties {
				readOnly := prop.Type == database.PropFormula ||
					prop.Type == database.PropRollup ||
					prop.Type == database.PropCreatedTime ||
					prop.Type == database.PropEditedTime ||
					prop.Type == database.PropUniqueID
				dto := clipDatabasePropDTO{
					ID:       prop.ID,
					Key:      prop.Key,
					Name:     prop.Name,
					Type:     string(prop.Type),
					ReadOnly: readOnly,
				}
				if len(prop.Options) > 0 {
					dto.Options = make([]clipDatabaseOptionDTO, 0, len(prop.Options))
					for _, opt := range prop.Options {
						dto.Options = append(dto.Options, clipDatabaseOptionDTO{
							ID:    opt.ID,
							Name:  opt.Name,
							Color: opt.Color,
						})
					}
				}
				props = append(props, dto)
			}
			recordsDir := st.ResolveSourceDir()
			if cur.Source.Type == database.SourceInline {
				recordsDir = path.Dir(dbRel)
				if recordsDir == "." {
					recordsDir = ""
				}
			}
			dbs = append(dbs, clipDatabaseContext{
				Path:       dbRel,
				Title:      cur.Title,
				Icon:       cur.Icon,
				RecordsDir: recordsDir,
				Properties: props,
			})
		}

		spacesOut = append(spacesOut, clipSpaceContext{
			ID:             sp.ID,
			Name:           sp.Name,
			Icon:           sp.Icon,
			Symbol:         sp.Symbol,
			Color:          primaryColor,
			AttachmentsDir: sp.AttachmentsDir,
			PerDocAssets:   sp.PerDocAssets,
			Active:         sp.ID == activeID,
			Folders:        folders,
			Templates:      tmplNames,
			Docs:           docs,
			Databases:      dbs,
		})
	}
	aiReady := cf.host.qaFeature().qaReady() == nil
	aiModel := ""
	if cf.host.preferences() != nil {
		aiModel = strings.TrimSpace(cf.host.qaFeature().qaSettings().Model)
	}
	return map[string]any{
		"version":       Version,
		"protocol":      clipper.ProtocolVersion,
		"live":          cf.host.isLiveWindow(),
		"activeSpaceId": activeID,
		"dailyDir":      templates.Folder(),
		"aiReady":       aiReady,
		"aiModel":       aiModel,
		"spaces":        spacesOut,
	}, nil
}

type clipURLMatch struct {
	SpaceID     string `json:"spaceId"`
	SpaceName   string `json:"spaceName"`
	Path        string `json:"path"`
	Title       string `json:"title"`
	Kind        string `json:"kind"`
	RecordID    string `json:"recordId,omitempty"`
	RecordTitle string `json:"recordTitle,omitempty"`
}

func (cf *clipperFeature) checkURL(raw []byte) (any, error) {
	var p struct {
		URL   string `json:"url"`
		Space string `json:"space"`
	}
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	norm := clipper.NormalizeURL(p.URL)
	if norm == "" {
		return map[string]any{"normalizedUrl": "", "matches": []clipURLMatch{}}, nil
	}

	var spaces []*space.Space
	if strings.TrimSpace(p.Space) != "" {
		sp, err := cf.host.resolveTargetSpace(p.Space)
		if err != nil {
			return nil, err
		}
		if !sp.IsExternal() {
			spaces = []*space.Space{sp}
		}
	} else {
		for _, sp := range cf.host.spaces().Spaces {
			if sp != nil && !sp.IsExternal() {
				spaces = append(spaces, sp)
			}
		}
	}

	urlKeys := []string{"source", "url", "clipped_from", "link", "origin"}
	matches := make([]clipURLMatch, 0, 4)
	for _, sp := range spaces {
		if len(matches) >= 20 {
			break
		}
		docs, err := vault.List(sp.Root)
		if err != nil {
			continue
		}
		dbRecordPaths := map[string]bool{}
		for _, d := range docs {
			if len(matches) >= 20 {
				break
			}
			if !vault.IsDatabase(d.Path) {
				continue
			}
			st, _, err := cf.host.openDBStoreForControl(sp, d.Path)
			if err != nil || st == nil {
				continue
			}
			curDB := st.Database()
			if curDB == nil {
				continue
			}
			for _, rec := range st.Records() {
				if rec == nil || len(matches) >= 20 {
					break
				}
				matched := false
				for _, prop := range curDB.Properties {
					if prop.Type == database.PropURL || slices.Contains(urlKeys, strings.ToLower(prop.Key)) {
						if v := rec.ValueFor(prop); clipper.NormalizeURL(v.Text) == norm {
							matched = true
							break
						}
					}
				}
				if matched {
					if rec.ID != "" {
						dbRecordPaths[rec.ID] = true
					}
					matches = append(matches, clipURLMatch{
						SpaceID:     sp.ID,
						SpaceName:   sp.Name,
						Path:        d.Path,
						Title:       curDB.Title,
						Kind:        "database",
						RecordID:    rec.ID,
						RecordTitle: rec.Title,
					})
				}
			}
		}
		for _, d := range docs {
			if len(matches) >= 20 {
				break
			}
			if !vault.IsMarkdown(d.Path) || dbRecordPaths[d.Path] {
				continue
			}
			text, _, err := cf.host.readMarkdownForControl(sp, d.Path)
			if err != nil {
				continue
			}
			fm, _, hasFM, _ := database.SplitFrontmatter(text)
			if !hasFM || fm == nil {
				continue
			}
			for _, k := range urlKeys {
				if val, ok := fm.Get(k); ok && val.Kind == database.FMScalar && clipper.NormalizeURL(val.Scalar) == norm {
					matches = append(matches, clipURLMatch{
						SpaceID:   sp.ID,
						SpaceName: sp.Name,
						Path:      d.Path,
						Title:     vault.Title(d.Path),
						Kind:      "doc",
					})
					break
				}
			}
		}
	}
	return map[string]any{
		"normalizedUrl": norm,
		"matches":       matches,
	}, nil
}
