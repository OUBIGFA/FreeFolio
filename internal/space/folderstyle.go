package space

// FolderStyle overrides only the icon, leaving the row and its geometry intact.
type FolderStyle struct {
	Color  string `json:"color,omitempty"`
	Symbol string `json:"symbol,omitempty"`
}

func (s *Space) SetFolderStyle(rel string, style FolderStyle) {
	if rel == "" {
		return
	}
	if style == (FolderStyle{}) {
		delete(s.FolderStyles, rel)
		return
	}
	if s.FolderStyles == nil {
		s.FolderStyles = make(map[string]FolderStyle)
	}
	s.FolderStyles[rel] = style
}
