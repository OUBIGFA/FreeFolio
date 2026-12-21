package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
)

const boardAIRunHistoryVersion = 1

type boardAIRunHistoryFile struct {
	Version int                                  `json:"version"`
	Boards  map[string][]editor.BoardAIRunRecord `json:"boards"`
}

// boardAIRunHistoryStore persists completed whiteboard AI run records in
// board-ai-runs.json under the application configuration folder and
// automatically removes entries older than one calendar month.
type boardAIRunHistoryStore struct {
	mu     sync.Mutex
	path   string
	loaded bool
	boards map[string][]editor.BoardAIRunRecord
	now    func() time.Time
}

func newBoardAIRunHistoryStore(path string) *boardAIRunHistoryStore {
	return &boardAIRunHistoryStore{
		path:   path,
		boards: map[string][]editor.BoardAIRunRecord{},
		now:    time.Now,
	}
}

func (s *boardAIRunHistoryStore) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *boardAIRunHistoryStore) loadLocked(now time.Time) {
	if s.loaded {
		return
	}
	s.loaded = true
	if s.boards == nil {
		s.boards = map[string][]editor.BoardAIRunRecord{}
	}
	if s.path == "" {
		return
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var file boardAIRunHistoryFile
	if err := json.Unmarshal(data, &file); err != nil || len(file.Boards) == 0 {
		return
	}
	s.boards = file.Boards
	if s.pruneAllLocked(now) {
		_ = s.writeLocked()
	}
}

func (s *boardAIRunHistoryStore) pruneAllLocked(now time.Time) bool {
	changed := false
	for key, records := range s.boards {
		kept, pruned := editor.PruneBoardAIRunRecords(records, now)
		if pruned {
			changed = true
		}
		if len(kept) == 0 {
			delete(s.boards, key)
			if len(records) > 0 || pruned {
				changed = true
			}
			continue
		}
		s.boards[key] = kept
	}
	return changed
}

func (s *boardAIRunHistoryStore) writeLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(boardAIRunHistoryFile{
		Version: boardAIRunHistoryVersion,
		Boards:  s.boards,
	})
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.path, data, 0o600)
}

func (s *boardAIRunHistoryStore) Load(key string) []editor.BoardAIRunRecord {
	if s == nil || key == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	s.loadLocked(now)
	if s.pruneAllLocked(now) {
		_ = s.writeLocked()
	}
	return slices.Clone(s.boards[key])
}

func (s *boardAIRunHistoryStore) Save(key string, records []editor.BoardAIRunRecord) {
	if s == nil || key == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	s.loadLocked(now)
	kept, _ := editor.PruneBoardAIRunRecords(records, now)
	if len(kept) == 0 {
		delete(s.boards, key)
	} else {
		s.boards[key] = kept
	}
	s.pruneAllLocked(now)
	_ = s.writeLocked()
}

func (wa *whiteboardAIFeature) runHistoryStore() *boardAIRunHistoryStore {
	if wa.runHistory == nil {
		cfgDir := wa.host.configDir()
		path := ""
		if cfgDir != "" {
			path = filepath.Join(cfgDir, "board-ai-runs.json")
		}
		wa.runHistory = newBoardAIRunHistoryStore(path)
	}
	return wa.runHistory
}

func (wa *whiteboardAIFeature) loadBoardAIRunHistory(d *document) []editor.BoardAIRunRecord {
	key := codeFoldKey(d)
	if key == "" {
		return nil
	}
	return wa.runHistoryStore().Load(key)
}

func (wa *whiteboardAIFeature) saveBoardAIRunHistory(d *document, records []editor.BoardAIRunRecord) {
	key := codeFoldKey(d)
	if key == "" {
		return
	}
	wa.runHistoryStore().Save(key, records)
}
