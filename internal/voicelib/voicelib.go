// Package voicelib keeps the user's cloned voices: reference recordings
// saved by name in FreeFolio's configuration directory, so that any space's
// speech node can speak with the same voice again. A board that uses a voice
// gets its own copy of the recording, so boards stay self-contained and a
// voice removed from the library keeps working where it was used.
package voicelib

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/mosstts"
)

const (
	indexFile = "voices.json"
	version   = 1
	// NameMax is the longest name, in characters.
	NameMax = 40
)

var (
	// ErrName is a name that is empty or too long.
	ErrName = fmt.Errorf("voice name must be 1 to %d characters", NameMax)
	// ErrDuplicate is a name another voice already has.
	ErrDuplicate = errors.New("a voice with this name already exists")
	// ErrNotFound is a voice the library does not have.
	ErrNotFound = errors.New("voice not found")
)

// Voice is one saved voice. File is the recording's name in the library's
// folder; Seconds its length.
type Voice struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	File    string  `json:"file"`
	Seconds float64 `json:"seconds"`
	Created int64   `json:"created"`
}

type index struct {
	Version int     `json:"version"`
	Voices  []Voice `json:"voices"`
}

// Library is the voice folder, <config>/voices. Calls are not safe to run
// concurrently; the app runs them one at a time.
type Library struct {
	Dir string
}

// List returns the voices, newest first. A library never written is empty.
func (l Library) List() ([]Voice, error) {
	ix, err := l.read()
	if err != nil {
		return nil, err
	}
	out := slices.Clone(ix.Voices)
	slices.SortStableFunc(out, func(a, b Voice) int {
		switch {
		case a.Created > b.Created:
			return -1
		case a.Created < b.Created:
			return 1
		}
		return 0
	})
	return out, nil
}

// Add saves a WAV recording under name. The recording must be one a speech
// node can clone from: PCM or float WAV, mono or stereo, at most 60 seconds.
func (l Library) Add(name string, wav []byte) (Voice, error) {
	name, err := cleanName(name)
	if err != nil {
		return Voice{}, err
	}
	pcm, err := mosstts.ReferencePCM(wav)
	if err != nil {
		return Voice{}, err
	}
	ix, err := l.read()
	if err != nil {
		return Voice{}, err
	}
	if taken(ix, name, "") {
		return Voice{}, ErrDuplicate
	}
	id, err := newID()
	if err != nil {
		return Voice{}, err
	}
	// ReferencePCM resamples to 48 kHz stereo, interleaved per channel.
	v := Voice{ID: id, Name: name, File: id + ".wav", Seconds: float64(len(pcm)) / 2 / 48000, Created: time.Now().UnixMilli()}
	if err := os.MkdirAll(l.Dir, 0o700); err != nil {
		return Voice{}, err
	}
	if err := fsutil.WriteFileAtomic(filepath.Join(l.Dir, v.File), wav, 0o600); err != nil {
		return Voice{}, err
	}
	ix.Voices = append(ix.Voices, v)
	if err := l.write(ix); err != nil {
		_ = os.Remove(filepath.Join(l.Dir, v.File))
		return Voice{}, err
	}
	return v, nil
}

// Rename gives a voice another name.
func (l Library) Rename(id, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	ix, err := l.read()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(ix.Voices, func(v Voice) bool { return v.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	if taken(ix, name, id) {
		return ErrDuplicate
	}
	ix.Voices[i].Name = name
	return l.write(ix)
}

// Remove takes a voice out of the library, handing its recording to trash
// (the system's trash) first, so a removed voice can be got back.
func (l Library) Remove(id string, trash func(path string) error) error {
	ix, err := l.read()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(ix.Voices, func(v Voice) bool { return v.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	if p := l.Path(ix.Voices[i]); fileExists(p) {
		if err := trash(p); err != nil {
			return err
		}
	}
	ix.Voices = slices.Delete(ix.Voices, i, i+1)
	return l.write(ix)
}

// Get finds a voice by ID.
func (l Library) Get(id string) (Voice, error) {
	ix, err := l.read()
	if err != nil {
		return Voice{}, err
	}
	for _, v := range ix.Voices {
		if v.ID == id {
			return v, nil
		}
	}
	return Voice{}, ErrNotFound
}

// Read returns a voice's recording.
func (l Library) Read(id string) ([]byte, Voice, error) {
	v, err := l.Get(id)
	if err != nil {
		return nil, Voice{}, err
	}
	data, err := os.ReadFile(l.Path(v))
	return data, v, err
}

// Path is where a voice's recording is.
func (l Library) Path(v Voice) string {
	// File is ours, but the index is a file a user could edit: keep it a
	// plain name inside the folder.
	return filepath.Join(l.Dir, filepath.Base(v.File))
}

func (l Library) read() (index, error) {
	data, err := os.ReadFile(filepath.Join(l.Dir, indexFile))
	if errors.Is(err, os.ErrNotExist) {
		return index{Version: version}, nil
	}
	if err != nil {
		return index{}, err
	}
	var ix index
	if err := json.Unmarshal(data, &ix); err != nil {
		return index{}, fmt.Errorf("voice library index: %w", err)
	}
	if ix.Version != version {
		return index{}, fmt.Errorf("voice library index version %d is not supported", ix.Version)
	}
	return ix, nil
}

func (l Library) write(ix index) error {
	ix.Version = version
	data, err := json.MarshalIndent(ix, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(l.Dir, 0o700); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(filepath.Join(l.Dir, indexFile), append(data, '\n'), 0o600)
}

func cleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > NameMax {
		return "", ErrName
	}
	return name, nil
}

// taken reports whether another voice than except has the name, ignoring case.
func taken(ix index, name, except string) bool {
	for _, v := range ix.Voices {
		if v.ID != except && strings.EqualFold(v.Name, name) {
			return true
		}
	}
	return false
}

func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
