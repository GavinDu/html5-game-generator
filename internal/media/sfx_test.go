package media

import (
	"bytes"
	"testing"
)

func TestSFXWAVMakesShortValidWAVs(t *testing.T) {
	for _, id := range SFXIDs() {
		b := SFXWAV(id)
		if len(b) < 44 || !bytes.HasPrefix(b, []byte("RIFF")) || string(b[8:12]) != "WAVE" {
			t.Fatalf("%s: not a WAV", id)
		}
		if len(b) > 64<<10 {
			t.Fatalf("%s: %d bytes, want a short effect", id, len(b))
		}
		if !bytes.Equal(b, SFXWAV(id)) {
			t.Fatalf("%s: not deterministic", id)
		}
	}
	if SFXWAV("nope") != nil {
		t.Fatal("unknown id should return nil")
	}
}
