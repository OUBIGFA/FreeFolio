package mosstts

import (
	"encoding/binary"
	"errors"
	"math"
)

// EncodeWAV writes interleaved PCM16, retaining the model's stereo channels.
func EncodeWAV(channels [][]float32, rate int) ([]byte, error) {
	if len(channels) < 1 || len(channels) > 2 || rate < 8000 || rate > 192000 {
		return nil, errors.New("invalid WAV layout")
	}
	n := len(channels[0])
	for _, c := range channels {
		if len(c) != n {
			return nil, errors.New("unequal audio channels")
		}
	}
	size := n * len(channels) * 2
	if size > 256<<20 {
		return nil, errors.New("audio exceeds 256 MiB")
	}
	b := make([]byte, 44+size)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], uint16(len(channels)))
	binary.LittleEndian.PutUint32(b[24:], uint32(rate))
	binary.LittleEndian.PutUint32(b[28:], uint32(rate*len(channels)*2))
	binary.LittleEndian.PutUint16(b[32:], uint16(len(channels)*2))
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(size))
	for i := range n {
		for ch, c := range channels {
			v := float64(c[i])
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, errors.New("non-finite model audio")
			}
			v = math.Max(-1, math.Min(1, v))
			binary.LittleEndian.PutUint16(b[44+2*(i*len(channels)+ch):], uint16(int16(math.Round(v*32767))))
		}
	}
	return b, nil
}

// ReferencePCM accepts uncompressed mono/stereo WAV, then uses a windowed-sinc
// low-pass resampler to produce the codec's channel-major stereo at 48 kHz.
func ReferencePCM(b []byte) ([]float32, error) {
	fail := errors.New("reference audio must be a valid PCM or float WAV, mono/stereo, at most 60 seconds")
	if len(b) < 44 || len(b) > 64<<20 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" || uint64(binary.LittleEndian.Uint32(b[4:]))+8 != uint64(len(b)) {
		return nil, fail
	}
	format, ch, rate, bits, align := 0, 0, 0, 0, 0
	var data []byte
	for at := 12; at+8 <= len(b); {
		name := string(b[at : at+4])
		n := uint64(binary.LittleEndian.Uint32(b[at+4:]))
		at += 8
		if n > uint64(len(b)-at) {
			return nil, fail
		}
		v := b[at : at+int(n)]
		at += int(n) + int(n&1)
		if name == "fmt " {
			if len(v) < 16 {
				return nil, fail
			}
			format = int(binary.LittleEndian.Uint16(v))
			ch = int(binary.LittleEndian.Uint16(v[2:]))
			rate = int(binary.LittleEndian.Uint32(v[4:]))
			align = int(binary.LittleEndian.Uint16(v[12:]))
			bits = int(binary.LittleEndian.Uint16(v[14:]))
			if format == 65534 && len(v) >= 40 {
				format = int(binary.LittleEndian.Uint16(v[24:]))
			}
		}
		if name == "data" {
			data = v
		}
	}
	if ch < 1 || ch > 2 || rate < 8000 || rate > 192000 || align != ch*(bits/8) || align == 0 || len(data)%align != 0 || len(data) == 0 {
		return nil, fail
	}
	if format != 1 && format != 3 || format == 1 && (bits != 8 && bits != 16 && bits != 24 && bits != 32) || format == 3 && bits != 32 {
		return nil, fail
	}
	frames := len(data) / align
	if frames > rate*60 {
		return nil, fail
	}
	outFrames := int(math.Round(float64(frames) * 48000 / float64(rate)))
	result := make([]float32, outFrames*2)
	for channel := 0; channel < 2; channel++ {
		x := make([]float32, frames)
		for i := range frames {
			v := data[i*align+min(channel, ch-1)*(bits/8):]
			var value float64
			if format == 3 {
				value = float64(math.Float32frombits(binary.LittleEndian.Uint32(v)))
			} else {
				switch bits {
				case 8:
					value = (float64(v[0]) - 128) / 128
				case 16:
					value = float64(int16(binary.LittleEndian.Uint16(v))) / 32768
				case 24:
					value = float64(int32(uint32(v[0])<<8|uint32(v[1])<<16|uint32(v[2])<<24)>>8) / 8388608
				case 32:
					value = float64(int32(binary.LittleEndian.Uint32(v))) / 2147483648
				}
			}
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return nil, fail
			}
			x[i] = float32(math.Max(-1, math.Min(1, value)))
		}
		if rate == 48000 {
			copy(result[channel*outFrames:], x)
			continue
		}
		cutoff := math.Min(1, 48000/float64(rate))
		radius := int(math.Ceil(16 / cutoff))
		for i := range outFrames {
			pos := float64(i) * float64(rate) / 48000
			center := int(pos)
			sum, weight := 0.0, 0.0
			for j := max(0, center-radius+1); j < min(frames, center+radius+1); j++ {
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
				sum += float64(x[j]) * w
				weight += w
			}
			if weight != 0 {
				result[channel*outFrames+i] = float32(sum / weight)
			}
		}
	}
	return result, nil
}
