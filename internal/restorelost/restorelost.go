// Package restorelost rebuilds a posted game from the answers a phone kept,
// for the two games the publish of December 29, 2026 removed. The answers hold the game's record, its design and the creator's
// pictures, but not the sprites cut from them. Those are made again with the
// code that made them the first time, which is why this lives on a branch of
// that version and is never merged. A game is only given back when the
// rebuilt Game IR, recipe and asset list equal the kept ones exactly.
package restorelost

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"reflect"
	"strings"
	"time"

	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
)

// Kept is what the phone kept of one game.
type Kept struct {
	// Owner is the author's own answer of GET /v1/games/{id}, Job the one of
	// GET /v1/jobs/{id}, and Feed the whole answer of GET /v1/feed.
	Owner, Job, Feed []byte
	// Pictures are the comic's originals by name (asset_1).
	Pictures map[string][]byte
}

// Report says what was checked, without the game's words.
type Report struct {
	GameID       string   `json:"game_id"`
	Author       string   `json:"author_id"`
	Visibility   string   `json:"visibility"`
	ComicPanels  int      `json:"comic_panels"`
	Sprites      int      `json:"sprites"`
	FromPictures int      `json:"sprites_cut_from_pictures"`
	Files        int      `json:"files"`
	Problems     []string `json:"problems"`
}

type card struct {
	GameID string `json:"game_id"`
	Comic  *struct {
		Source string `json:"source"`
		Why    string `json:"why"`
		Panels []struct {
			ImageURL string `json:"image_url"`
			Text     string `json:"text"`
			From     string `json:"from"`
			Speech   bool   `json:"speech"`
			Kind     string `json:"kind"`
		} `json:"panels"`
	} `json:"comic"`
}

