package restyle

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeImagesAPI answers images/edits like the real endpoint. faithful
// redraws the first input image at 1024x1024 with tinted colours and the
// same shapes; otherwise it answers with an error.
func fakeImagesAPI(t *testing.T, faithful bool, calls *atomic.Int32, check func(r *http.Request)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/images/edits" {
			http.Error(w, "wrong route", http.StatusNotFound)
			return
		}
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			t.Errorf("multipart: %v", err)
		}
		if check != nil {
			check(r)
		}
		if !faithful {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"bad things"}}`))
			return
		}
		f, _, err := r.FormFile("image[]")
		if err != nil {
			t.Fatalf("no image: %v", err)
		}
		src, err := png.Decode(f)
		if err != nil {
			t.Fatalf("decode input: %v", err)
		}
		const size = 1024
		sb := src.Bounds()
		out := image.NewNRGBA(image.Rect(0, 0, size, size))
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				c := color.NRGBAModel.Convert(src.At(sb.Min.X+x*sb.Dx()/size, sb.Min.Y+y*sb.Dy()/size)).(color.NRGBA)
				c.B = uint8(min(255, int(c.B)+40))
				out.SetNRGBA(x, y, c)
			}
		}
		var buf bytes.Buffer
		_ = png.Encode(&buf, out)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(buf.Bytes())}}})
	}))
}

func someKidSprite(t *testing.T) *image.NRGBA {
	t.Helper()
	for name, s := range kidSprites(t) {
		if strings.Contains(name, "penguin") {
			return s
		}
	}
	t.Fatal("no penguin sprite in inventory")
	return nil
}

func TestOpenAIEditorSendsSpriteControlAndPrompt(t *testing.T) {
	var calls atomic.Int32
	srv := fakeImagesAPI(t, true, &calls, func(r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("auth header = %q", got)
		}
		f := r.MultipartForm
		for k, want := range map[string]string{"model": "gpt-image-1", "background": "transparent", "output_format": "png", "size": "1024x1024", "quality": "low"} {
			if got := f.Value[k]; len(got) != 1 || got[0] != want {
				t.Errorf("%s = %v, want %s", k, got, want)
			}
		}
		if p := f.Value["prompt"]; len(p) != 1 || !strings.Contains(p[0], "penguin") || !strings.Contains(p[0], "sticker") {
			t.Errorf("prompt = %v", p)
		}
		if imgs := f.File["image[]"]; len(imgs) != 2 {
			t.Errorf("sent %d images, want sprite and control map", len(imgs))
		}
	})
	defer srv.Close()

	sprite := someKidSprite(t)
	ed := OpenAIEditor{BaseURL: srv.URL, APIKey: "test-key", Model: "gpt-image-1", Quality: "low", Client: srv.Client()}
	out := Apply(context.Background(), Model{Editor: ed}, Input{Sprite: sprite, Style: "sticker", Label: "penguin"})
	if calls.Load() != 1 {
		t.Fatalf("calls = %d", calls.Load())
	}
	if out.FellBack {
		t.Fatalf("a faithful model answer fell back: %s", out.Reason)
	}
	if out.Restyler != "model" {
		t.Fatalf("restyler = %q", out.Restyler)
	}
	if out.Image.Bounds().Size() != sprite.Bounds().Size() {
		t.Fatalf("answer is %v, sprite is %v: the square canvas was not cropped back", out.Image.Bounds().Size(), sprite.Bounds().Size())
	}
}

func TestOpenAIEditorErrorsFallBackToProcedural(t *testing.T) {
	var calls atomic.Int32
	srv := fakeImagesAPI(t, false, &calls, nil)
	defer srv.Close()
	ed := OpenAIEditor{BaseURL: srv.URL, APIKey: "k", Model: "m", Client: srv.Client()}
	_, err := ed.Edit(context.Background(), someKidSprite(t), image.NewGray(image.Rect(0, 0, 4, 4)), "p")
	if err == nil || !strings.Contains(err.Error(), "bad things") || !strings.Contains(err.Error(), "400") {
		t.Fatalf("err = %v", err)
	}
	out := Chain(context.Background(), Input{Sprite: someKidSprite(t), Style: "neon", Label: "penguin"}, Model{Editor: ed}, Procedural{})
	if out.FellBack || out.Restyler != "procedural" {
		t.Fatalf("got %s fellBack=%v (%s), want procedural", out.Restyler, out.FellBack, out.Reason)
	}
}

func TestSquareCanvasRoundTrip(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 30, 10))
	for x := 0; x < 30; x++ {
		src.SetNRGBA(x, 5, color.NRGBA{R: 255, A: 255})
	}
	sq, box := squareCanvas(src, color.NRGBA{})
	if sq.Bounds().Dx() != 30 || sq.Bounds().Dy() != 30 || box != image.Rect(0, 10, 30, 20) {
		t.Fatalf("canvas %v box %v", sq.Bounds(), box)
	}
	// Scale the canvas up 4x, as a model answer would be, and crop back.
	big := image.NewNRGBA(image.Rect(0, 0, 120, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			big.Set(x, y, sq.At(x/4, y/4))
		}
	}
	back := cropFromSquare(big, box, 30)
	if back.Bounds().Size() != src.Bounds().Size() {
		t.Fatalf("size %v", back.Bounds().Size())
	}
	for y := 0; y < 10; y++ {
		for x := 0; x < 30; x++ {
			if back.NRGBAAt(x, y) != src.NRGBAAt(x, y) {
				t.Fatalf("pixel %d,%d = %v, want %v", x, y, back.NRGBAAt(x, y), src.NRGBAAt(x, y))
			}
		}
	}
}

func TestEditorFromEnv(t *testing.T) {
	t.Setenv("DQ_RESTYLE_PROVIDER", "")
	if ed, name, err := EditorFromEnv(); ed != nil || name != "procedural" || err != nil {
		t.Fatalf("unset: %v %q %v", ed, name, err)
	}
	t.Setenv("DQ_RESTYLE_PROVIDER", "openai")
	t.Setenv("DQ_RESTYLE_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	if _, _, err := EditorFromEnv(); err == nil {
		t.Fatal("openai without a key should fail at startup")
	}
	t.Setenv("OPENAI_API_KEY", "k1")
	t.Setenv("DQ_RESTYLE_MODEL", "")
	t.Setenv("DQ_RESTYLE_BASE_URL", "http://example.invalid")
	ed, name, err := EditorFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	oe := ed.(OpenAIEditor)
	if oe.APIKey != "k1" || oe.Model != DefaultOpenAIModel || oe.BaseURL != "http://example.invalid" || name != "openai:"+DefaultOpenAIModel {
		t.Fatalf("editor %+v name %q", oe, name)
	}
	t.Setenv("DQ_RESTYLE_PROVIDER", "midjourney")
	if _, _, err := EditorFromEnv(); err == nil {
		t.Fatal("unknown provider should fail")
	}
}
