package rules

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"sort"
	"strings"

	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
	"doodlequest/internal/recipe"
	"doodlequest/internal/validator"
)

// Saver stores the bytes of a picture that was put right.
type Saver func(uri string, data []byte)

// Outcome is what the rules did for one game.
type Outcome struct {
	// Found is what broke a rule as the game came, Left what still does.
	Found []Finding `json:"found,omitempty"`
	Left  []Finding `json:"left,omitempty"`
	// Asked is how many names went to a language model.
	Asked int `json:"asked,omitempty"`
}

// String is the outcome in one line for a log: "size.fill 2, picture.cut 1
// found; none left".
func (o *Outcome) String() string {
	count := func(list []Finding) string {
		n := map[string]int{}
		var ids []string
		for _, f := range list {
			if n[f.Rule]++; n[f.Rule] == 1 {
				ids = append(ids, f.Rule)
			}
		}
		sort.Strings(ids)
		for i, id := range ids {
			ids[i] = fmt.Sprintf("%s %d", id, n[id])
		}
		if len(ids) == 0 {
			return "none"
		}
		return strings.Join(ids, ", ")
	}
	return count(o.Found) + " found; " + count(o.Left) + " left"
}

// Keep holds a finished game to every rule about its pictures: it evens out
// their sizes, puts right what else it finds and looks again. It changes how
// large things are drawn and the pictures themselves, never what they touch,
// so a game plays the same after it. judge may be nil.
func Keep(doc *gameir.Document, load Loader, save Saver, judge Judge) *Outcome {
	k := &keeper{doc: doc, load: load, save: save, seen: cache{}}
	out := &Outcome{}
	if judge != nil {
		if names := k.unknown(); len(names) > 0 {
			out.Asked, k.told = len(names), judge(names)
		}
	}
	first := k.look()
	out.Found = first.Findings
	if k.mendPictures(first) {
		first = k.look()
	}
	k.even(first)
	last := k.look()
	for try := 0; try < 3 && len(last.Findings) > 0; try++ {
		if !k.mendPictures(last) && !k.mendSizes(last) {
			break
		}
		last = k.look()
	}
	out.Left = last.Findings
	return out
}

type keeper struct {
	doc  *gameir.Document
	load Loader
	save Saver
	seen cache
	told map[string]int
}

func (k *keeper) look() *Report { return look(k.doc, k.load, k.seen, k.told) }

// unknown is every thing in play that LifeSize has no size for.
func (k *keeper) unknown() []string {
	var out []string
	had := map[string]bool{}
	names := map[string]string{}
	for _, a := range k.doc.Assets {
		names[a.ID] = a.AltText
	}
	for _, scene := range k.doc.Scenes {
		for _, e := range scene.Entities {
			switch name := names[e.AssetID]; roleOf(e) {
			case "goodie", "hazard", "scenery":
				if _, known := LifeSize(name); !known && name != "" && !had[name] {
					had[name] = true
					out = append(out, name)
				}
			}
		}
	}
	return out
}

// mendPictures puts right what is wrong with the pictures themselves. It
// reports whether any changed.
func (k *keeper) mendPictures(r *Report) bool {
	assets := map[string]gameir.Asset{}
	for _, a := range k.doc.Assets {
		assets[a.ID] = a
	}
	largest := map[string]Shown{}
	for _, s := range r.Shown {
		if s.W > largest[s.Asset].W {
			largest[s.Asset] = s
		}
	}
	changed := false
	done := map[string]bool{}
	for _, f := range r.Findings {
		if f.Rule == Weight && !done[Weight] {
			done[Weight] = true
			changed = k.lighten(r) || changed
			continue
		}
		a, s := assets[f.Asset], largest[f.Asset]
		if f.Asset == "" || done[f.Asset+f.Rule] {
			continue
		}
		done[f.Asset+f.Rule] = true
		place := s.Role == "place"
		if s.Role == "picture" {
			continue // a sign or a rainbow has the shape it is meant to have
		}
		var fix func(p *image.NRGBA) *image.NRGBA
		switch {
		case f.Rule == Stretched && !place:
			fix = media.Square
		case f.Rule == Fill:
			fix = media.Trim
		case f.Rule == Cut:
			fix = media.Badge
		case f.Rule == Pixels && !place:
			fix = func(p *image.NRGBA) *image.NRGBA { return media.ForScreen(p, math.Max(s.W, s.H)) }
		case f.Rule == Soft:
			fix = func(p *image.NRGBA) *image.NRGBA {
				return media.Painted(p, max(2, min(11, int(math.Round(s.Edge*0.8*float64(p.Bounds().Dx())/(s.W*ScreenDensity))))))
			}
		case f.Rule == Squares && !place:
			fix = func(p *image.NRGBA) *image.NRGBA {
				return media.Squares(p, int(math.Round(SquareSize*float64(p.Bounds().Dx())/s.W)))
			}
		default:
			continue
		}
		data, ok := k.load(a.URI)
		if !ok {
			continue
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			continue
		}
		p := fix(media.Pixels(img))
		if a.MIMEType == "image/jpeg" {
			data = media.EncodeJPEG(p, 82)
		} else {
			data = media.PNG(p)
		}
		k.save(a.URI, data)
		delete(k.seen, a.URI)
		changed = true
	}
	return changed
}

