package localresource

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

type ResourceUpdate struct {
	Version string
	Size    int64
	files   []fileUpdate
}

type fileUpdate struct {
	base    PackFile
	current installedVersion
	next    installedVersion
}

type modelMetadata struct {
	SHA      string
	Siblings []struct {
		Name string `json:"rfilename"`
		LFS  struct {
			SHA  string `json:"sha256"`
			Size int64
		}
	}
}

type updateSource struct {
	client *http.Client
	models map[string]modelMetadata
}

func (source *updateSource) read(ctx context.Context, address string, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "FreeFolio")
	response, err := source.client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", req.URL.Hostname(), response.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(result)
}

func CheckResourceUpdates(ctx context.Context, root string, items []Resource, packs []ResourcePack) (map[string]ResourceUpdate, error) {
	source := updateSource{client: resourceHTTPClient(15 * time.Second), models: make(map[string]modelMetadata)}
	return source.check(ctx, root, items, packs)
}

func (source *updateSource) check(ctx context.Context, root string, items []Resource, packs []ResourcePack) (map[string]ResourceUpdate, error) {
	updates := make(map[string]ResourceUpdate)
	var failures []error
	check := func(id, name string, files []PackFile) {
		var update ResourceUpdate
		for _, base := range files {
			current := activeVersion(root, base)
			next, err := source.latest(ctx, id, current)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", name, err))
				if id != "bob" || !newer(BobVersionTag, current.Version) {
					return
				}
			}
			if id == "bob" && newer(BobVersionTag, current.Version) && (err != nil || !newer(next.Version, BobVersionTag)) {
				if next.Version == BobVersionTag && (next.SHA != base.SHA || next.Size != base.Size) {
					failures = append(failures, errors.New("Bob: release digest mismatch"))
					return
				}
				next = installedVersion{PackFile: base, Version: BobVersionTag}
			}
			if next.SHA == current.SHA {
				continue
			}
			if !validDownload(next.PackFile) {
				failures = append(failures, fmt.Errorf("%s: invalid update metadata", name))
				return
			}
			update.files = append(update.files, fileUpdate{base, current, next})
			update.Size += next.Size
			version := next.Version
			if strings.HasPrefix(next.URL, "https://github.com/denoland/deno/") {
				version = "Deno " + version
			}
			if update.Version == "" {
				update.Version = version
			} else if version != update.Version && strings.HasPrefix(version, "Deno ") {
				update.Version += " + " + version
			}
		}
		if len(update.files) > 0 {
			updates[id] = update
		}
	}
	for _, item := range items {
		if ctx.Err() != nil {
			return updates, ctx.Err()
		}
		if Present(root, item) {
			check(item.ID, item.Name, []PackFile{item.packFile()})
		}
	}
	for _, pack := range packs {
		if ctx.Err() != nil {
			return updates, ctx.Err()
		}
		if PackPresent(root, pack) {
			check(pack.ID, pack.Name, pack.ResourceFiles())
		}
	}
	return updates, errors.Join(failures...)
}

func validDownload(file PackFile) bool {
	digest, err := hex.DecodeString(file.SHA)
	valid := len(digest) == sha256.Size || len(digest) == sha512.Size && strings.HasPrefix(file.URL, threeTarballs)
	return err == nil && valid && file.Size > 0 && strings.HasPrefix(file.URL, "https://")
}

func resourceHash(expected string) hash.Hash {
	if len(expected) == sha512.Size*2 {
		return sha512.New()
	}
	return sha256.New()
}

const threeTarballs = "https://registry.npmjs.org/three/-/three-"

func (source *updateSource) three(ctx context.Context, current installedVersion) (installedVersion, error) {
	var metadata struct {
		Version string
		Dist    struct{ Integrity, Tarball string }
	}
	if err := source.read(ctx, "https://registry.npmjs.org/three/latest", &metadata); err != nil {
		return current, err
	}
	previous := strings.TrimSuffix(strings.TrimPrefix(current.URL, threeTarballs), ".tgz")
	if !newer(metadata.Version, previous) {
		return current, nil
	}
	address := threeTarballs + metadata.Version + ".tgz"
	encoded, ok := strings.CutPrefix(metadata.Dist.Integrity, "sha512-")
	digest, err := base64.StdEncoding.DecodeString(encoded)
	if !ok || err != nil || len(digest) != sha512.Size || metadata.Dist.Tarball != address {
		return current, errors.New("invalid npm release metadata")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return current, err
	}
	req.Header.Set("Range", "bytes=0-0")
	response, err := source.client.Do(req)
	if err != nil {
		return current, err
	}
	defer response.Body.Close()
	length, ok := strings.CutPrefix(response.Header.Get("Content-Range"), "bytes 0-0/")
	size, err := strconv.ParseInt(length, 10, 64)
	if !ok || response.StatusCode != http.StatusPartialContent || err != nil || size < 1 || size > 64<<20 {
		return current, errors.New("invalid npm archive size")
	}
	return installedVersion{Version: metadata.Version, PackFile: PackFile{RelPath: path.Base(address), URL: address, Size: size, SHA: hex.EncodeToString(digest)}}, nil
}

