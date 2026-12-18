package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
)

// Local agents retry a write after a timeout or a dropped connection without
// knowing whether the first try went through. A write that carries a
// requestId runs once: a retry with the same requestId and parameters gets
// the first result back instead of writing again.
//
// The record lives in the configuration directory, not in memory, because
// the CLI without a live window runs every call in a fresh process. Calls
// are already serialized (the window runs them on its main thread, the
// headless controller under its file lock), so the record needs no lock of
// its own.

const (
	agentRequestFile    = "agent-requests.json"
	agentRequestVersion = 1
	// agentRequestTTL is how long a requestId is remembered: long enough for
	// an agent to retry after a restart, short enough that ids can recycle.
	agentRequestTTL = 24 * time.Hour
	// agentRequestLimit bounds the record; the oldest entries go first.
	agentRequestLimit = 512
	// agentRequestIDMax keeps ids to a sane size.
	agentRequestIDMax = 128
)

// agentWriteActions are the control actions that change spaces, documents,
// whiteboards or databases. Reads ignore requestId: replaying them would only
// serve stale data.
var agentWriteActions = map[string]bool{
	"space.create":     true,
	"space.update":     true,
	"space.switch":     true,
	"space.remove":     true,
	"doc.create":       true,
	"doc.edit":         true,
	"doc.comments":     true,
	"doc.organize":     true,
	"doc.delete":       true,
	"whiteboard.write": true,
	"database.schema":  true,
	"database.records": true,
}

type agentRequestEntry struct {
	Action string          `json:"action"`
	Hash   string          `json:"hash"`
	Result json.RawMessage `json:"result"`
	At     time.Time       `json:"at"`
}

type agentRequestLog struct {
	Version int                          `json:"version"`
	Entries map[string]agentRequestEntry `json:"entries"`
}

var errAgentRequestReused = errors.New("requestId was already used with different parameters")

// controlRequestID reads the optional requestId of a write action's params
// and the hash of the rest of them. It returns "" for reads and for params
// without one.
func controlRequestID(action string, params json.RawMessage) (id, hash string, err error) {
	if !agentWriteActions[action] {
		return "", "", nil
	}
	var fields map[string]any
	if err := decodeParams(params, &fields); err != nil || fields == nil {
		// Params that are not an object fail in the handler itself.
		return "", "", nil
	}
	if fields["dryRun"] == true && action == "doc.edit" || action == "doc.comments" && fields["op"] == "list" {
		return "", "", nil
	}
	raw, ok := fields["requestId"]
	if !ok {
		return "", "", nil
	}
	id, _ = raw.(string)
	id = strings.TrimSpace(id)
	if id == "" || len(id) > agentRequestIDMax {
		return "", "", fmt.Errorf("requestId must be a non-empty string of at most %d characters", agentRequestIDMax)
	}
	delete(fields, "requestId")
	// encoding/json sorts map keys, so equal params hash equally whatever
	// order the agent wrote them in.
	canon, err := json.Marshal(fields)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(append([]byte(action+"\x00"), canon...))
	return id, hex.EncodeToString(sum[:]), nil
}

func (a *App) agentRequestPath() string {
	if a.cfg.ConfigDir == "" {
		return ""
	}
	return filepath.Join(a.cfg.ConfigDir, agentRequestFile)
}

// loadAgentRequests reads the record, dropping expired entries. A missing or
// unreadable record starts empty: it only ever prevents duplicates.
func (a *App) loadAgentRequests(now time.Time) agentRequestLog {
	log := agentRequestLog{Version: agentRequestVersion, Entries: map[string]agentRequestEntry{}}
	if p := a.agentRequestPath(); p != "" {
		if data, err := os.ReadFile(p); err == nil {
			var disk agentRequestLog
			if json.Unmarshal(data, &disk) == nil && disk.Version == agentRequestVersion {
				for id, e := range disk.Entries {
					if now.Sub(e.At) < agentRequestTTL {
						log.Entries[id] = e
					}
				}
			}
		}
	}
	return log
}

func (a *App) saveAgentRequests(log agentRequestLog) error {
	p := a.agentRequestPath()
	if p == "" {
		return nil
	}
	if over := len(log.Entries) - agentRequestLimit; over > 0 {
		ids := make([]string, 0, len(log.Entries))
		for id := range log.Entries {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return log.Entries[ids[i]].At.Before(log.Entries[ids[j]].At) })
		for _, id := range ids[:over] {
			delete(log.Entries, id)
		}
	}
	data, err := json.MarshalIndent(log, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(p, append(data, '\n'), 0o600)
}

// runControlOnce runs a control request, replaying the stored result when
// its requestId already ran with the same parameters. Failed writes are not
// stored, so a retry runs them again.
func (a *App) runControlOnce(req ControlRequest, run func() (any, error)) (any, error) {
	action := strings.TrimSpace(req.Action)
	id, hash, err := controlRequestID(action, req.Params)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return run()
	}
	now := time.Now()
	log := a.loadAgentRequests(now)
	if e, ok := log.Entries[id]; ok {
		if e.Action != action || e.Hash != hash {
			return nil, errAgentRequestReused
		}
		return replayedResult(e.Result), nil
	}
	res, err := run()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return nil, err
	}
	log.Entries[id] = agentRequestEntry{Action: action, Hash: hash, Result: raw, At: now}
	if err := a.saveAgentRequests(log); err != nil {
		// The write itself succeeded; say so, and that a retry would repeat it.
		return nil, fmt.Errorf("the write succeeded but its requestId could not be recorded, do not retry it: %w", err)
	}
	return res, nil
}

// replayedResult is a stored result marked "replayed": true when it is an
// object, so that the agent can tell nothing was written this time.
func replayedResult(raw json.RawMessage) any {
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil && obj != nil {
		obj["replayed"] = true
		return obj
	}
	return raw
}
