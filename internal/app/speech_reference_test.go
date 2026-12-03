package app

import (
	"bytes"
	"math"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/mosstts"
	"github.com/mewkiz/flac"
	"github.com/mewkiz/flac/frame"
	"github.com/mewkiz/flac/meta"
)

func TestSpeechReferenceDecodesFLACAndPreservesStereo(t *testing.T) {
	var b bytes.Buffer
	info := &meta.StreamInfo{BlockSizeMin: 1024, BlockSizeMax: 1024, SampleRate: 24000, NChannels: 2, BitsPerSample: 16, NSamples: 1024}
	enc, err := flac.NewEncoder(&b, info)
	if err != nil {
		t.Fatal(err)
	}
	f := &frame.Frame{Header: frame.Header{HasFixedBlockSize: true, BlockSize: 1024, SampleRate: 24000, Channels: frame.ChannelsLR, BitsPerSample: 16}}
	for ch := range 2 {
		samples := make([]int32, 1024)
		for i := range samples {
			samples[i] = int32(math.Sin(float64(i)/10) * float64(1000+1000*ch))
		}
		f.Subframes = append(f.Subframes, &frame.Subframe{SubHeader: frame.SubHeader{Pred: frame.PredVerbatim}, Samples: samples, NSamples: len(samples)})
	}
	if err = enc.WriteFrame(f); err != nil {
		t.Fatal(err)
	}
	if err = enc.Close(); err != nil {
		t.Fatal(err)
	}
	wav, err := speechReferenceWAV(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	pcm, err := mosstts.ReferencePCM(wav)
	if err != nil {
		t.Fatal(err)
	}
	if len(pcm) != 4096 {
		t.Fatalf("incorrect resampled length %d", len(pcm))
	}
	if math.Abs(float64(pcm[100]*2-pcm[2148])) > .001 {
		t.Fatal("stereo channels lost")
	}
	if _, err = speechReferenceWAV([]byte("fLaCbroken")); err == nil {
		t.Fatal("accepted corrupt FLAC")
	}
}
