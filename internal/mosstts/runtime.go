package mosstts

// Inference algorithms are adapted from OpenMOSS/MOSS-TTS-Nano revision
// dc75ef90620157bc73cd2950614c79b4eba3ee01 (Apache-2.0). This Go port adds
// explicit tensor ownership, cancellation checks and incomplete-output errors.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"

	ort "github.com/getcharzp/onnxruntime_purego"
)

type Request struct {
	Text      string         `json:"text"`
	Voice     string         `json:"voice"`
	Reference []byte         `json:"reference,omitempty"`
	Seed      uint64         `json:"seed"`
	Options   map[string]any `json:"options,omitempty"`
}
type Options struct {
	Threads          int     `json:"threads"`
	MaxFrames        int     `json:"max_frames"`
	ChunkTokens      int     `json:"chunk_tokens"`
	Mode             string  `json:"mode"`
	Streaming        bool    `json:"streaming"`
	TextTemperature  float64 `json:"text_temperature"`
	TextTopP         float64 `json:"text_top_p"`
	TextTopK         int     `json:"text_top_k"`
	AudioTemperature float64 `json:"audio_temperature"`
	AudioTopP        float64 `json:"audio_top_p"`
	AudioTopK        int     `json:"audio_top_k"`
	Repetition       float64 `json:"repetition_penalty"`
}

func ParseOptions(values map[string]any) (Options, error) {
	o := Options{Threads: 4, MaxFrames: 375, ChunkTokens: 75, Mode: "fixed", Streaming: true, TextTemperature: 1, TextTopP: 1, TextTopK: 50, AudioTemperature: .8, AudioTopP: .95, AudioTopK: 25, Repetition: 1.2}
	if values != nil {
		b, err := json.Marshal(values)
		if err != nil {
			return o, err
		}
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		if err = d.Decode(&o); err != nil {
			return o, err
		}
	}
	if o.Threads < 1 || o.Threads > 64 || o.MaxFrames < 1 || o.MaxFrames > 1500 || o.ChunkTokens < 1 || o.ChunkTokens > 250 || o.Mode != "fixed" && o.Mode != "full" && o.Mode != "greedy" || o.TextTemperature <= 0 || o.TextTemperature > 3 || o.AudioTemperature <= 0 || o.AudioTemperature > 3 || o.TextTopP <= 0 || o.TextTopP > 1 || o.AudioTopP <= 0 || o.AudioTopP > 1 || o.TextTopK < 0 || o.TextTopK > 16384 || o.AudioTopK < 0 || o.AudioTopK > 1024 || o.Repetition < 1 || o.Repetition > 3 {
		return o, errors.New("invalid MOSS generation options")
	}
	return o, nil
}

type manifest struct {
	Voices []struct {
		Voice string    `json:"voice"`
		Codes [][]int32 `json:"prompt_audio_codes"`
	} `json:"builtin_voices"`
	Templates struct {
		Prefix    []int32 `json:"user_prompt_prefix_token_ids"`
		After     []int32 `json:"user_prompt_after_reference_token_ids"`
		Assistant []int32 `json:"assistant_prompt_prefix_token_ids"`
	} `json:"prompt_templates"`
}
type inferenceEngine struct {
	ctx      context.Context
	engine   *ort.Engine
	options  *ort.SessionOptions
	sessions map[string]*ort.Session
	root     string
	config   Options
	manifest manifest
	rng      *rand.Rand
}

// tensorInputs owns each input exactly once. run releases input handles after
// inference; returned output handles belong to its caller, including KV caches.
type tensorInputs struct {
	values map[string]*ort.Value
	err    error
}

