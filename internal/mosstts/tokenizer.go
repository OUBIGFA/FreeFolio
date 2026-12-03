// Package mosstts implements the pinned OpenMOSS Nano ONNX inference pipeline.
package mosstts

import (
	"container/heap"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

// SentencePiece BPE and its precompiled Darts normalizer follow Google's
// Apache-2.0 implementation. Only inference fields used by the pinned model
// are read; training options are not interpreted. See third_party/moss-tts.
type piece struct {
	id    int32
	score float32
	kind  uint64
}
type Tokenizer struct {
	pieces              map[string]piece
	user                []string
	bytes               map[byte]int32
	unknown             int32
	trie                []uint32
	normalized          []byte
	dummy, trim, escape bool
}

type field struct {
	n       uint64
	integer uint64
	data    []byte
}

func protoFields(b []byte) ([]field, error) {
	var out []field
	for len(b) > 0 {
		key, n := binary.Uvarint(b)
		if n <= 0 || key>>3 == 0 {
			return nil, errors.New("invalid model protobuf")
		}
		b = b[n:]
		f := field{n: key >> 3}
		switch key & 7 {
		case 0:
			v, n := binary.Uvarint(b)
			if n <= 0 {
				return nil, errors.New("invalid model varint")
			}
			f.integer = v
			b = b[n:]
		case 2:
			v, n := binary.Uvarint(b)
			if n <= 0 || v > uint64(len(b)-n) {
				return nil, errors.New("invalid model field length")
			}
			b = b[n:]
			f.data = b[:v]
			b = b[v:]
		case 5:
			if len(b) < 4 {
				return nil, errors.New("short model float")
			}
			f.data = b[:4]
			b = b[4:]
		default:
			return nil, errors.New("unsupported model protobuf wire type")
		}
		out = append(out, f)
	}
	return out, nil
}

func NewTokenizer(b []byte) (*Tokenizer, error) {
	fs, err := protoFields(b)
	if err != nil {
		return nil, err
	}
	p := &Tokenizer{pieces: map[string]piece{}, bytes: map[byte]int32{}, unknown: -1, dummy: true, trim: true, escape: true}
	modelType := uint64(1)
	id := int32(0)
	for _, f := range fs {
		if f.n < 1 || f.n > 3 {
			continue
		}
		inner, err := protoFields(f.data)
		if err != nil {
			return nil, err
		}
		switch f.n {
		case 1:
			name := ""
			v := piece{id: id, kind: 1}
			id++
			for _, s := range inner {
				switch s.n {
				case 1:
					name = string(s.data)
				case 2:
					if len(s.data) != 4 {
						return nil, errors.New("invalid piece score")
					}
					v.score = math.Float32frombits(binary.LittleEndian.Uint32(s.data))
				case 3:
					v.kind = s.integer
				}
			}
			if name == "" {
				return nil, errors.New("empty piece")
			}
			p.pieces[name] = v
			if v.kind == 2 {
				p.unknown = v.id
			}
			if v.kind == 4 {
				p.user = append(p.user, name)
			}
			if v.kind == 6 {
				var value uint8
				if _, err := fmt.Sscanf(name, "<0x%02X>", &value); err != nil {
					return nil, err
				}
				p.bytes[value] = v.id
			}
		case 2:
			for _, s := range inner {
				if s.n == 3 {
					modelType = s.integer
				}
			}
		case 3:
			for _, s := range inner {
				switch s.n {
				case 2:
					if len(s.data) < 4 {
						return nil, errors.New("short normalization map")
					}
					n := int(binary.LittleEndian.Uint32(s.data))
					if n%4 != 0 || n < 4 || n > len(s.data)-4 {
						return nil, errors.New("invalid normalization map")
					}
					for off := 4; off < 4+n; off += 4 {
						p.trie = append(p.trie, binary.LittleEndian.Uint32(s.data[off:]))
					}
					p.normalized = s.data[4+n:]
				case 3:
					p.dummy = s.integer != 0
				case 4:
					p.trim = s.integer != 0
				case 5:
					p.escape = s.integer != 0
				}
			}
		}
	}
	if modelType != 2 || p.unknown < 0 || len(p.pieces) < 2 {
		return nil, errors.New("expected SentencePiece BPE model with unknown token")
	}
	return p, nil
}

func (p *Tokenizer) userPrefix(s string) string {
	best := ""
	for _, v := range p.user {
		if len(v) > len(best) && strings.HasPrefix(s, v) {
			best = v
		}
	}
	return best
}
func dartOffset(u uint32) uint32 { return (u >> 10) << ((u & (1 << 9)) >> 6) }
func (p *Tokenizer) normalize(s string) string {
	var out strings.Builder
	for len(s) > 0 {
		if u := p.userPrefix(s); u != "" {
			out.WriteString(u)
			s = s[len(u):]
			continue
		}
		n, replacement := 0, ""
		if len(p.trie) > 0 {
			pos := dartOffset(p.trie[0])
			for i := 0; i < len(s); i++ {
				pos ^= uint32(s[i])
				if int(pos) >= len(p.trie) {
					break
				}
				u := p.trie[pos]
				if u&0x800000ff != uint32(s[i]) {
					break
				}
				pos ^= dartOffset(u)
				if u&0x100 != 0 && int(pos) < len(p.trie) {
					start := int(p.trie[pos] & 0x7fffffff)
					if start >= len(p.normalized) {
						break
					}
					rest := p.normalized[start:]
					end := 0
					for end < len(rest) && rest[end] != 0 {
						end++
					}
					n = i + 1
					replacement = string(rest[:end])
				}
			}
		}
		if n == 0 {
			_, n = utf8.DecodeRuneInString(s)
			replacement = s[:n]
		}
		out.WriteString(replacement)
		s = s[n:]
	}
	s = out.String()
	if p.trim {
		s = strings.Trim(s, " ")
		for strings.Contains(s, "  ") {
			s = strings.ReplaceAll(s, "  ", " ")
		}
	}
	if s != "" && p.dummy {
		s = " " + s
	}
	if p.escape {
		s = strings.ReplaceAll(s, " ", "▁")
	}
	return s
}

type symbol struct {
	text       string
	prev, next int
	user       bool
}
type merge struct {
	left, right, size int
	score             float32
}
type merges []merge

func (m merges) Len() int { return len(m) }
func (m merges) Less(i, j int) bool {
	if m[i].score == m[j].score {
		return m[i].left < m[j].left
	}
	return m[i].score > m[j].score
}
func (m merges) Swap(i, j int) { m[i], m[j] = m[j], m[i] }
func (m *merges) Push(v any)   { *m = append(*m, v.(merge)) }
func (m *merges) Pop() any     { a := *m; v := a[len(a)-1]; *m = a[:len(a)-1]; return v }

func (p *Tokenizer) Encode(text string) []int32 {
	text = p.normalize(text)
	if text == "" {
		return nil
	}
	var symbols []symbol
	for len(text) > 0 {
		u := p.userPrefix(text)
		n := len(u)
		if n == 0 {
			_, n = utf8.DecodeRuneInString(text)
		}
		i := len(symbols)
		symbols = append(symbols, symbol{text: text[:n], prev: i - 1, next: i + 1, user: u != ""})
		text = text[n:]
	}
	symbols[len(symbols)-1].next = -1
	q := &merges{}
	add := func(i, j int) {
		if i < 0 || j < 0 || symbols[i].user || symbols[j].user {
			return
		}
		s := symbols[i].text + symbols[j].text
		if v, ok := p.pieces[s]; ok && v.kind == 1 {
			heap.Push(q, merge{i, j, len(s), v.score})
		}
	}
	for i := 0; i < len(symbols)-1; i++ {
		add(i, i+1)
	}
	for q.Len() > 0 {
		m := heap.Pop(q).(merge)
		a, b := &symbols[m.left], &symbols[m.right]
		if a.next != m.right || len(a.text)+len(b.text) != m.size || a.text == "" || b.text == "" {
			continue
		}
		a.text += b.text
		a.next = b.next
		b.text = ""
		if a.next >= 0 {
			symbols[a.next].prev = m.left
		}
		add(a.prev, m.left)
		add(m.left, a.next)
	}
	var ids []int32
	for i := 0; i >= 0; i = symbols[i].next {
		s := symbols[i].text
		if v, ok := p.pieces[s]; ok && (v.kind == 1 || v.kind == 4) {
			ids = append(ids, v.id)
			continue
		}
		if len(p.bytes) == 256 {
			for _, v := range []byte(s) {
				ids = append(ids, p.bytes[v])
			}
		} else if len(ids) == 0 || ids[len(ids)-1] != p.unknown {
			ids = append(ids, p.unknown)
		}
	}
	return ids
}
