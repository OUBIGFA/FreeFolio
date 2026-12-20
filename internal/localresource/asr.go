package localresource

import (
	"archive/tar"
	"bytes"
	"compress/bzip2"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// ASRRuntime is shared by every transcription model and downloaded on demand.
func ASRRuntime() (Resource, bool) {
	r := Resource{ID: "sherpa-onnx-asr", Name: "sherpa-onnx 2.0.3 CPU"}
	variant := ""
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		variant = "win-x64-shared-MT-Release-no-tts"
		r.Size, r.SHA = 30850705, "e1536db1fcd1dde829f3cf26dfdbf60909aee6984983f6cd16b03b1352ac43fc"
	case "linux/amd64":
		variant = "linux-x64-shared-no-tts"
		r.Size, r.SHA = 27264882, "c16987540bc90cd10bab271023b2dcfb0864892b5af74cb1c9a9c7f1c4efe3af"
	case "darwin/arm64":
		variant = "osx-arm64-shared-no-tts"
		r.Size, r.SHA = 20241643, "611aee84500fbc8a1295c05c15afeefa74380602ddc1a212e8a703cfe76981fd"
	case "darwin/amd64":
		variant = "osx-x64-shared-no-tts"
		r.Size, r.SHA = 22792603, "d44a9a15dfd318e4db403676056fd89a4984b363dd466a74f130928eb62a325d"
	default:
		return Resource{}, false
	}
	r.File = "sherpa-onnx-v2.0.3-" + variant + ".tar.bz2"
	r.URL = "https://github.com/k2-fsa/sherpa-onnx/releases/download/v2.0.3/" + r.File
	return r, true
}

var asrInference = make(chan struct{}, 1)

// Transcribe runs only verified local resources in a cancellable child process.
// The caller supplies bounded mono PCM16 WAV segments, in source order.
func Transcribe(ctx context.Context, root, modelID string, chunks [][]byte, progress func(int, int)) (string, error) {
	pack, ok := ASRModel(modelID)
	if !ok || len(chunks) == 0 || len(chunks) > 180 {
		return "", errors.New("invalid transcription model or audio segments")
	}
	select {
	case asrInference <- struct{}{}:
		defer func() { <-asrInference }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	for _, f := range pack.Files {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if _, err := verifyPackFile(root, f); err != nil {
			return "", err
		}
	}
	r, ok := ASRRuntime()
	if !ok {
		return "", errors.New("local transcription is unavailable on this platform")
	}
	r = ActiveResource(root, r)
	f, err := verified(root, r)
	if err != nil {
		return "", err
	}
	defer f.Close()
	scratch, err := os.MkdirTemp("", "freefolio-asr-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(scratch)
	exe, err := extractASRRuntime(ctx, f, r.File, scratch)
	if err != nil {
		return "", err
	}
	baseArgs, err := asrArguments(root, modelID)
	if err != nil {
		return "", err
	}
	var files []string
	for i, data := range chunks {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if len(data) < 44 || len(data) > 12<<20 || !bytes.HasPrefix(data, []byte("RIFF")) {
			return "", errors.New("invalid transcription audio segment")
		}
		name := filepath.Join(scratch, fmt.Sprintf("audio-%04d.wav", i))
		if err := os.WriteFile(name, data, 0600); err != nil {
			return "", err
		}
		files = append(files, name)
	}
	var transcripts []string
	if progress != nil {
		progress(0, len(chunks))
	}
	// Bound the recognizer's simultaneous streams for hour-long recordings.
	// A failed or cancelled batch never publishes the earlier partial text.
	for start := 0; start < len(files); start += 4 {
		end := min(start+4, len(files))
		args := append(append([]string(nil), baseArgs...), files[start:end]...)
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Dir = filepath.Dir(exe)
		cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+filepath.Join(scratch, "lib"), "DYLD_LIBRARY_PATH="+filepath.Join(scratch, "lib"))
		hideConsole(cmd)
		var out bytes.Buffer
		logs := &tailBuffer{max: 8192}
		cmd.Stdout, cmd.Stderr = &out, logs
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", fmt.Errorf("local transcription failed: %w: %s", err, logs.String())
		}
		text, err := parseASRResults(out.Bytes(), end-start)
		if err != nil {
			return "", err
		}
		if text != "" {
			transcripts = append(transcripts, text)
		}
		if progress != nil {
			progress(end, len(chunks))
		}
	}
	if len(transcripts) == 0 {
		return "", errors.New("no speech was recognized")
	}
	return strings.Join(transcripts, "\n"), nil
}

