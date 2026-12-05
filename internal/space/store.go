package space

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
)

// Store reads and writes the state as JSON at a path, usually
// <config dir>/FreeFolio/spaces.json.
type Store struct{ path string }

// NewStore returns a store of the file at path.
func NewStore(path string) *Store { return &Store{path: path} }

// Path returns the file the store keeps the state in.
func (s *Store) Path() string { return s.path }

// Load reads the state. A missing file is an empty state, not an error.
func (s *Store) Load() (*State, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return &State{Version: CurrentVersion}, nil
	}
	if err != nil {
		return nil, err
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("space: reading %s: %w", s.path, err)
	}
	if st.Version > CurrentVersion {
		return nil, fmt.Errorf("space: %s has version %d, newer than this FreeFolio understands (%d)", s.path, st.Version, CurrentVersion)
	}
	st.migrate()
	st.Version = CurrentVersion
	return &st, nil
}

// Save writes the state atomically.
func (s *Store) Save(st *State) error {
	b, err := MarshalState(st)
	if err != nil {
		return err
	}
	return s.SaveRaw(b)
}

// MarshalState encodes st in the on-disk format of spaces.json.
func MarshalState(st *State) ([]byte, error) {
	st.Version = CurrentVersion
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// SaveRaw writes pre-marshaled spaces.json bytes atomically.
func (s *Store) SaveRaw(raw []byte) error {
	return fsutil.WriteFileAtomic(s.path, raw, 0o644)
}
