package restyle

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"
)

// OpenAIEditor is an ImageEditor backed by an OpenAI-compatible
// images/edits endpoint (gpt-image-1 by default). It sends the sprite and
// its outline-and-strokes control map as two input images with the style
// prompt and asks for a transparent PNG. Sprites are placed on a square
// canvas so the model never stretches them, and the answer is cropped
// back to the sprite's own box. Model then locks the answer to the
// creator's silhouette and the guard measures it like any other restyle.
type OpenAIEditor struct {
	BaseURL string // e.g. https://api.openai.com
	APIKey  string
	Model   string
	// Quality is the model's quality tier ("low", "medium", "high");
	// empty leaves the provider default.
	Quality string
	Client  *http.Client
}

// Default settings for EditorFromEnv.
const (
	DefaultOpenAIBaseURL = "https://api.openai.com"
	DefaultOpenAIModel   = "gpt-image-1"
	// DefaultEditTimeout bounds one sprite's model call; on timeout the
	// procedural restyle is used.
	DefaultEditTimeout = 90 * time.Second
	editSize           = 1024
)

// EditorFromEnv builds the model editor named by DQ_RESTYLE_PROVIDER.
// Unset means no model: styles are drawn procedurally. "openai" needs an
// API key in DQ_RESTYLE_API_KEY (or OPENAI_API_KEY); DQ_RESTYLE_MODEL,
// DQ_RESTYLE_BASE_URL and DQ_RESTYLE_QUALITY override the defaults.
func EditorFromEnv() (ImageEditor, string, error) {
	switch p := strings.ToLower(strings.TrimSpace(os.Getenv("DQ_RESTYLE_PROVIDER"))); p {
	case "", "none", "procedural":
		return nil, "procedural", nil
	case "openai":
	default:
		return nil, "", fmt.Errorf("DQ_RESTYLE_PROVIDER %q is not supported (use openai, or leave unset)", p)
	}
	key := strings.TrimSpace(os.Getenv("DQ_RESTYLE_API_KEY"))
	if key == "" {
		key = strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
	}
	if key == "" {
		return nil, "", fmt.Errorf("DQ_RESTYLE_PROVIDER=openai needs DQ_RESTYLE_API_KEY or OPENAI_API_KEY")
	}
	e := OpenAIEditor{
		BaseURL: firstNonEmpty(os.Getenv("DQ_RESTYLE_BASE_URL"), DefaultOpenAIBaseURL),
		APIKey:  key,
		Model:   firstNonEmpty(os.Getenv("DQ_RESTYLE_MODEL"), DefaultOpenAIModel),
		Quality: strings.TrimSpace(os.Getenv("DQ_RESTYLE_QUALITY")),
	}
	return e, "openai:" + e.Model, nil
}

func firstNonEmpty(v, def string) string {
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	return def
}

// Edit implements ImageEditor.
func (e OpenAIEditor) Edit(ctx context.Context, sprite, control image.Image, prompt string) (image.Image, error) {
	sq, box := squareCanvas(sprite, color.NRGBA{})
	ctlSq, _ := squareCanvas(control, color.NRGBA{A: 255})

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fields := map[string]string{
		"model":         e.Model,
		"prompt":        prompt + " The second image is a map of the outline and strokes to keep.",
		"background":    "transparent",
		"output_format": "png",
		"size":          fmt.Sprintf("%dx%d", editSize, editSize),
		"n":             "1",
	}
	if e.Quality != "" {
		fields["quality"] = e.Quality
	}
	for _, k := range []string{"model", "prompt", "background", "output_format", "size", "n", "quality"} {
		if v, ok := fields[k]; ok {
			if err := mw.WriteField(k, v); err != nil {
				return nil, err
			}
		}
	}
	for i, img := range []image.Image{sq, ctlSq} {
		part, err := mw.CreateFormFile("image[]", fmt.Sprintf("input-%d.png", i))
		if err != nil {
			return nil, err
		}
		if err := png.Encode(part, img); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(e.BaseURL, "/")+"/v1/images/edits", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+e.APIKey)
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	var out struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
		} `json:"data"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("image edit: HTTP %d, unreadable answer", resp.StatusCode)
	}
	if resp.StatusCode/100 != 2 || out.Error != nil {
		msg := ""
		if out.Error != nil {
			msg = out.Error.Message
		}
		return nil, fmt.Errorf("image edit: HTTP %d: %s", resp.StatusCode, msg)
	}
	if len(out.Data) == 0 || out.Data[0].B64JSON == "" {
		return nil, fmt.Errorf("image edit: no image in answer")
	}
	pngBytes, err := base64.StdEncoding.DecodeString(out.Data[0].B64JSON)
	if err != nil {
		return nil, fmt.Errorf("image edit: %w", err)
	}
	edited, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, fmt.Errorf("image edit: %w", err)
	}
	return cropFromSquare(edited, box, sq.Bounds().Dx()), nil
}

// squareCanvas centres img on a square canvas of its larger side, filled
// with bg, and returns where the image sits.
func squareCanvas(img image.Image, bg color.NRGBA) (*image.NRGBA, image.Rectangle) {
	b := img.Bounds()
	side := b.Dx()
	if b.Dy() > side {
		side = b.Dy()
	}
	out := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.Draw(out, out.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	off := image.Pt((side-b.Dx())/2, (side-b.Dy())/2)
	box := image.Rectangle{Min: off, Max: off.Add(b.Size())}
	draw.Draw(out, box, img, b.Min, draw.Src)
	return out, box
}

// cropFromSquare takes the region of an answer (of any size) that matches
// box on a side x side canvas, resampled back to box's size.
func cropFromSquare(answer image.Image, box image.Rectangle, side int) *image.NRGBA {
	ab := answer.Bounds()
	sx := float64(ab.Dx()) / float64(side)
	sy := float64(ab.Dy()) / float64(side)
	out := image.NewNRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
	for y := 0; y < box.Dy(); y++ {
		for x := 0; x < box.Dx(); x++ {
			ax := ab.Min.X + int((float64(box.Min.X+x)+0.5)*sx)
			ay := ab.Min.Y + int((float64(box.Min.Y+y)+0.5)*sy)
			if ax >= ab.Max.X {
				ax = ab.Max.X - 1
			}
			if ay >= ab.Max.Y {
				ay = ab.Max.Y - 1
			}
			out.Set(x, y, answer.At(ax, ay))
		}
	}
	return out
}
