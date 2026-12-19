package media

import (
	"bytes"
	"encoding/binary"
	"math"
)

// Sound effect ids a compiled recipe game can play. Each is a short
// synthesized 16-bit mono WAV, small enough to ship with every game.
const (
	SFXPop    = "pop"    // a goodie is caught or tapped
	SFXBonk   = "bonk"   // a hazard costs a life
	SFXChime  = "chime"  // a progress milestone lights up
	SFXJingle = "jingle" // the goal is reached
)

// SFXIDs lists every sound effect SFXWAV can make, in a fixed order.
func SFXIDs() []string { return []string{SFXPop, SFXBonk, SFXChime, SFXJingle} }

// SFXWAV synthesizes one sound effect. An unknown id returns nil.
func SFXWAV(id string) []byte {
	const rate = 22050
	type note struct{ start, dur, from, to, gain float64 }
	var notes []note
	square := false
	switch id {
	case SFXPop:
		notes = []note{{0, 0.11, 700, 1400, 0.55}}
	case SFXBonk:
		notes = []note{{0, 0.22, 260, 110, 0.45}}
		square = true
	case SFXChime:
		for i, f := range []float64{1046.5, 1318.5, 1568.0} {
			notes = append(notes, note{float64(i) * 0.07, 0.42, f, f, 0.32})
		}
	case SFXJingle:
		for i, f := range []float64{523.25, 659.25, 783.99, 1046.5, 1318.5} {
			notes = append(notes, note{float64(i) * 0.11, 0.5, f, f, 0.3})
		}
	default:
		return nil
	}
	end := 0.0
	for _, n := range notes {
		end = math.Max(end, n.start+n.dur)
	}
	samples := make([]float64, int(end*rate)+1)
	for _, n := range notes {
		first := int(n.start * rate)
		count := int(n.dur * rate)
		phase := 0.0
		for j := 0; j < count && first+j < len(samples); j++ {
			t := float64(j) / float64(count)
			f := n.from + (n.to-n.from)*t
			phase += 2 * math.Pi * f / rate
			v := math.Sin(phase) + 0.25*math.Sin(2*phase)
			if square {
				v = math.Tanh(3 * math.Sin(phase))
			}
			attack := math.Min(1, float64(j)/(0.004*rate))
			env := attack * math.Exp(-5*t)
			samples[first+j] += v * env * n.gain
		}
	}
	pcm := make([]int16, len(samples))
	for i, v := range samples {
		pcm[i] = int16(math.Max(-1, math.Min(1, v)) * 32767)
	}
	return wav(rate, pcm)
}

func wav(rate int, samples []int16) []byte {
	var buf bytes.Buffer
	dataSize := len(samples) * 2
	buf.WriteString("RIFF")
	binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	binary.Write(&buf, binary.LittleEndian, uint32(16))
	binary.Write(&buf, binary.LittleEndian, uint16(1))
	binary.Write(&buf, binary.LittleEndian, uint16(1))
	binary.Write(&buf, binary.LittleEndian, uint32(rate))
	binary.Write(&buf, binary.LittleEndian, uint32(rate*2))
	binary.Write(&buf, binary.LittleEndian, uint16(2))
	binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	binary.Write(&buf, binary.LittleEndian, uint32(dataSize))
	binary.Write(&buf, binary.LittleEndian, samples)
	return buf.Bytes()
}