// lighten gives the places fewer pixels, for a game with too many: they are
// most of them, and behind play they are missed least.
func (k *keeper) lighten(r *Report) bool {
	over := math.Sqrt(float64(r.AllPixels) / MaxPixels)
	changed := false
	done := map[string]bool{}
	for _, s := range r.Shown {
		if s.Role != "place" || done[s.Asset] {
			continue
		}
		done[s.Asset] = true
		for _, a := range k.doc.Assets {
			data, ok := []byte(nil), false
			if a.ID == s.Asset {
				data, ok = k.load(a.URI)
			}
			if !ok {
				continue
			}
			img, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				continue
			}
			p := media.Pixels(img)
			b := p.Bounds()
			p = media.Shrink(p, int(float64(max(b.Dx(), b.Dy()))/(over*1.05)))
			if a.MIMEType == "image/jpeg" {
				data = media.EncodeJPEG(p, 82)
			} else {
				data = media.PNG(p)
			}
			k.save(a.URI, data)
			delete(k.seen, a.URI)
			changed = true
		}
	}
	return changed
}

// How large a picture is meant to look in its place: a full drawing covers
// about this much of the square it is given.
const usual = 0.8

// Limits of evening out: how much smaller or larger a picture may be drawn
// than its place, and how far its longer side may reach out of it.
const (
	leastDrawn, mostDrawn = 0.8, 1.35
	reach                 = 1.25
	// fallingWidth keeps the hero of a falling game as far from the sides as
	// it was, so no way past trouble closes or opens.
	fallingWidth, heroWidth = 84.0, 100.0
)

