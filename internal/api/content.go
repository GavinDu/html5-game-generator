package api

// POST /v1/games with "content": a game made from the creator's own
// pictures, notes and story beats. The kit is checked and its pictures
// decoded here, so bad input is refused before a game or job exists;
// reading the pictures and designing the game run in the job.

import (
	"bytes"
	"fmt"
	"image/png"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"doodlequest/internal/creative"
	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/recipe"
)

// contentProblem reports why a content kit cannot make a game, or "".
func contentProblem(k *model.ContentKit) string {
	if len(k.Assets) == 0 {
		return "content needs at least one picture or note"
	}
	if len(k.Assets) > creative.MaxContentAssets {
		return fmt.Sprintf("content can have at most %d pictures and notes", creative.MaxContentAssets)
	}
	images := 0
	roles := map[string]int{}
	for i, a := range k.Assets {
		n := i + 1
		hasImage := a.Image != nil && strings.TrimSpace(a.Image.DataURL) != ""
		hasText := strings.TrimSpace(a.Text) != ""
		switch {
		case a.Image != nil && a.Image.URL != "" && !hasImage:
			return fmt.Sprintf("assets[%d]: send the picture as image.data_url; links are not fetched", n)
		case hasImage && hasText:
			return fmt.Sprintf("assets[%d] must be a picture or a note, not both", n)
		case !hasImage && !hasText:
			return fmt.Sprintf("assets[%d] needs a picture (image.data_url) or a note (text)", n)
		}
		if hasImage {
			images++
		}
		if utf8.RuneCountInString(a.Caption) > creative.MaxCaptionRunes {
			return fmt.Sprintf("assets[%d].caption can be at most %d characters", n, creative.MaxCaptionRunes)
		}
		if utf8.RuneCountInString(a.Text) > creative.MaxNoteRunes {
			return fmt.Sprintf("assets[%d].text can be at most %d characters", n, creative.MaxNoteRunes)
		}
		if a.Role == "place" && !hasImage {
			return fmt.Sprintf("assets[%d]: only a picture can be the place", n)
		}
		if err := media.ValidPersonCut(a.Figure); err != nil {
			return fmt.Sprintf("assets[%d].%s", n, err)
		}
		if a.At != "" && (a.At != "end" || a.Role != "friend") {
			return fmt.Sprintf("assets[%d].at can only be end, for a friend", n)
		}
		if a.Role != "" {
			if !slices.Contains(creative.ContentRoles, a.Role) {
				return fmt.Sprintf("assets[%d].role must be one of %s", n, strings.Join(creative.ContentRoles, ", "))
			}
			roles[a.Role]++
		}
	}
	if images > creative.MaxContentImages {
		return fmt.Sprintf("content can have at most %d pictures", creative.MaxContentImages)
	}
	switch {
	case roles["hero"] > 1:
		return "only one asset can be the hero"
	case roles["goodie"] > recipe.MaxGoodies:
		return fmt.Sprintf("at most %d assets can be goodies", recipe.MaxGoodies)
	case roles["hazard"] > recipe.MaxHazards:
		return fmt.Sprintf("at most %d assets can be hazards", recipe.MaxHazards)
	case roles["place"] > recipe.MaxPhotos:
		return fmt.Sprintf("at most %d pictures can be places", recipe.MaxPhotos)
	}
	if len(k.Story) > recipe.MaxStory {
		return fmt.Sprintf("story can have at most %d beats", recipe.MaxStory)
	}
	if k.StoryFrom != "" && k.StoryFrom != creative.StorySuggested {
		return "story_from can only be " + creative.StorySuggested
	}
	for i, b := range k.Story {
		if strings.TrimSpace(b) == "" {
			return fmt.Sprintf("story[%d] is empty", i+1)
		}
		if utf8.RuneCountInString(b) > recipe.MaxStoryLine {
			return fmt.Sprintf("story[%d] can be at most %d characters", i+1, recipe.MaxStoryLine)
		}
	}
	if utf8.RuneCountInString(k.Title) > creative.MaxContentTitle {
		return fmt.Sprintf("title can be at most %d characters", creative.MaxContentTitle)
	}
	if k.Mood != "" && !slices.Contains(creative.MusicMoods, k.Mood) {
		return "mood must be one of " + strings.Join(creative.MusicMoods, ", ")
	}
	// Creator words are shown in a public game (title, story line, actor
	// name), so the same word list that guards leaderboard names applies.
	texts := append([]string{k.Title}, k.Story...)
	for _, a := range k.Assets {
		texts = append(texts, a.Caption, a.Text)
	}
	for _, t := range texts {
		if blockedWords(t) {
			return "content contains words that cannot be shown in a game"
		}
	}
	return ""
}

// blockedWords reports whether text holds a word on nameBlocklist. Unlike
// a leaderboard name, a sentence is checked word by word, so "peacock"
// or "Dickens" is fine.
func blockedWords(text string) bool {
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		for _, bad := range nameBlocklist {
			if w == bad || w == bad+"s" {
				return true
			}
		}
	}
	return false
}

// decodedContent is a checked kit whose pictures are decoded and
// downscaled, ready to store on the game.
type decodedContent struct {
	input    *pipeline.ContentInput
	pictures map[string][]byte // artifact path -> JPEG, or PNG for a picture that came cut out
}

// decodeContent decodes every picture of a checked kit (bounded, as an
// ingest upload) and returns the pipeline's input. The error is the
// creator's input problem.
func decodeContent(k *model.ContentKit) (*decodedContent, error) {
	out := &decodedContent{input: &pipeline.ContentInput{Story: k.Story, StoryFrom: k.StoryFrom, Title: k.Title, Mood: k.Mood}, pictures: map[string][]byte{}}
	for i, a := range k.Assets {
		piece := pipeline.ContentPiece{Caption: a.Caption, Text: a.Text, Role: a.Role, Figure: a.Figure, At: a.At}
		if a.Image != nil && strings.TrimSpace(a.Image.DataURL) != "" {
			img, err := media.DecodeDataURL(a.Image.DataURL)
			if err != nil {
				return nil, fmt.Errorf("assets[%d]: %w", i+1, err)
			}
			piece.Source = pipeline.ContentSourceArtifact(pipeline.ContentSourceRef(i))
			if media.IsCutout(img) && a.Role != "place" {
				var buf bytes.Buffer
				if err := png.Encode(&buf, media.Downscale(img, media.CutoutMaxEdge)); err != nil {
					return nil, fmt.Errorf("assets[%d]: %w", i+1, err)
				}
				out.pictures[piece.Source] = buf.Bytes()
			} else {
				out.pictures[piece.Source] = media.EncodeJPEG(media.OnWhite(media.Downscale(img, media.SourceMaxEdge)), 85)
				if b := img.Bounds(); a.Role == "place" && max(b.Dx(), b.Dy()) > media.SourceMaxEdge {
					out.pictures[pipeline.ContentPlaceArtifact(pipeline.ContentSourceRef(i))] = media.EncodeJPEG(media.OnWhite(media.Downscale(img, media.PlaceMaxEdge)), 85)
				}
			}
		}
		out.input.Assets = append(out.input.Assets, piece)
	}
	return out, nil
}

// contentIntent is the private generation input of a kit game when the
// creator typed no idea: their title, or their first story beat.
func contentIntent(k *model.ContentKit) string {
	if t := strings.TrimSpace(k.Title); t != "" {
		return t
	}
	for _, b := range k.Story {
		if b = strings.TrimSpace(b); b != "" {
			return b
		}
	}
	return "A game made from the creator's own pictures and words"
}
