package mosstts

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

func TestSamplingGreedyAndTopK(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	if sample([]float32{1, 3, 2}, false, 1, 0, 1, r) != 1 {
		t.Fatal("greedy chose wrong token")
	}
	for range 20 {
		if sample([]float32{1, 3, 2}, true, 1, 1, 1, r) != 1 {
			t.Fatal("top k ignored")
		}
	}
}
func TestChunkTextPreservesContentAndBudget(t *testing.T) {
	p, err := NewTokenizer(testTokenizerModel())
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("ab 中文 ", 20)
	chunks := p.Split(text, 6)
	if len(chunks) < 2 {
		t.Fatal("long input not split")
	}
	var got []int32
	for _, s := range chunks {
		tokens := p.Encode(s)
		if len(tokens) > 6 {
			t.Fatalf("budget exceeded: %s %v", s, tokens)
		}
		got = append(got, tokens...)
	}
	if !reflect.DeepEqual(got, p.Encode(text)) {
		t.Fatal("chunking lost or duplicated words")
	}
}