// even draws slim pictures larger and full ones smaller, so that things of
// one kind look one size, large things a little larger than small ones, and
// all of them keep their share of the hero.
func (k *keeper) even(r *Report) {
	if len(k.doc.Scenes) == 0 {
		return
	}
	factor := map[string]float64{} // by asset and role
	var hero float64
	for i := range r.Shown {
		s := &r.Shown[i]
		if s.Role != "hero" || s.Looks == 0 {
			continue
		}
		most := heroWidth
		if r.falling() {
			most = fallingWidth
		}
		grow := s.fitted(usual * s.box())
		// The one the player follows is never made smaller.
		grow = math.Max(1, math.Min(grow, most/s.SeenW))
		if s.grown > 1 {
			// It changes size as it plays, so its own size is part of play.
			grow = math.Min(grow, 1.15)
		}
		factor[s.Asset+"/hero"] = grow
		hero = s.Looks * grow
	}
	// What is usual for each role in this game: nothing is far from it.
	common := map[string]float64{}
	for _, role := range []string{"goodie", "hazard"} {
		var boxes []float64
		for i := range r.Shown {
			if s := &r.Shown[i]; s.Role == role {
				boxes = append(boxes, usual*s.box())
			}
		}
		if n := len(boxes); n > 0 {
			sort.Float64s(boxes)
			common[role] = boxes[n/2]
		}
	}
	for i := range r.Shown {
		s := &r.Shown[i]
		key := s.Asset + "/" + s.Role
		share, ok := shareOf(r.Mechanic, s.Role)
		if !ok || s.Looks == 0 || factor[key] != 0 {
			continue
		}
		if s.Role == "prize" {
			// Its halo is the same whatever is on it.
			factor[key] = math.Min(1, share.Max*hero*0.97/s.Looks)
			continue
		}
		want := usual * s.box() * (1 + 0.1*float64(s.life))
		if mid := common[s.Role]; mid > 0 {
			const near = 1.22 // twice that way is still within EvenLimit
			want = math.Min(math.Max(want, mid/near), mid*near)
		}
		if hero > 0 {
			// A little inside the limits, so that rounding stays inside too.
			want = math.Min(math.Max(want, share.Min*hero*1.03), share.Max*hero*0.97)
		}
		factor[key] = s.fitted(want)
	}
	for i := range k.doc.Scenes[0].Entities {
		e := &k.doc.Scenes[0].Entities[i]
		role := roleOf(*e)
		if f := factor[e.AssetID+"/"+role]; f != 0 {
			scale(e, f)
		}
		if role != "hero" {
			continue
		}
		for _, s := range r.Shown {
			if s.Entity == e.ID && s.W > 0 {
				// How much of its picture's width there is to see: the player
				// keeps that much of the hero off the sides.
				props := map[string]any{"artWidth": math.Round(s.SeenW/s.W*s.grown*100) / 100}
				for name, v := range e.Properties {
					props[name] = v
				}
				e.Properties = props
			}
		}
	}
}

// falling games have a hero that slides along the bottom.
func (r *Report) falling() bool {
	return r.Mechanic == "catch" || r.Mechanic == "dodge" || r.Mechanic == "survive"
}

// box is the longer side of a picture as the game begins, margins included.
func (s *Shown) box() float64 { return math.Max(s.W, s.H) / s.grown }

// fitted is how much larger or smaller to draw a picture for it to look so
// large, within what its place allows.
func (s *Shown) fitted(want float64) float64 {
	f := math.Min(mostDrawn, math.Max(leastDrawn, want/s.Looks))
	return math.Min(f, math.Max(leastDrawn, reach*s.box()/math.Max(s.SeenW, s.SeenH)))
}

func scale(e *gameir.Entity, f float64) {
	render := gameir.Render{}
	if e.Render != nil {
		render = *e.Render
	}
	x, y := 1.0, 1.0
	if len(render.Scale) == 2 {
		x, y = render.Scale[0], render.Scale[1]
	}
	render.Scale = []float64{math.Round(x*f*1000) / 1000, math.Round(y*f*1000) / 1000}
	e.Render = &render
}

// mendSizes draws smaller what sticks out or hides its neighbor.
func (k *keeper) mendSizes(r *Report) bool {
	changed := false
	for _, f := range r.Findings {
		if f.Rule != Apart && f.Rule != Fits || f.Asset == "" {
			continue
		}
		role := ""
		for i := range k.doc.Scenes[0].Entities {
			if e := k.doc.Scenes[0].Entities[i]; e.ID == f.Entity {
				role = roleOf(e)
			}
		}
		for i := range k.doc.Scenes[0].Entities {
			if e := &k.doc.Scenes[0].Entities[i]; e.AssetID == f.Asset && roleOf(*e) == role {
				scale(e, 0.92)
				changed = true
			}
		}
	}
	return changed
}

// Played checks the level a recipe plays, for the ways to play that have one
// drawn for them.
func Played(r *recipe.Recipe) []Finding {
	if r == nil || len(r.Acts) == 0 {
		return nil
	}
	var out []Finding
	t := recipe.TryLevel(r)
	if !t.Winnable {
		out = append(out, Finding{Rule: Winnable, Why: "a good player never gets there"})
	}
	if t.IdleWins {
		out = append(out, Finding{Rule: Idle, Why: "somebody who never touches the screen wins"})
	}
	return out
}

// Fair checks that a game's length, lives, speed and milestones fit.
func Fair(doc *gameir.Document) []Finding {
	var out []Finding
	for _, why := range validator.ExperienceProblems(doc) {
		out = append(out, Finding{Rule: Balance, Why: why})
	}
	return out
}