func inputs() *tensorInputs { return &tensorInputs{values: map[string]*ort.Value{}} }
func (t *tensorInputs) i(name string, shape []int64, v []int32) {
	if t.err != nil {
		return
	}
	t.values[name], t.err = ort.NewTensor(shape, v)
}
func (t *tensorInputs) f(name string, shape []int64, v []float32) {
	if t.err != nil {
		return
	}
	t.values[name], t.err = ort.NewTensor(shape, v)
}
func closeValues(v map[string]*ort.Value) {
	for _, a := range v {
		if a != nil {
			a.Close()
		}
	}
}
func (e *inferenceEngine) run(name string, t *tensorInputs) (map[string]*ort.Value, error) {
	defer closeValues(t.values)
	if t.err != nil {
		return nil, t.err
	}
	if err := e.ctx.Err(); err != nil {
		return nil, err
	}
	s := e.sessions[name]
	if s == nil {
		files := map[string]string{"prefill": "MOSS-TTS-Nano-100M-ONNX/moss_tts_prefill.onnx", "decode": "MOSS-TTS-Nano-100M-ONNX/moss_tts_decode_step.onnx", "fixed": "MOSS-TTS-Nano-100M-ONNX/moss_tts_local_fixed_sampled_frame.onnx", "local": "MOSS-TTS-Nano-100M-ONNX/moss_tts_local_cached_step.onnx", "encode": "MOSS-Audio-Tokenizer-Nano-ONNX/moss_audio_tokenizer_encode.onnx", "audio": "MOSS-Audio-Tokenizer-Nano-ONNX/moss_audio_tokenizer_decode_full.onnx", "stream": "MOSS-Audio-Tokenizer-Nano-ONNX/moss_audio_tokenizer_decode_step.onnx"}
		file, ok := files[name]
		if !ok {
			return nil, errors.New("unknown MOSS graph")
		}
		var err error
		s, err = e.engine.NewSession(filepath.Join(e.root, filepath.FromSlash(file)), e.options)
		if err != nil {
			return nil, fmt.Errorf("load %s: %w", name, err)
		}
		e.sessions[name] = s
	}
	return s.Run(t.values)
}
func floats(v map[string]*ort.Value, name string) ([]float32, error) {
	a, ok := v[name]
	if !ok {
		return nil, fmt.Errorf("missing tensor %s", name)
	}
	b, err := ort.GetTensorData[float32](a)
	return append([]float32(nil), b...), err
}
func ints(v map[string]*ort.Value, name string) ([]int32, error) {
	a, ok := v[name]
	if !ok {
		return nil, fmt.Errorf("missing tensor %s", name)
	}
	b, err := ort.GetTensorData[int32](a)
	return append([]int32(nil), b...), err
}
func cache(v map[string]*ort.Value, prefix, replacement string) map[string]*ort.Value {
	out := map[string]*ort.Value{}
	for k, a := range v {
		if strings.HasPrefix(k, prefix) {
			out[replacement+strings.TrimPrefix(k, prefix)] = a
			delete(v, k)
		}
	}
	return out
}

