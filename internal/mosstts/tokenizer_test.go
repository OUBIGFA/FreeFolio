package mosstts

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func protoField(n uint64, value []byte) []byte {
	b := binary.AppendUvarint(nil, n<<3|2)
	b = binary.AppendUvarint(b, uint64(len(value)))
	return append(b, value...)
}

func testTokenizerModel() []byte {
	var b []byte
	for i, p := range []string{"<unk>", "▁", "a", "b", "ab", "中", "文", "中文"} {
		piece := protoField(1, []byte(p))
		piece = append(piece, 21)
		piece = binary.LittleEndian.AppendUint32(piece, math.Float32bits(float32(i)))
		if i == 0 {
			piece = append(piece, 24, 2)
		}
		b = append(b, protoField(1, piece)...)
	}
	b = append(b, protoField(2, []byte{24, 2})...)
	return b
}

func TestTokenizerBPEWhitespaceAndUnknown(t *testing.T) {
	p, err := NewTokenizer(testTokenizerModel())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		text string
		want []int32
	}{
		{" ab  中文 ", []int32{1, 4, 1, 7}}, {"", nil}, {"ab?", []int32{1, 4, 0}},
	} {
		if got := p.Encode(tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%q: %v != %v", tc.text, got, tc.want)
		}
	}
}

func TestTokenizerRejectsMalformedModel(t *testing.T) {
	for _, b := range [][]byte{nil, {10, 255}, {255, 255}, protoField(2, []byte{24, 1})} {
		if _, err := NewTokenizer(b); err == nil {
			t.Fatalf("accepted invalid model %x", b)
		}
	}
}

// The optional real-model check compares the Go frontend with token IDs shipped
// by OpenMOSS; model weights remain outside the repository and test suite.
func TestOfficialTokenizerSamples(t *testing.T) {
	dir := os.Getenv("FREEFOLIO_MOSS_MODELS")
	if dir == "" {
		t.Skip("set FREEFOLIO_MOSS_MODELS for official tokenizer fixtures")
	}
	b, err := os.ReadFile(filepath.Join(dir, "MOSS-TTS-Nano-100M-ONNX", "tokenizer.model"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewTokenizer(b)
	if err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(filepath.Join(dir, "MOSS-TTS-Nano-100M-ONNX", "browser_poc_manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Samples []struct {
			Text   string  `json:"text"`
			Tokens []int32 `json:"text_token_ids"`
		} `json:"text_samples"`
	}
	if err = json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Samples) == 0 {
		t.Fatal("missing reference samples")
	}
	for _, s := range m.Samples {
		if got := p.Encode(s.Text); !reflect.DeepEqual(got, s.Tokens) {
			t.Errorf("%q: got %v want %v", s.Text, got, s.Tokens)
		}
	}
}
