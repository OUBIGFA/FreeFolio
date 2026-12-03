// Package spacebackup creates verifiable, portable snapshots of saved workspace
// files. Restore always uses a new directory and never overwrites existing notes.
package spacebackup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const maxArchive = 512 << 20
const maxFile = 128 << 20
const manifestName = ".freefolio-backup.json"

var magic = []byte("FFBACKUP1\x00")

type File struct {
	Path     string    `json:"path"`
	Size     int64     `json:"size"`
	SHA256   string    `json:"sha256"`
	Modified time.Time `json:"modified"`
}
type Manifest struct {
	Version int       `json:"version"`
	Space   string    `json:"space"`
	Created time.Time `json:"created"`
	Files   []File    `json:"files"`
}
type Plan struct {
	Manifest
	source, password string
	digest           [32]byte
}

func validName(name string) bool {
	return name != "" && name != "." && path.Clean(name) == name && !strings.HasPrefix(name, "../") && !path.IsAbs(name) && !strings.ContainsAny(name, "\\:\x00")
}
func sum(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }

func cryptKey(password string, salt []byte) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, password, salt, 600000, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
func seal(data []byte, password string) ([]byte, error) {
	if password == "" {
		return data, nil
	}
	salt := make([]byte, 16)
	nonce := make([]byte, 12)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	aead, err := cryptKey(password, salt)
	if err != nil {
		return nil, err
	}
	header := append(append(append([]byte(nil), magic...), salt...), nonce...)
	return aead.Seal(header, nonce, data, header), nil
}
func unseal(data []byte, password string) ([]byte, error) {
	if !bytes.HasPrefix(data, magic) {
		return data, nil
	}
	size := len(magic) + 28
	if len(data) < size+16 {
		return nil, errors.New("encrypted backup is truncated")
	}
	if password == "" {
		return nil, errors.New("backup requires a password")
	}
	header := data[:size]
	aead, err := cryptKey(password, data[len(magic):len(magic)+16])
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, data[size-12:size], data[size:], header)
	if err != nil {
		return nil, errors.New("incorrect password or damaged backup")
	}
	return plain, nil
}

// Create snapshots saved files, including hidden application data except Git
// internals, credentials and temporary files. A changed file aborts publication.
func Create(ctx context.Context, root, destination, space, password string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		return "", err
	}
	if rel, e := filepath.Rel(root, destination); e == nil && (rel == "." || filepath.IsLocal(rel)) {
		return "", errors.New("backup location must be outside the workspace")
	}
	manifest := Manifest{Version: 1, Space: space, Created: time.Now().UTC()}
	var data bytes.Buffer
	zw := zip.NewWriter(&data)
	var total int64
	err = filepath.WalkDir(root, func(full string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("backup refuses symbolic link: %s", entry.Name())
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "_temp" || entry.Name() == "credentials" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, e := filepath.Rel(root, full)
		if e != nil {
			return e
		}
		name := filepath.ToSlash(rel)
		if !validName(name) || name == manifestName {
			return fmt.Errorf("invalid backup path: %s", name)
		}
		info, e := entry.Info()
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() || info.Size() > maxFile {
			return fmt.Errorf("file exceeds backup limit: %s", name)
		}
		total += info.Size()
		if total > maxArchive {
			return errors.New("workspace exceeds 512 MiB snapshot limit")
		}
		content, e := os.ReadFile(full)
		if e != nil {
			return e
		}
		after, e := os.Stat(full)
		if e != nil {
			return e
		}
		if after.Size() != info.Size() || after.ModTime() != info.ModTime() {
			return fmt.Errorf("file changed during backup: %s", name)
		}
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(0600)
		h.SetModTime(info.ModTime())
		w, e := zw.CreateHeader(h)
		if e != nil {
			return e
		}
		if _, e = w.Write(content); e != nil {
			return e
		}
		manifest.Files = append(manifest.Files, File{name, int64(len(content)), sum(content), info.ModTime()})
		return nil
	})
	if err != nil {
		return "", err
	}
	for _, file := range manifest.Files {
		full, e := vault.Resolve(root, file.Path)
		if e != nil {
			return "", e
		}
		info, e := os.Stat(full)
		if e != nil || info.Size() != file.Size || !info.ModTime().Equal(file.Modified) {
			return "", fmt.Errorf("workspace changed during backup: %s", file.Path)
		}
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return "", err
	}
	w, err := zw.Create(manifestName)
	if err != nil {
		return "", err
	}
	if _, err = w.Write(raw); err != nil {
		return "", err
	}
	if err = zw.Close(); err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	encoded, err := seal(data.Bytes(), password)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(destination, 0700); err != nil {
		return "", err
	}
	ext := ".zip"
	if password != "" {
		ext = ".ffbackup"
	}
	id := sha256.Sum256([]byte(root))
	name := fmt.Sprintf("FreeFolio-%x-%s%s", id[:6], time.Now().UTC().Format("20060102T150405.000000000"), ext)
	target := filepath.Join(destination, name)
	if err = fsutil.CreateFileAtomic(target, encoded, 0600); err != nil {
		return "", err
	}
	return target, nil
}

