package gitsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Receipt struct {
	Version   int
	Checked   time.Time
	Files     map[string]string
	Error     string
	Conflicts []string `json:",omitempty"`
}

func writeHashPath(paths *strings.Builder, rel string) {
	if strings.HasPrefix(rel, `"`) {
		rel = `"` + strings.ReplaceAll(rel, `"`, `\"`) + `"`
	}
	paths.WriteString(rel)
	paths.WriteByte('\n')
}

// ConfirmedFiles reads the remote branch tip, then compares each tracked
// working file with that commit's Git object. Local-only commits cannot confirm.
func (g *Git) ConfirmedFiles(ctx context.Context, root string, b Binding) (map[string]string, error) {
	ctx = bindNetwork(ctx, b)
	if _, err := g.check(ctx, root, b); err != nil {
		return nil, err
	}
	line, err := g.remote(ctx, root, "ls-remote", "--refs", b.Remote, "refs/heads/"+b.Branch)
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(string(line))
	if len(fields) != 2 {
		return nil, fmt.Errorf("remote branch was not confirmed")
	}
	tree, err := g.run(ctx, root, nil, nil, "ls-tree", "-r", "-z", fields[0])
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	type candidate struct{ rel, full, object, hash string }
	var candidates []candidate
	var paths strings.Builder
	for _, entry := range strings.Split(string(tree), "\x00") {
		meta, rel, ok := strings.Cut(entry, "\t")
		parts := strings.Fields(meta)
		if !ok || len(parts) != 3 || parts[1] != "blob" || parts[0] == "120000" || strings.ContainsAny(rel, "\r\n") {
			continue
		}
		full, err := validPath(root, rel)
		if err != nil {
			continue
		}
		data, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		hash := sha256.Sum256(data)
		candidates = append(candidates, candidate{rel, full, parts[2], hex.EncodeToString(hash[:])})
		writeHashPath(&paths, rel)
	}
	if len(candidates) == 0 {
		return files, nil
	}
	// Batch real object hashing ignores index shortcuts such as assume-unchanged.
	// Read-back protects the exact byte digest from an edit during Git's filters.
	objects, err := g.run(ctx, root, []byte(paths.String()), nil, "hash-object", "--stdin-paths")
	if err != nil {
		return nil, err
	}
	hashes := strings.Fields(string(objects))
	if len(hashes) != len(candidates) {
		return nil, fmt.Errorf("incomplete Git file confirmation")
	}
	for i, candidate := range candidates {
		if hashes[i] != candidate.object {
			continue
		}
		data, err := os.ReadFile(candidate.full)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) == candidate.hash {
			files[candidate.rel] = candidate.hash
		}
	}
	return files, nil
}
func receiptPath(dir, root string, b Binding) string {
	h := sha256.Sum256([]byte(root + "\x00" + b.URL + "\x00" + b.Branch))
	return filepath.Join(dir, hex.EncodeToString(h[:16])+".receipt.json")
}
func SaveReceipt(dir, root string, b Binding, files map[string]string, runErr error, conflicts ...string) error {
	r := Receipt{Version: 1, Checked: time.Now(), Files: files, Conflicts: conflicts}
	if runErr != nil {
		r.Error = runErr.Error()
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(receiptPath(dir, root, b), data, 0600)
}
func ReadReceipt(dir, root string, b Binding) (Receipt, error) {
	var r Receipt
	data, err := os.ReadFile(receiptPath(dir, root, b))
	if err != nil {
		return r, err
	}
	err = json.Unmarshal(data, &r)
	if err == nil && r.Version != 1 {
		err = fmt.Errorf("unsupported Git sync receipt")
	}
	return r, err
}
