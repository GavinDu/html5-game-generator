package pipeline

// Games made from a creator's own content (model.ContentKit). The API
// stores each picture privately on the game before the job starts; SPEC
// first finds what is in every picture, then extracts the gist the game
// must keep, then designs a game that keeps it and fills the rest.

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"regexp"
	"strconv"
	"strings"

	"doodlequest/internal/creative"
	"doodlequest/internal/media"
	"doodlequest/internal/model"
)

// ContentInput is a ContentKit after the API has stored its pictures.
type ContentInput struct {
	Assets []ContentPiece
	Story  []string
	// StoryFrom is suggested for a story a client made by rule.
	StoryFrom string
	Title     string
	Mood      string
}

// ContentPiece is one asset of a kit. Source is the private artifact
// holding a picture's downscaled copy ("" for a note).
type ContentPiece struct {
	Caption string
	Text    string
	Role    string
	Source  string
	// At is end for a friend who waits in the last place.
	At string
	// Figure is how much of a cut-off person shows (media.PersonCuts).
	Figure string
}

var contentRefPattern = regexp.MustCompile(`^asset_[1-9][0-9]?$`)

// ContentSourceRef is the element SourceRef of a kit's i-th asset (0-based).
func ContentSourceRef(i int) string { return "asset_" + strconv.Itoa(i+1) }

// ContentSourceArtifact is where the API keeps a kit picture. Like the
// single source drawing, it is never declared in Game IR, so delivery
// endpoints cannot serve it.
func ContentSourceArtifact(ref string) string { return "source/" + ref + ".jpg" }

// ContentPlaceArtifact is where the API keeps the larger copy of a kit picture
// of a place, for the scene made from it. It is as private as the picture.
func ContentPlaceArtifact(ref string) string { return "source/" + ref + ".place.jpg" }

// ContentWholeArtifact is where ART keeps a kit picture whose subject the
// photo cut off, with the missing part finished. It is as private as the
// picture itself, and a comic shows it in the picture's place.
func ContentWholeArtifact(ref string) string { return "source/" + ref + ".whole.png" }

// sourceArtifactFor is the picture an element is cut from: its kit
// picture when its SourceRef names one, otherwise the source drawing.
func sourceArtifactFor(ref string) string {
	if contentRefPattern.MatchString(ref) {
		return ContentSourceArtifact(ref)
	}
	return SourceArtifact
}

// toRead is a stored picture at the size pictures are read at. One that is
// small enough, came cut out or can't be read stays as it is.
func toRead(raw []byte) []byte {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || format != "jpeg" || max(cfg.Width, cfg.Height) <= media.ReadMaxEdge {
		return raw
	}
	img, err := media.DecodeBounded(raw)
	if err != nil {
		return raw
	}
	return media.EncodeJPEG(media.Downscale(img, media.ReadMaxEdge), 85)
}

// analyzeContent reads every picture of a kit with the analyzer (the
// caption is passed as a hint), then extracts the gist and lays out the
// elements SPEC and ART use. A picture the analyzer finds nothing in
// still counts: the whole picture becomes its subject.
func (r *Runner) analyzeContent(gameID string, in *ContentInput, intent string, record func(*model.LLMUsage)) ([]model.Element, *model.Gist, error) {
	assets := make([]creative.AnalysedAsset, len(in.Assets))
	for i, p := range in.Assets {
		a := creative.AnalysedAsset{Caption: p.Caption, Text: p.Text, Role: p.Role, Picture: p.Source != ""}
		if a.Picture && p.Role == "place" {
			// The whole picture is the scene; there is nobody to look for.
			label := strings.ToLower(strings.TrimSpace(p.Caption))
			if label == "" {
				label = creative.UnnamedPlace
			}
			whole := [4]float64{0, 0, 1, 1}
			a.Elements = []model.Element{{Label: clipRunes(label, 40), Kind: "background", Box: &whole, SourceRef: ContentSourceRef(i),
				Description: "a place in the creator's picture"}}
		} else if a.Picture {
			raw, _, ok := r.store.GetArtifact(gameID, p.Source)
			if !ok {
				return nil, nil, fmt.Errorf("picture %d is missing", i+1)
			}
			var hints []string
			if c := strings.TrimSpace(p.Caption); c != "" {
				hints = []string{c}
			}
			raw = toRead(raw)
			ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
			an, usage, err := r.analyzer.Analyze(ctx, raw, hints)
			cancel()
			record(usage)
			if err != nil {
				return nil, nil, fmt.Errorf("could not read picture %d: %w", i+1, err)
			}
			ref := ContentSourceRef(i)
			for _, e := range an.Elements {
				e.SourceRef = ref
				e.Figure = p.Figure
				a.Elements = append(a.Elements, e)
			}
			if len(a.Elements) == 0 {
				whole := [4]float64{0, 0, 1, 1}
				label := strings.ToLower(strings.TrimSpace(p.Caption))
				if label == "" {
					label = fmt.Sprintf("picture %d", i+1)
				}
				a.Elements = []model.Element{{Label: clipRunes(label, 40), Kind: "character", Box: &whole, SourceRef: ref, Figure: p.Figure,
					Description: "the whole picture the creator gave"}}
			}
		}
		assets[i] = a
	}
	gist := creative.ExtractGist(assets, in.Story, in.Title, in.Mood, intent)
	gist.StoryFrom = in.StoryFrom
	for i, s := range gist.Subjects {
		gist.Subjects[i].Last = s.Picture && in.Assets[s.Asset].At == "end"
	}
	elements, subjectOf := creative.ContentElements(assets, creative.WordSubjects(gist))
	creative.BindGist(gist, elements, subjectOf)
	// A subject the creator named is labelled with their name, so every
	// specifier sees what the creator calls it.
	for _, s := range gist.Subjects {
		if s.NameFrom != "creator" {
			continue
		}
		for i := range elements {
			if elements[i].ID == s.ElementID {
				elements[i].Label = s.Name
			}
		}
	}
	return elements, gist, nil
}
