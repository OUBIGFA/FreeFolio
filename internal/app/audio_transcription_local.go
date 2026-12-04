package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"os"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/mosstts"
	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/vorbis"
)

// Local input stays in memory until it is attached. The bytes transcribed are
// the same bytes inserted, even if the source file changes during inference.
func localAudioFile(ctx context.Context, file string) ([]byte, [][]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (256<<20)+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > 256<<20 {
		return nil, nil, errors.New(i18n.T("本地转写支持最大 256 MiB、最长 60 分钟的音频"))
	}
	chunks, err := transcriptionChunks(ctx, data)
	return data, chunks, err
}

// Each model consumes short audio windows. Split near quiet boundaries without
// dropping or overlapping samples, then low-pass resample to mono 16 kHz PCM.
func transcriptionChunks(ctx context.Context, data []byte) ([][]byte, error) {
	d, _, err := audio.NewDecoder(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New(i18n.T("无法读取音频，请选择 WAV、MP3、FLAC 或 Ogg Vorbis 文件"))
	}
	ch, rate := d.Channels(), d.SampleRate()
	if ch < 1 || ch > 8 || rate < 8000 || rate > 192000 {
		return nil, errors.New(i18n.T("音频声道数或采样率不受支持"))
	}
	if d.Len() > int64(rate)*3600 {
		return nil, errors.New(i18n.T("本地转写支持最大 256 MiB、最长 60 分钟的音频"))
	}
	var chunks [][]byte
	var mono []float32
	buffer := make([]float32, 4096*ch)
	frames := int64(0)
	appendChunk := func(n int) error {
		resampled, err := transcriptionResample(ctx, mono[:n], rate)
		if err != nil {
			return err
		}
		wav, err := mosstts.EncodeWAV([][]float32{resampled}, 16000)
		if err != nil {
			return err
		}
		chunks = append(chunks, wav)
		copy(mono, mono[n:])
		mono = mono[:len(mono)-n]
		return nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, readErr := d.Read(buffer)
		if n%ch != 0 {
			return nil, errors.New("incomplete audio frame")
		}
		frames += int64(n / ch)
		if frames > int64(rate)*3600 {
			return nil, errors.New(i18n.T("本地转写支持最大 256 MiB、最长 60 分钟的音频"))
		}
		for i := 0; i < n; i += ch {
			v := float32(0)
			for j := 0; j < ch; j++ {
				v += buffer[i+j] / float32(ch)
			}
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				return nil, errors.New("non-finite audio sample")
			}
			mono = append(mono, v)
		}
		for len(mono) >= rate*28 {
			cut, quiet := rate*28, math.Inf(1)
			// Choose the last equally quiet boundary so silence does not create
			// unnecessarily short chunks. Every original sample is retained.
			for at := rate * 22; at <= rate*28; at += rate / 10 {
				energy := 0.0
				for _, v := range mono[at-rate/20 : at] {
					energy += float64(v * v)
				}
				if energy <= quiet {
					cut, quiet = at, energy
				}
			}
			if err := appendChunk(cut); err != nil {
				return nil, err
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
		if n == 0 {
			return nil, io.ErrNoProgress
		}
	}
	if len(mono) > 0 {
		if err := appendChunk(len(mono)); err != nil {
			return nil, err
		}
	}
	if len(chunks) == 0 {
		return nil, errors.New(i18n.T("音频中没有可转写的内容"))
	}
	return chunks, nil
}

func transcriptionResample(ctx context.Context, input []float32, rate int) ([]float32, error) {
	if rate == 16000 {
		return input, nil
	}
	out := make([]float32, max(1, int(math.Round(float64(len(input))*16000/float64(rate)))))
	cutoff := math.Min(1, 16000/float64(rate))
	radius := int(math.Ceil(12 / cutoff))
	for i := range out {
		if i%16000 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		pos := float64(i) * float64(rate) / 16000
		center := int(pos)
		sum, weight := 0.0, 0.0
		for j := max(0, center-radius+1); j < min(len(input), center+radius+1); j++ {
			d := pos - float64(j)
			if math.Abs(d) >= float64(radius) {
				continue
			}
			u := math.Pi * d * cutoff
			sinc := 1.0
			if math.Abs(u) > 1e-10 {
				sinc = math.Sin(u) / u
			}
			w := sinc * (.5 + .5*math.Cos(math.Pi*d/float64(radius)))
			sum += float64(input[j]) * w
			weight += w
		}
		if weight != 0 {
			out[i] = float32(sum / weight)
		}
	}
	return out, nil
}

func (p *transcriptionPanel) localModel() (localresource.ResourcePack, bool) {
	id := p.host.preferences().TranscriptionModel
	if id == "" {
		id = "sensevoice-small-int8"
		for _, model := range localresource.ASRModels {
			if p.host.optionalResources().installed[model.ID] {
				id = model.ID
				break
			}
		}
	}
	return localresource.ASRModel(id)
}
