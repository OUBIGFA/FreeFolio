package localresource

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/mosstts"
)

// GenerateSpeech isolates ONNX's global runtime state from both the UI and the
// cutout worker. Cancellation terminates inference and publishes no attachment.
func GenerateSpeech(ctx context.Context, root string, req mosstts.Request) ([]byte, error) {
	select {
	case inference <- struct{}{}:
		defer func() { <-inference }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	scratch, err := os.MkdirTemp("", "freefolio-moss-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	cmd := exec.CommandContext(ctx, executable, "moss-worker", root, scratch)
	configureComfyCmd(cmd)
	cmd.Stdin = bytes.NewReader(b)
	var output bytes.Buffer
	logs := &tailBuffer{max: 8192}
	cmd.Stdout = &output
	cmd.Stderr = logs
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("MOSS inference failed: %w: %s", err, logs.String())
	}
	if output.Len() < 44 || !bytes.HasPrefix(output.Bytes(), []byte("RIFF")) {
		return nil, errors.New("MOSS returned invalid WAV")
	}
	return output.Bytes(), nil
}

func SpeechWorker(root, scratch string, stdin io.Reader, stdout io.Writer) error {
	var req mosstts.Request
	d := json.NewDecoder(io.LimitReader(stdin, 90<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(&req); err != nil {
		return err
	}
	for _, f := range mossPack.Files {
		if _, err := verifyPackFile(root, f); err != nil {
			return err
		}
	}
	r, ok := Runtime()
	if !ok {
		return errors.New("MOSS runtime is unavailable on this platform")
	}
	r = ActiveResource(root, r)
	f, err := verified(root, r)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := zip.NewReader(f, r.Size)
	if err != nil {
		return err
	}
	reader, err := z.Open(r.member)
	if err != nil {
		return err
	}
	defer reader.Close()
	library := filepath.Join(scratch, filepath.Base(r.member))
	out, err := os.OpenFile(library, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(reader, 64<<20))
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	b, err := mosstts.Synthesize(context.Background(), filepath.Join(root, "moss"), library, req, nil)
	if err != nil {
		return err
	}
	_, err = stdout.Write(b)
	return err
}

func MossNativeOptions(values map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for k, v := range values {
		if !strings.HasPrefix(k, "moss.") {
			return nil, fmt.Errorf("unsupported MOSS option %s", k)
		}
		out[strings.TrimPrefix(k, "moss.")] = v
	}
	_, err := mosstts.ParseOptions(out)
	return out, err
}