func Synthesize(ctx context.Context, root, library string, req Request, progress func(int, int)) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Text) == "" || len([]rune(req.Text)) > 20000 {
		return nil, errors.New("speech text must contain 1 to 20000 characters")
	}
	o, err := ParseOptions(req.Options)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(root, "MOSS-TTS-Nano-100M-ONNX", "tokenizer.model"))
	if err != nil {
		return nil, err
	}
	tokenizer, err := NewTokenizer(b)
	if err != nil {
		return nil, err
	}
	b, err = os.ReadFile(filepath.Join(root, "MOSS-TTS-Nano-100M-ONNX", "browser_poc_manifest.json"))
	if err != nil {
		return nil, err
	}
	e := &inferenceEngine{ctx: ctx, root: root, config: o, sessions: map[string]*ort.Session{}, rng: rand.New(rand.NewPCG(req.Seed, req.Seed^0x9e3779b97f4a7c15))}
	if err = json.Unmarshal(b, &e.manifest); err != nil {
		return nil, err
	}
	e.engine, err = ort.NewEngine(library)
	if err != nil {
		return nil, err
	}
	defer e.engine.Close()
	e.options, err = e.engine.NewSessionOptions()
	if err != nil {
		return nil, err
	}
	defer e.options.Close()
	if err = e.options.SetIntraOpNumThreads(o.Threads); err != nil {
		return nil, err
	}
	defer func() {
		for _, s := range e.sessions {
			s.Close()
		}
	}()
	var reference []int32
	if len(req.Reference) > 0 {
		wave, err := ReferencePCM(req.Reference)
		if err != nil {
			return nil, err
		}
		t := inputs()
		t.f("waveform", []int64{1, 2, int64(len(wave) / 2)}, wave)
		t.i("input_lengths", []int64{1}, []int32{int32(len(wave) / 2)})
		v, err := e.run("encode", t)
		if err != nil {
			return nil, err
		}
		reference, err = ints(v, "audio_codes")
		closeValues(v)
		if err != nil {
			return nil, err
		}
	} else {
		if req.Voice == "" {
			req.Voice = "Junhao"
		}
		for _, v := range e.manifest.Voices {
			if v.Voice == req.Voice {
				for _, row := range v.Codes {
					if len(row) != 16 {
						return nil, errors.New("invalid preset audio codes")
					}
					reference = append(reference, row...)
				}
				break
			}
		}
	}
	if len(reference) == 0 || len(reference)%16 != 0 {
		return nil, errors.New("unknown or invalid voice preset")
	}
	chunks := tokenizer.Split(req.Text, o.ChunkTokens)
	pcm := [][]float32{{}, {}}
	for i, text := range chunks {
		if progress != nil {
			progress(i, len(chunks))
		}
		audio, err := e.generate(reference, tokenizer.Encode(text))
		if err != nil {
			return nil, fmt.Errorf("speech segment %d/%d: %w", i+1, len(chunks), err)
		}
		for ch := range pcm {
			if i > 0 {
				pcm[ch] = append(pcm[ch], make([]float32, 4800)...)
			}
			pcm[ch] = append(pcm[ch], audio[ch]...)
		}
		if len(pcm[0]) > 48000*600 {
			return nil, errors.New("generated audio exceeds 10 minutes")
		}
	}
	if progress != nil {
		progress(len(chunks), len(chunks))
	}
	return EncodeWAV(pcm, 48000)
}

func (e *inferenceEngine) generate(reference, text []int32) ([][]float32, error) {
	var rows []int32
	addText := func(ids []int32) {
		for _, id := range ids {
			rows = append(rows, id)
			for range 16 {
				rows = append(rows, 1024)
			}
		}
	}
	addText(e.manifest.Templates.Prefix)
	addText([]int32{6})
	for at := 0; at < len(reference); at += 16 {
		rows = append(rows, 8)
		rows = append(rows, reference[at:at+16]...)
	}
	addText([]int32{7})
	addText(e.manifest.Templates.After)
	addText(text)
	addText(e.manifest.Templates.Assistant)
	addText([]int32{6})
	length := len(rows) / 17
	t := inputs()
	t.i("input_ids", []int64{1, int64(length), 17}, rows)
	mask := make([]int32, length)
	for i := range mask {
		mask[i] = 1
	}
	t.i("attention_mask", []int64{1, int64(length)}, mask)
	v, err := e.run("prefill", t)
	if err != nil {
		return nil, err
	}
	hidden, err := floats(v, "global_hidden")
	past := cache(v, "present_", "past_")
	closeValues(v)
	defer func() { closeValues(past) }()
	if err != nil {
		return nil, err
	}
	if len(hidden) < 768 {
		return nil, errors.New("invalid global hidden state")
	}
	hidden = hidden[len(hidden)-768:]
	seen := make([]map[int32]bool, 16)
	for i := range seen {
		seen[i] = map[int32]bool{}
	}
	var frames []int32
	finished := false
	for step := 0; step < e.config.MaxFrames; step++ {
		if err = e.ctx.Err(); err != nil {
			return nil, err
		}
		frame, more, err := e.frame(hidden, seen)
		if err != nil {
			return nil, err
		}
		if !more {
			finished = true
			break
		}
		frames = append(frames, frame...)
		for i, n := range frame {
			seen[i][n] = true
		}
		t = inputs()
		row := append([]int32{9}, frame...)
		t.i("input_ids", []int64{1, 1, 17}, row)
		t.i("past_valid_lengths", []int64{1}, []int32{int32(length)})
		for k, a := range past {
			t.values[k] = a
		}
		past = nil
		v, err = e.run("decode", t)
		if err != nil {
			return nil, err
		}
		hidden, err = floats(v, "global_hidden")
		past = cache(v, "present_", "past_")
		closeValues(v)
		if err != nil {
			return nil, err
		}
		if len(hidden) < 768 {
			return nil, errors.New("invalid decode state")
		}
		hidden = hidden[len(hidden)-768:]
		length++
	}
	if !finished {
		return nil, errors.New("speech reached its frame limit before completing; increase maximum frames or reduce chunk tokens")
	}
	if len(frames) == 0 {
		return nil, errors.New("model returned no audio")
	}
	return e.decodeAudio(frames)
}