func releaseNumbers(version string) []uint64 {
	parts := strings.Split(version, ".")
	if len(parts) < 2 || len(parts) > 4 {
		return nil
	}
	numbers := make([]uint64, 4)
	for index, part := range parts {
		number, err := strconv.ParseUint(part, 10, 64)
		if err != nil || strconv.FormatUint(number, 10) != part {
			return nil
		}
		numbers[index] = number
	}
	return numbers
}

func newer(version, current string) bool {
	next, previous := releaseNumbers(version), releaseNumbers(current)
	return next != nil && previous != nil && slices.Compare(next, previous) > 0
}

func (source *updateSource) latest(ctx context.Context, id string, current installedVersion) (installedVersion, error) {
	if strings.HasPrefix(current.URL, threeTarballs) {
		return source.three(ctx, current)
	}
	if strings.HasPrefix(current.URL, "https://huggingface.co/") {
		return source.model(ctx, current)
	}
	if id == "onnxruntime" {
		return source.wheel(ctx, current)
	}
	base, tail, ok := strings.Cut(current.URL, "/releases/download/")
	if !ok || !strings.HasPrefix(base, "https://github.com/") {
		return current, nil
	}
	tag, asset, ok := strings.Cut(tail, "/")
	if !ok {
		return current, nil
	}
	var release struct {
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
		Assets            []struct {
			Name, Digest string
			Size         int64
		}
	}
	address := "https://api.github.com/repos/" + strings.TrimPrefix(base, "https://github.com/") + "/releases/latest"
	if err := source.read(ctx, address, &release); err != nil {
		return current, err
	}
	version, previous := strings.TrimPrefix(release.Tag, "v"), strings.TrimPrefix(tag, "v")
	if release.Draft || release.Prerelease || !newer(version, previous) {
		return current, nil
	}
	wanted := strings.Replace(asset, previous, version, 1)
	for _, candidate := range release.Assets {
		if candidate.Name != wanted {
			continue
		}
		next := current
		next.Version = version
		next.URL = base + "/releases/download/" + release.Tag + "/" + candidate.Name
		next.RelPath = strings.Replace(current.RelPath, previous, version, 1)
		next.Size = candidate.Size
		next.SHA = strings.TrimPrefix(candidate.Digest, "sha256:")
		if !strings.HasPrefix(candidate.Digest, "sha256:") {
			return current, errors.New("missing SHA-256")
		}
		return next, nil
	}
	return current, nil
}

func (source *updateSource) wheel(ctx context.Context, current installedVersion) (installedVersion, error) {
	var metadata struct {
		Info struct{ Version string }
		URLs []struct {
			Filename, URL string
			Yanked        bool
			Size          int64
			Digests       struct{ SHA256 string }
		}
	}
	if err := source.read(ctx, "https://pypi.org/pypi/onnxruntime/json", &metadata); err != nil {
		return current, err
	}
	previous, _, _ := strings.Cut(strings.TrimPrefix(current.RelPath, "onnxruntime-"), "-")
	version := metadata.Info.Version
	if !newer(version, previous) {
		return current, nil
	}
	wanted := strings.Replace(current.RelPath, previous, version, 1)
	for _, wheel := range metadata.URLs {
		if !wheel.Yanked && wheel.Filename == wanted && strings.HasPrefix(wheel.URL, "https://files.pythonhosted.org/") && path.Base(wheel.URL) == wanted {
			return installedVersion{PackFile: PackFile{RelPath: wanted, URL: wheel.URL, Size: wheel.Size, SHA: wheel.Digests.SHA256}, Version: version}, nil
		}
	}
	return current, nil
}

func (source *updateSource) model(ctx context.Context, current installedVersion) (installedVersion, error) {
	prefix, tail, ok := strings.Cut(current.URL, "/resolve/")
	if !ok {
		return current, nil
	}
	commit, name, ok := strings.Cut(tail, "/")
	if !ok {
		return current, nil
	}
	name, err := url.PathUnescape(name)
	if err != nil {
		return current, err
	}
	switch path.Ext(name) {
	case ".onnx", ".safetensors", ".gguf", ".bin", ".pth", ".pt", ".data", ".model", ".txt", ".json":
	default:
		return current, nil
	}
	repo := strings.TrimPrefix(prefix, "https://huggingface.co/")
	metadata, ok := source.models[repo]
	if !ok {
		if err := source.read(ctx, "https://huggingface.co/api/models/"+repo+"?blobs=true", &metadata); err != nil {
			return current, err
		}
		revision, err := hex.DecodeString(metadata.SHA)
		if err != nil || len(revision) != 20 {
			return current, errors.New("invalid model revision")
		}
		source.models[repo] = metadata
	}
	if commit == metadata.SHA {
		return current, nil
	}
	for _, file := range metadata.Siblings {
		if file.Name == name && file.LFS.SHA != "" {
			next := current
			next.Version = metadata.SHA[:10]
			next.URL = strings.Replace(current.URL, "/resolve/"+commit+"/", "/resolve/"+metadata.SHA+"/", 1)
			next.Size, next.SHA = file.LFS.Size, file.LFS.SHA
			return next, nil
		}
	}
	return current, nil
}