func asrArguments(root, id string) ([]string, error) {
	dir := filepath.Join(root, "asr", id)
	file := func(name string) string { return filepath.Join(dir, name) }
	args := []string{"--num-threads=4", "--provider=cpu", "--debug=false"}
	switch id {
	case "sensevoice-small-int8":
		args = append(args, "--sense-voice-model="+file("model.int8.onnx"), "--tokens="+file("tokens.txt"), "--sense-voice-language=auto", "--sense-voice-use-itn=true")
	case "qwen3-asr-0.6b-int8", "qwen3-asr-1.7b-int8":
		args = append(args, "--qwen3-asr-conv-frontend="+file("conv_frontend.onnx"), "--qwen3-asr-encoder="+file("encoder.int8.onnx"), "--qwen3-asr-decoder="+file("decoder.int8.onnx"), "--qwen3-asr-tokenizer="+file("tokenizer"), "--qwen3-asr-temperature=0", "--qwen3-asr-max-new-tokens=1024")
	case "whisper-small-int8":
		args = append(args, "--whisper-encoder="+file("small-encoder.int8.onnx"), "--whisper-decoder="+file("small-decoder.int8.onnx"), "--tokens="+file("small-tokens.txt"), "--whisper-task=transcribe")
	default:
		return nil, errors.New("unknown transcription model")
	}
	return args, nil
}

func parseASRResults(raw []byte, count int) (string, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	var lines []string
	for i := 0; i < count; i++ {
		var result struct {
			Text *string `json:"text"`
		}
		if err := d.Decode(&result); err != nil || result.Text == nil {
			return "", errors.New("incomplete or invalid transcription output")
		}
		if text := strings.TrimSpace(*result.Text); text != "" {
			lines = append(lines, text)
		}
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return "", errors.New("unexpected extra transcription output")
	}
	return strings.Join(lines, "\n"), nil
}

// Extract only the runner and its libraries from the checksum-verified archive.
// Library links must stay beside their targets; no archive path escapes scratch.
func extractASRRuntime(ctx context.Context, input io.Reader, archiveName, scratch string) (string, error) {
	tr := tar.NewReader(bzip2.NewReader(input))
	prefix := strings.TrimSuffix(archiveName, ".tar.bz2") + "/"
	executable := "sherpa-onnx-offline"
	if runtime.GOOS == "windows" {
		executable += ".exe"
	}
	links := map[string]string{}
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		name := strings.TrimPrefix(h.Name, prefix)
		dir, base := path.Dir(name), path.Base(name)
		wanted := name == "bin/"+executable || dir == "bin" && strings.HasSuffix(base, ".dll") || dir == "lib" && (strings.Contains(base, ".so") || strings.HasSuffix(base, ".dylib"))
		if !strings.HasPrefix(h.Name, prefix) || !wanted {
			continue
		}
		if path.Clean(name) != name || strings.ContainsAny(name, "\\:") || h.Size < 0 || h.Size > 128<<20 {
			return "", errors.New("unsafe transcription runtime entry")
		}
		target := filepath.Join(scratch, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return "", err
		}
		if h.Typeflag == tar.TypeSymlink && dir == "lib" && path.Base(h.Linkname) == h.Linkname && h.Linkname != "." && h.Linkname != ".." {
			links[target] = h.Linkname
			continue
		}
		if h.Typeflag != tar.TypeReg {
			return "", errors.New("unsupported transcription runtime entry")
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
		if err != nil {
			return "", err
		}
		_, copyErr := io.CopyN(f, tr, h.Size)
		closeErr := f.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if closeErr != nil {
			return "", closeErr
		}
	}
	for target, link := range links {
		if err := os.Symlink(link, target); err != nil {
			return "", err
		}
	}
	exe := filepath.Join(scratch, "bin", executable)
	if _, err := os.Stat(exe); err != nil {
		return "", err
	}
	return exe, nil
}
