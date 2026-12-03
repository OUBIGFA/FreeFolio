package mosstts

import (
	"math"
	"math/rand/v2"
	"sort"
	"strings"
)

func sample(values []float32, random bool, temperature float64, topK int, topP float64, rng *rand.Rand) int {
	best := 0
	for i, v := range values {
		if v > values[best] {
			best = i
		}
	}
	if !random {
		return best
	}
	type score struct {
		id          int
		value, prob float64
	}
	a := make([]score, len(values))
	for i, v := range values {
		a[i] = score{id: i, value: float64(v) / temperature}
	}
	sort.SliceStable(a, func(i, j int) bool { return a[i].value > a[j].value })
	if topK > 0 && topK < len(a) {
		threshold := a[topK-1].value
		end := topK
		for end < len(a) && a[end].value == threshold {
			end++
		}
		a = a[:end]
	}
	sum := 0.0
	for i := range a {
		a[i].prob = math.Exp(a[i].value - a[0].value)
		sum += a[i].prob
	}
	if topP > 0 && topP < 1 {
		total := 0.0
		end := 0
		for end < len(a) {
			total += a[end].prob / sum
			end++
			if total > topP {
				break
			}
		}
		a = a[:end]
		sum = 0
		for _, s := range a {
			sum += s.prob
		}
	}
	x := rng.Float64() * sum
	for _, s := range a {
		x -= s.prob
		if x <= 0 {
			return s.id
		}
	}
	return best
}

// Split retains every non-whitespace character, preferring punctuation or word
// boundaries without splitting a UTF-8 rune or exceeding the actual token budget.
func (p *Tokenizer) Split(text string, budget int) []string {
	if budget < 1 {
		budget = 1
	}
	var chunks []string
	text = strings.TrimSpace(text)
	for text != "" {
		if len(p.Encode(text)) <= budget {
			chunks = append(chunks, text)
			break
		}
		r := []rune(text)
		low, high, best := 1, len(r), 1
		for low <= high {
			mid := (low + high) / 2
			if len(p.Encode(string(r[:mid]))) <= budget {
				best = mid
				low = mid + 1
			} else {
				high = mid - 1
			}
		}
		cut := best
		for i := best - 1; i >= max(0, best-25); i-- {
			if strings.ContainsRune(" 。！？；，,.!?;:\n\t", r[i]) {
				cut = i + 1
				break
			}
		}
		chunk := strings.TrimSpace(string(r[:cut]))
		if chunk != "" {
			chunks = append(chunks, chunk)
		}
		text = strings.TrimSpace(string(r[cut:]))
	}
	return chunks
}
