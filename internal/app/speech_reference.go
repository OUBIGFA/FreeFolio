package app

import (
	"bytes"
	"errors"
	"io"
	"math"

	"github.com/OUBIGFA/FreeFolio/internal/mosstts"
	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
)

// Decode compressed references in the UI host layer. The inference worker only
// receives bounded PCM WAV and keeps MyGo dependencies out of the domain layer.
func speechReferenceWAV(data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > 64<<20 {
		return nil, errors.New("reference audio exceeds size limit")
	}
	if bytes.HasPrefix(data, []byte("RIFF")) {
		if _, err := mosstts.ReferencePCM(data); err != nil {
			return nil, err
		}
		return data, nil
	}
	d, _, err := audio.NewDecoder(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	rate, channels := d.SampleRate(), d.Channels()
	if rate < 8000 || rate > 192000 || channels < 1 || channels > 2 {
		return nil, errors.New("unsupported reference audio format")
	}
	pcm := make([][]float32, channels)
	buf := make([]float32, 4096*channels)
	for {
		n, err := d.Read(buf)
		if n%channels != 0 {
			return nil, errors.New("incomplete reference audio frame")
		}
		if len(pcm[0])+n/channels > rate*60 {
			return nil, errors.New("reference audio exceeds 60 seconds")
		}
		for i := 0; i < n; i++ {
			if math.IsNaN(float64(buf[i])) || math.IsInf(float64(buf[i]), 0) {
				return nil, errors.New("invalid reference audio sample")
			}
			pcm[i%channels] = append(pcm[i%channels], buf[i])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, io.ErrNoProgress
		}
	}
	return mosstts.EncodeWAV(pcm, rate)
}