func (e *inferenceEngine) frame(hidden []float32, seen []map[int32]bool) ([]int32, bool, error) {
	if e.config.Mode == "fixed" {
		t := inputs()
		t.f("global_hidden", []int64{1, 768}, hidden)
		mask := make([]int32, 16*1024)
		for ch, tokens := range seen {
			for n := range tokens {
				if n >= 0 && n < 1024 {
					mask[ch*1024+int(n)] = 1
				}
			}
		}
		t.i("repetition_seen_mask", []int64{1, 16, 1024}, mask)
		u := make([]float32, 16)
		for i := range u {
			u[i] = min(.99999994, float32(e.rng.Float64()))
		}
		t.f("assistant_random_u", []int64{1}, []float32{min(.99999994, float32(e.rng.Float64()))})
		t.f("audio_random_u", []int64{1, 16}, u)
		v, err := e.run("fixed", t)
		if err != nil {
			return nil, false, err
		}
		defer closeValues(v)
		cont, err := ints(v, "should_continue")
		if err != nil || len(cont) != 1 {
			return nil, false, errors.New("invalid frame continuation")
		}
		f, err := ints(v, "frame_token_ids")
		if err == nil && len(f) != 16 {
			err = errors.New("invalid audio frame")
		}
		return f, cont[0] != 0, err
	}
	past := map[string]*ort.Value{}
	defer func() { closeValues(past) }()
	valid := int32(0)
	step := func(typ, token, audio, channel int32) ([]float32, []float32, error) {
		t := inputs()
		t.f("global_hidden", []int64{1, 768}, hidden)
		for k, n := range map[string]int32{"text_token_id": token, "audio_token_id": audio, "channel_index": channel, "step_type": typ, "past_valid_lengths": valid} {
			t.i(k, []int64{1}, []int32{n})
		}
		if valid == 0 {
			t.f("local_past_key_0", []int64{1, 0, 12, 64}, nil)
			t.f("local_past_value_0", []int64{1, 0, 12, 64}, nil)
		} else {
			for k, v := range past {
				t.values[k] = v
			}
			past = nil
		}
		v, err := e.run("local", t)
		if err != nil {
			return nil, nil, err
		}
		past = cache(v, "local_present_", "local_past_")
		defer closeValues(v)
		valid++
		a, err := floats(v, "text_logits")
		if err != nil {
			return nil, nil, err
		}
		b, err := floats(v, "audio_logits")
		return a, b, err
	}
	logits, _, err := step(0, 0, 0, 0)
	if err != nil {
		return nil, false, err
	}
	if len(logits) < 10 {
		return nil, false, errors.New("invalid text logits")
	}
	o := e.config
	random := o.Mode != "greedy"
	if sample([]float32{logits[9], logits[7]}, random, o.TextTemperature, o.TextTopK, o.TextTopP, e.rng) != 0 {
		return nil, false, nil
	}
	_, audio, err := step(1, 9, 0, 0)
	if err != nil {
		return nil, false, err
	}
	frame := make([]int32, 16)
	for ch := range 16 {
		if ch > 0 {
			_, audio, err = step(2, 0, frame[ch-1], int32(ch-1))
			if err != nil {
				return nil, false, err
			}
		}
		if len(audio) < (ch+1)*1024 {
			return nil, false, errors.New("invalid audio logits")
		}
		scores := append([]float32(nil), audio[ch*1024:(ch+1)*1024]...)
		for n := range seen[ch] {
			if n < 0 || n >= 1024 {
				continue
			}
			if scores[n] < 0 {
				scores[n] *= float32(o.Repetition)
			} else {
				scores[n] /= float32(o.Repetition)
			}
		}
		frame[ch] = int32(sample(scores, random, o.AudioTemperature, o.AudioTopK, o.AudioTopP, e.rng))
	}
	return frame, true, nil
}