// Rebuild puts the game into st.
func Rebuild(st *store.MemoryStore, kept Kept) (*Report, error) {
	var owner model.Game
	var job model.Job
	var feed struct {
		Cards []card       `json:"cards"`
		Games []model.Game `json:"games"`
	}
	for name, part := range map[string]struct {
		raw  []byte
		into any
	}{"game": {kept.Owner, &owner}, "job": {kept.Job, &job}, "feed": {kept.Feed, &feed}} {
		if err := json.Unmarshal(part.raw, part.into); err != nil {
			return nil, fmt.Errorf("read the kept %s: %w", name, err)
		}
	}
	if owner.ID == "" || job.GameID != owner.ID || job.ID != owner.JobID || job.DesignDoc == nil || owner.GameIR == nil {
		return nil, fmt.Errorf("the kept game and job do not belong together or are not whole")
	}
	rep := &Report{GameID: owner.ID, Author: owner.OwnerID}
	problem := func(format string, args ...any) { rep.Problems = append(rep.Problems, fmt.Sprintf(format, args...)) }

	for _, e := range job.DesignDoc.Elements {
		if strings.HasPrefix(e.SourceRef, "asset_") && e.Box != nil {
			if _, ok := kept.Pictures[e.SourceRef]; !ok {
				problem("picture %s, which the game shows, was not kept", e.SourceRef)
			}
		}
	}

	// Make the game again from its design.
	making := owner
	making.GameIR, making.Manifest, making.Recipe, making.Preview = nil, nil, nil, nil
	making.Status, making.Visibility = model.GameGenerating, model.VisibilityPrivate
	st.CreateGame(&making)
	for name, data := range kept.Pictures {
		st.PutArtifact(owner.ID, pipeline.ContentSourceArtifact(name), data, http.DetectContentType(data))
	}
	waiting := job
	waiting.Status = model.JobAwaitingConfirm
	waiting.Stages = append([]model.StageRecord(nil), job.Stages...)
	for i := range waiting.Stages {
		if waiting.Stages[i].Name != model.StageSpec {
			waiting.Stages[i] = model.StageRecord{Name: waiting.Stages[i].Name, Status: model.StagePending}
		}
	}
	st.CreateJob(&waiting)
	if _, err := pipeline.NewRunner(st).Confirm(owner.ID, nil); err != nil {
		return nil, err
	}
	for deadline := time.Now().Add(2 * time.Minute); ; time.Sleep(50 * time.Millisecond) {
		j, _ := st.GetJob(job.ID)
		if j.Status == model.JobDone {
			break
		}
		if j.Status == model.JobFailed || time.Now().After(deadline) {
			return nil, fmt.Errorf("making the game again ended as %s: %s", j.Status, j.Error)
		}
	}
	made, _ := st.GetGame(owner.ID)
	if !same(made.GameIR, owner.GameIR) {
		problem("the rebuilt Game IR differs from the kept one")
	}
	if !same(made.Recipe, owner.Recipe) {
		problem("the rebuilt recipe differs from the kept one")
	}
	if owner.Manifest == nil || !same(made.Manifest.Assets, owner.Manifest.Assets) {
		problem("the rebuilt pictures come from elsewhere than the kept ones")
	}
	for _, s := range made.Manifest.Assets.Sprites {
		rep.Sprites++
		if s.Source == "user_drawing" {
			rep.FromPictures++
		}
	}
	for _, a := range owner.GameIR.Assets {
		if data, _, ok := st.GetArtifact(owner.ID, a.URI); !ok || len(data) == 0 {
			problem("asset %s has no file", a.ID)
		} else {
			rep.Files++
		}
	}

	// Give it back as it was posted.
	game := owner
	posted := false
	for _, g := range feed.Games {
		if g.ID != owner.ID {
			continue
		}
		posted = g.Visibility == model.VisibilityPublic && g.PublishedAt != nil
		if g.OwnerID != owner.OwnerID {
			problem("the feed names another author")
		}
		if !same(g.GameIR, owner.GameIR) {
			problem("the posted game differs from the author's copy")
		}
		game.Visibility, game.GroupIDs = g.Visibility, g.GroupIDs
		game.Caption, game.Idea, game.Topics = g.Caption, g.Idea, g.Topics
		game.PublishedAt, game.PublishedVersion = g.PublishedAt, g.PublishedVersion
		game.RemixParentID, game.RemixAllowed = g.RemixParentID, g.RemixAllowed
		game.ModerationStatus, game.UpdatedAt = g.ModerationStatus, g.UpdatedAt
		game.Manifest = g.Manifest
	}
	if !posted {
		problem("the feed does not show it as posted")
	}
	// The server draws a missing cover when it starts.
	game.Preview = nil
	for _, c := range feed.Cards {
		if c.GameID != owner.ID || c.Comic == nil || c.Comic.Source != "author" || game.PublishedAt == nil {
			continue
		}
		made := &model.Comic{Revision: 1, Status: "approved", Why: c.Comic.Why, UpdatedAt: *game.PublishedAt}
		for _, p := range c.Comic.Panels {
			panel := model.ComicPanel{Text: p.Text, From: p.From, Speech: p.Speech}
			switch p.Kind {
			case "photo":
				if path.Base(path.Dir(p.ImageURL)) != "1" {
					problem("the comic is not at revision 1")
				}
				panel.Picture = path.Base(p.ImageURL)
				if _, ok := kept.Pictures[panel.Picture]; !ok {
					problem("comic picture %s was not kept", panel.Picture)
				}
			case "words":
			default:
				problem("a comic panel of kind %s can't be read back", p.Kind)
			}
			made.Panels = append(made.Panels, panel)
		}
		game.Comic = made
		rep.ComicPanels = len(made.Panels)
	}
	if game.Comic == nil {
		problem("the author's comic was not kept")
	}
	rep.Visibility = string(game.Visibility)
	st.UpdateGame(&game)
	st.UpdateJob(&job)
	return rep, nil
}

func same(a, b any) bool {
	var x, y any
	ra, errA := json.Marshal(a)
	rb, errB := json.Marshal(b)
	return errA == nil && errB == nil && json.Unmarshal(ra, &x) == nil && json.Unmarshal(rb, &y) == nil && reflect.DeepEqual(x, y)
}
