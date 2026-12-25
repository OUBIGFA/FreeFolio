package localresource

import (
	"context"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type resourceTransport func(*http.Request) (*http.Response, error)

func (transport resourceTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestThreeNPMUpdate(t *testing.T) {
	data := "updated"
	digest := sha512.Sum512([]byte(data))
	file := PackFile{RelPath: "three-0.187.0.tgz", Size: 3, SHA: shaHex([]byte("old")), URL: threeTarballs + "0.187.0.tgz"}
	pack := ResourcePack{ID: "threejs", Files: []PackFile{file}}
	root, config := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(root, file.RelPath), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: resourceTransport(func(req *http.Request) (*http.Response, error) {
		response := &http.Response{StatusCode: 200, Header: http.Header{}}
		content := data
		if req.URL.Path == "/three/latest" {
			content = fmt.Sprintf(`{"version":"0.188.0","dist":{"integrity":"sha512-%s","tarball":"%s0.188.0.tgz"}}`, base64.StdEncoding.EncodeToString(digest[:]), threeTarballs)
		} else if req.Header.Get("Range") == "bytes=0-0" {
			response.StatusCode = 206
			response.Header.Set("Content-Range", "bytes 0-0/7")
			content = data[:1]
		}
		response.Body = io.NopCloser(strings.NewReader(content))
		response.ContentLength = int64(len(content))
		return response, nil
	})}
	ctx := context.Background()
	updates, err := (&updateSource{client: client}).check(ctx, root, nil, []ResourcePack{pack})
	if err != nil || updates[pack.ID].Version != "0.188.0" {
		t.Fatalf("update %v, %v", updates, err)
	}
	if err = updates[pack.ID].install(ctx, root, config, client, nil, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err = LoadVersions(root, config); err != nil {
		t.Fatal(err)
	}
	if _, err = verifyPackFile(root, file); err != nil || !PackPresent(root, pack) {
		t.Fatalf("reloaded update: %v", err)
	}
}

func TestResourceUpdateSources(t *testing.T) {
	root := t.TempDir()
	model := Resource{ID: "sample", File: "part.onnx", Size: 3, SHA: shaHex([]byte("old")), URL: "https://huggingface.co/test/model/resolve/abc/part.onnx"}
	for _, name := range []string{"part.onnx", "second.onnx"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pack := ResourcePack{ID: "sample-pack", Files: []PackFile{{RelPath: "second.onnx", Size: 3, SHA: model.SHA, URL: "https://huggingface.co/test/model/resolve/abc/second.onnx"}}}
	revision := strings.Repeat("a", 40)
	digest := shaHex([]byte("new!"))
	calls := 0
	prerelease := false
	client := &http.Client{Transport: resourceTransport(func(req *http.Request) (*http.Response, error) {
		var response string
		switch req.URL.Host {
		case "huggingface.co":
			calls++
			response = fmt.Sprintf(`{"sha":%q,"siblings":[{"rfilename":"part.onnx","lfs":{"size":4,"sha256":%q}},{"rfilename":"second.onnx","lfs":{"size":4,"sha256":%q}}]}`, revision, digest, digest)
		case "api.github.com":
			response = fmt.Sprintf(`{"tag_name":"v1.4.0","prerelease":%t,"assets":[{"name":"bob-linux-x86_64","size":4,"digest":"sha256:%s"}]}`, prerelease, digest)
		case "pypi.org":
			response = fmt.Sprintf(`{"info":{"version":"1.32.0"},"urls":[{"filename":"onnxruntime-1.32.0-cp311-cp311-win_amd64.whl","url":"https://files.pythonhosted.org/packages/onnxruntime-1.32.0-cp311-cp311-win_amd64.whl","size":4,"digests":{"sha256":%q}}]}`, digest)
		default:
			return nil, errors.New("unexpected update provider")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}
	source := updateSource{client: client, models: make(map[string]modelMetadata)}
	found, err := source.check(context.Background(), root, []Resource{model}, []ResourcePack{pack})
	if err != nil || len(found) != 2 || calls != 1 || found[pack.ID].Size != 4 || found[model.ID].Version != revision[:10] {
		t.Fatalf("updates: %+v calls: %d error: %v", found, calls, err)
	}
	bob, _ := BobRuntime()
	current := installedVersion{PackFile: bob.packFile()}
	for _, disabled := range []bool{false, true} {
		prerelease = disabled
		next, err := source.latest(context.Background(), bob.ID, current)
		if err != nil || disabled != (next == current) {
			t.Fatalf("prerelease %t: %+v %v", disabled, next, err)
		}
	}
	wheel, err := source.wheel(context.Background(), installedVersion{PackFile: PackFile{RelPath: "onnxruntime-1.28.0-cp311-cp311-win_amd64.whl"}})
	if err != nil || wheel.Version != "1.32.0" || wheel.SHA != digest {
		t.Fatalf("runtime update: %+v %v", wheel, err)
	}
	if newer("1.2.3-beta.1", "1.2.2") || newer("1.1.10", "1.2.0") || !newer("1.2.10", "1.2.9") || !newer("1.0.1", "1.0") || !newer("1.1", "1.0.1") || newer("1.0", "1.0.1") {
		t.Fatal("version comparison")
	}

	// A legacy Bob version recorded in versions upgrades to the current pinned baseline even if GitHub is unreachable.
	legacyRoot := t.TempDir()
	legacyBytes := []byte("legacy-bob")
	legacyFile := PackFile{RelPath: "bob-0.1.10-linux-x86_64", URL: "https://github.com/Bndrwe/bob/releases/download/v0.1.10/bob-linux-x86_64", SHA: shaHex(legacyBytes), Size: int64(len(legacyBytes))}
	if err := os.WriteFile(filepath.Join(legacyRoot, legacyFile.RelPath), legacyBytes, 0600); err != nil {
		t.Fatal(err)
	}
	resourceVersions.Store(filepath.Clean(legacyRoot), versionTable{
		bob.packFile().versionKey(): {PackFile: legacyFile, Version: "0.1.10"},
	})
	defer resourceVersions.Delete(filepath.Clean(legacyRoot))
	offline := updateSource{client: &http.Client{Transport: resourceTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("offline")
	})}, models: make(map[string]modelMetadata)}
	legacyUpdates, _ := offline.check(context.Background(), legacyRoot, []Resource{bob}, nil)
	if got := legacyUpdates[bob.ID]; got.Version != BobVersionTag || got.Size != bob.Size {
		t.Fatalf("legacy Bob update = %+v, want version %s size %d", got, BobVersionTag, bob.Size)
	}
}

func TestLoadVersionsRecognizesLegacyScultaAtSamePath(t *testing.T) {
	pack, ok := ScultaPack()
	if !ok {
		t.Skip("Sculta is unavailable on this build target")
	}
	data := []byte("legacy-sculta")
	legacy := installedVersion{
		Version: "0.4.7",
		PackFile: PackFile{
			RelPath: pack.Files[0].RelPath,
			URL:     "https://example.invalid/sculta-0.4.7",
			Size:    int64(len(data)),
			SHA:     shaHex(data),
		},
	}
	root, config := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(root, legacy.RelPath), data, 0600); err != nil {
		t.Fatal(err)
	}
	original := legacyScultaVersions
	legacyScultaVersions = []installedVersion{legacy}
	defer func() { legacyScultaVersions = original }()
	resourceVersions.Delete(filepath.Clean(root))
	defer resourceVersions.Delete(filepath.Clean(root))

	if err := LoadVersions(root, config); err != nil {
		t.Fatal(err)
	}
	if got := activeVersion(root, pack.Files[0]); got.Version != legacy.Version || got.SHA != legacy.SHA {
		t.Fatalf("legacy Sculta was not recognized: %+v", got)
	}
}

func TestResourceUpdateRollbackAndReload(t *testing.T) {
	root, config := t.TempDir(), t.TempDir()
	payloads := map[string]string{"/first": "changed", "/second": "next"}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { io.WriteString(w, payloads[req.URL.Path]) }))
	defer server.Close()
	var update ResourceUpdate
	pack := ResourcePack{ID: "model"}
	for _, name := range []string{"first", "second"} {
		base := PackFile{RelPath: name, Size: int64(len(name)), SHA: shaHex([]byte(name)), URL: server.URL + "/" + name}
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		next := base
		next.SHA = shaHex([]byte(payloads["/"+name]))
		next.Size = int64(len(payloads["/"+name]))
		update.files = append(update.files, fileUpdate{base: base, current: installedVersion{PackFile: base}, next: installedVersion{PackFile: next, Version: "next"}})
		pack.Files = append(pack.Files, base)
	}
	var backup string
	install := func(ctx context.Context, dir string) error {
		return update.install(ctx, root, dir, server.Client(), nil, func(path string) error { backup = path; return nil })
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := install(ctx, config); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	payloads["/second"] = "oops"
	if err := install(context.Background(), config); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("accepted corrupt download: %v", err)
	}
	payloads["/second"] = "next"
	if err := install(context.Background(), filepath.Join(root, "first")); err == nil {
		t.Fatal("expected persistence failure")
	}
	for _, base := range pack.Files {
		if _, err := verifyExactFile(root, base); err != nil || backup != "" {
			t.Fatalf("rollback lost old resource: %v", err)
		}
	}
	if err := install(context.Background(), config); err != nil {
		t.Fatal(err)
	}
	if backup == "" || update.Pending(root) || !PackPresent(root, pack) {
		t.Fatal("update not activated")
	}
	resourceVersions.Delete(root)
	if err := LoadVersions(root, config); err != nil {
		t.Fatal(err)
	}
	for _, base := range pack.Files {
		if _, err := verifyPackFile(root, base); err != nil {
			t.Fatal(err)
		}
	}
	if err := install(context.Background(), config); err != nil {
		t.Fatal(err)
	}
}