func (e *inferenceEngine) decodeAudio(frames []int32) ([][]float32, error) {
	pcm := [][]float32{{}, {}}
	state := map[string]*ort.Value{}
	defer func() { closeValues(state) }()
	var mapping map[string]string
	if e.config.Streaming {
		b, err := os.ReadFile(filepath.Join(e.root, "MOSS-Audio-Tokenizer-Nano-ONNX", "codec_browser_onnx_meta.json"))
		if err != nil {
			return nil, err
		}
		var meta struct {
			Stream struct {
				Offsets []map[string]json.RawMessage `json:"transformer_offsets"`
				Caches  []map[string]json.RawMessage `json:"attention_caches"`
			} `json:"streaming_decode"`
		}
		if err = json.Unmarshal(b, &meta); err != nil {
			return nil, err
		}
		mapping = map[string]string{}
		t := inputs()
		add := func(spec map[string]json.RawMessage, ik, ok, sk string, float bool, fill int32) {
			var in, out string
			var shape []int64
			if err := json.Unmarshal(spec[ik], &in); err != nil {
				t.err = err
				return
			}
			if err := json.Unmarshal(spec[ok], &out); err != nil {
				t.err = err
				return
			}
			if err := json.Unmarshal(spec[sk], &shape); err != nil {
				t.err = err
				return
			}
			n := int64(1)
			for _, s := range shape {
				if s < 0 || s > 10_000_000 || n > 10_000_000/max(1, s) {
					t.err = errors.New("invalid codec cache shape")
					return
				}
				n *= s
			}
			if float {
				t.f(in, shape, make([]float32, n))
			} else {
				v := make([]int32, n)
				for i := range v {
					v[i] = fill
				}
				t.i(in, shape, v)
			}
			mapping[out] = in
		}
		for _, s := range meta.Stream.Offsets {
			add(s, "input_name", "output_name", "shape", false, 0)
		}
		for _, s := range meta.Stream.Caches {
			add(s, "offset_input_name", "offset_output_name", "offset_shape", false, 0)
			add(s, "cached_keys_input_name", "cached_keys_output_name", "cache_shape", true, 0)
			add(s, "cached_values_input_name", "cached_values_output_name", "cache_shape", true, 0)
			add(s, "cached_positions_input_name", "cached_positions_output_name", "positions_shape", false, -1)
		}
		if t.err != nil {
			closeValues(t.values)
			return nil, t.err
		}
		state = t.values
	}
	step := len(frames)
	name := "audio"
	if e.config.Streaming {
		step = 16 * 8
		name = "stream"
	}
	for start := 0; start < len(frames); start += step {
		part := frames[start:min(len(frames), start+step)]
		t := inputs()
		t.i("audio_codes", []int64{1, int64(len(part) / 16), 16}, part)
		t.i("audio_code_lengths", []int64{1}, []int32{int32(len(part) / 16)})
		for k, v := range state {
			t.values[k] = v
		}
		state = nil
		v, err := e.run(name, t)
		if err != nil {
			return nil, err
		}
		state = map[string]*ort.Value{}
		for out, in := range mapping {
			a, ok := v[out]
			if !ok {
				closeValues(v)
				return nil, errors.New("missing streaming codec state")
			}
			state[in] = a
			delete(v, out)
		}
		audio, err := floats(v, "audio")
		if err != nil {
			closeValues(v)
			return nil, err
		}
		length, err := ints(v, "audio_lengths")
		closeValues(v)
		if err != nil || len(length) != 1 || length[0] < 0 || int(length[0]) > len(audio)/2 {
			return nil, errors.New("invalid decoded audio shape")
		}
		for ch := range 2 {
			pcm[ch] = append(pcm[ch], audio[ch*(len(audio)/2):ch*(len(audio)/2)+int(length[0])]...)
		}
	}
	for _, c := range pcm {
		for _, v := range c {
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				return nil, errors.New("invalid decoded audio")
			}
		}
	}
	return pcm, nil
}
