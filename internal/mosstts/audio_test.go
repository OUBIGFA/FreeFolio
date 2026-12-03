package mosstts

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

func TestWAVRoundTripAndReferenceResample(t *testing.T) {
	pcm := make([][]float32, 2)
	for ch := range pcm {
		pcm[ch] = make([]float32, 2400)
		for i := range pcm[ch] {
			pcm[ch][i] = float32(.5 * math.Sin(2*math.Pi*440*float64(i)/24000))
		}
	}
	wav, err := EncodeWAV(pcm, 24000)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReferencePCM(wav)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 9600 {
		t.Fatalf("stereo 48kHz length %d", len(got))
	}
	for _, i := range []int{120, 130, 140} {
		want := float32(.5 * math.Sin(2*math.Pi*440*float64(i)/48000))
		if math.Abs(float64(got[i]-want)) > .003 {
			t.Fatalf("resample[%d] %g != %g", i, got[i], want)
		}
	}
}

func TestReferenceRejectsCorruptWAV(t *testing.T) {
	b, _ := EncodeWAV([][]float32{{0, .1}, {0, .1}}, 48000)
	for _, v := range [][]byte{nil, []byte("not audio"), b[:30], append(bytes.Clone(b), 0)} {
		if _, err := ReferencePCM(v); err == nil {
			t.Fatal("accepted malformed WAV")
		}
	}
	binary.LittleEndian.PutUint32(b[24:], 0)
	if _, err := ReferencePCM(b); err == nil {
		t.Fatal("accepted zero sample rate")
	}
}