func readArchive(name, password string) ([]byte, [32]byte, error) {
	var digest [32]byte
	info, err := os.Stat(name)
	if err != nil {
		return nil, digest, err
	}
	if info.Size() > maxArchive+(8<<20) {
		return nil, digest, errors.New("backup archive exceeds size limit")
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, digest, err
	}
	digest = sha256.Sum256(data)
	data, err = unseal(data, password)
	return data, digest, err
}
func checkedZIP(ctx context.Context, data []byte) (Manifest, map[string][]byte, error) {
	var m Manifest
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return m, nil, err
	}
	files := map[string][]byte{}
	seen := map[string]bool{}
	var total uint64
	for _, f := range zr.File {
		if e := ctx.Err(); e != nil {
			return m, nil, e
		}
		if !validName(f.Name) || seen[strings.ToLower(f.Name)] || !f.Mode().IsRegular() {
			return m, nil, errors.New("unsafe backup archive entry")
		}
		seen[strings.ToLower(f.Name)] = true
		total += f.UncompressedSize64
		if total > maxArchive || f.UncompressedSize64 > maxFile {
			return m, nil, errors.New("expanded backup exceeds size limit")
		}
		r, e := f.Open()
		if e != nil {
			return m, nil, e
		}
		b, e := io.ReadAll(io.LimitReader(r, maxFile+1))
		r.Close()
		if e != nil {
			return m, nil, e
		}
		files[f.Name] = b
	}
	if err = json.Unmarshal(files[manifestName], &m); err != nil || m.Version != 1 {
		return m, nil, errors.New("invalid backup manifest")
	}
	delete(files, manifestName)
	if len(m.Files) != len(files) {
		return m, nil, errors.New("backup file count does not match manifest")
	}
	seen = map[string]bool{}
	for _, file := range m.Files {
		b, ok := files[file.Path]
		if !ok || seen[file.Path] || int64(len(b)) != file.Size || sum(b) != file.SHA256 {
			return m, nil, fmt.Errorf("backup integrity mismatch: %s", file.Path)
		}
		seen[file.Path] = true
	}
	return m, files, nil
}
func Inspect(ctx context.Context, name, password string) (*Plan, error) {
	data, digest, err := readArchive(name, password)
	if err != nil {
		return nil, err
	}
	m, _, err := checkedZIP(ctx, data)
	if err != nil {
		return nil, err
	}
	return &Plan{m, name, password, digest}, nil
}
func (p *Plan) Restore(ctx context.Context, parent string) (string, error) {
	data, digest, err := readArchive(p.source, p.password)
	if err != nil {
		return "", err
	}
	if digest != p.digest {
		return "", errors.New("backup changed since preview")
	}
	_, files, err := checkedZIP(ctx, data)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	destination, err := os.MkdirTemp(parent, "FreeFolio-restored-")
	if err != nil {
		return "", err
	}
	for _, file := range p.Files {
		if err = ctx.Err(); err != nil {
			return destination, err
		}
		full, e := vault.Resolve(destination, file.Path)
		if e != nil {
			return destination, e
		}
		if e = os.MkdirAll(filepath.Dir(full), 0700); e != nil {
			return destination, e
		}
		if e = fsutil.CreateFileAtomic(full, files[file.Path], 0600); e != nil {
			return destination, e
		}
		if e = os.Chtimes(full, file.Modified, file.Modified); e != nil {
			return destination, e
		}
	}
	return destination, nil
}

// Expired returns only matching workspace snapshots; the UI sends them to the
// system Trash after a successful new snapshot. Unknown files are untouched.
func Expired(root, directory string, keep int) ([]string, error) {
	if keep < 1 {
		return nil, nil
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256([]byte(abs))
	prefix := fmt.Sprintf("FreeFolio-%x-", hash[:6])
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), prefix) && (strings.HasSuffix(entry.Name(), ".zip") || strings.HasSuffix(entry.Name(), ".ffbackup")) {
			files = append(files, filepath.Join(directory, entry.Name()))
		}
	}
	slices.Sort(files)
	if len(files) <= keep {
		return nil, nil
	}
	return files[:len(files)-keep], nil
}
