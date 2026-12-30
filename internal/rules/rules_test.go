package rules

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"os"
	"strings"
	"testing"

	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
)

// picture paints a test picture: a disc with a face on it, filling so much of
// a w by h canvas, its edges as wide as soft says.
func disc(w, h int, fill, soft float64) *image.NRGBA {
	p := image.NewNRGBA(image.Rect(0, 0, w, h))
	rx, ry := fill*float64(w)/2, fill*float64(h)/2
	step := func(d float64) float64 { return math.Max(0, math.Min(1, 0.5-d/math.Max(1, soft))) }
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := float64(x)+0.5-float64(w)/2, float64(y)+0.5-float64(h)/2
			a := step((math.Hypot(dx/rx, dy/ry) - 1) * math.Min(rx, ry) * math.Max(1, soft))
			// Stripes inside, for edges to look at.
			t := step((math.Abs(math.Mod(math.Abs(dx), rx/2)-rx/4) - rx/8))
			c := uint8(40 + 200*t)
			p.SetNRGBA(x, y, color.NRGBA{c, c, 90, uint8(255 * a)})
		}
	}
	return p
}

type game struct {
	doc   *gameir.Document
	files map[string][]byte
}

func (g *game) load(uri string) ([]byte, bool) { b, ok := g.files[uri]; return b, ok }
func (g *game) save(uri string, b []byte)      { g.files[uri] = b }

func (g *game) add(id, kind, name string, x, y, size float64, p *image.NRGBA) *gameir.Entity {
	uri := "sprites/" + name + ".png"
	if p != nil {
		g.files[uri] = media.PNG(p)
		g.doc.Assets = append(g.doc.Assets, gameir.Asset{ID: name, Kind: "image", URI: uri, MIMEType: "image/png", Source: "user_drawing", AltText: name})
	}
	s := &g.doc.Scenes[0]
	s.Entities = append(s.Entities, gameir.Entity{ID: id, Kind: kind, AssetID: name, Position: []float64{x, y}, Size: []float64{size, size}})
	return &s.Entities[len(s.Entities)-1]
}

// fair is a game that breaks no rule.
func fair(style string) *game {
	g := &game{files: map[string][]byte{}, doc: &gameir.Document{
		Scenes:   []gameir.Scene{{ID: "main", WorldSize: []float64{390, 844}}},
		Metadata: gameir.Metadata{Tags: []string{"mechanic:catch", "style:" + style}},
	}}
	g.add("hero", "player", "robot", 195, 720, 80, disc(384, 384, 0.95, 1))
	g.add("goodie-1", "pickup", "wheel", 100, 200, 55, disc(384, 384, 0.95, 1))
	g.add("hazard-1", "obstacle", "cloud", 300, 200, 66, disc(384, 384, 0.95, 1))
	return g
}

func broken(r []Finding) string {
	var ids []string
	for _, f := range r {
		if !strings.Contains(strings.Join(ids, " "), f.Rule) {
			ids = append(ids, f.Rule)
		}
	}
	return strings.Join(ids, " ")
}

// One game for each rule about pictures: it is found, and only it, and put
// right.
func TestEachRuleCatchesItsGameAndMendsIt(t *testing.T) {
	big := func(g *game, id string) *gameir.Entity {
		for i := range g.doc.Scenes[0].Entities {
			if e := &g.doc.Scenes[0].Entities[i]; e.ID == id {
				return e
			}
		}
		t.Fatalf("no %s", id)
		return nil
	}
	for _, c := range []struct {
		rule  string
		spoil func(g *game)
		kept  bool // nothing can put it right here
	}{
		{Stretched, func(g *game) { g.files["sprites/robot.png"] = media.PNG(disc(384, 256, 0.95, 1)) }, false},
		{Pixels, func(g *game) { g.files["sprites/robot.png"] = media.PNG(disc(120, 120, 0.95, 1)) }, false},
		{Soft, func(g *game) { g.files["sprites/robot.png"] = media.PNG(disc(384, 384, 0.95, 14)) }, false},
		{Fill, func(g *game) { g.files["sprites/robot.png"] = media.PNG(disc(384, 384, 0.8, 1)) }, false},
		{Proportion, func(g *game) { big(g, "goodie-1").Size = []float64{84, 84} }, false},
		{Even, func(g *game) { g.add("goodie-2", "pickup", "bolt", 200, 100, 34, disc(384, 384, 0.95, 1)) }, false},
		{Twice, func(g *game) { g.add("goodie-2", "pickup", "wheel", 200, 100, 70, nil) }, true},
		{Fits, func(g *game) { big(g, "goodie-1").Position = []float64{20, 200} }, false},
		{Cut, func(g *game) {
			p := disc(384, 384, 1.6, 1)
			for y := 0; y < 384; y++ {
				for x := 0; x < 384; x++ {
					if x < 15 || x > 369 || y < 15 {
						p.SetNRGBA(x, y, color.NRGBA{})
					}
				}
			}
			g.files["sprites/robot.png"] = media.PNG(p)
		}, false},
	} {
		t.Run(c.rule, func(t *testing.T) {
			g := fair("drawn")
			if got := broken(Look(g.doc, g.load).Findings); got != "" {
				t.Fatalf("the fair game breaks %s", got)
			}
			c.spoil(g)
			if got := broken(Look(g.doc, g.load).Findings); !strings.Contains(got, c.rule) {
				t.Fatalf("found %q", got)
			}
			out := Keep(g.doc, g.load, g.save, nil)
			if left := broken(out.Left); (left != "") != c.kept {
				t.Errorf("left %q of %v", left, out.Found)
			}
		})
	}
}

func TestThePixelLookHasSquaresOfOneSize(t *testing.T) {
	squares := func(size, world float64) []byte {
		return media.PNG(media.Squares(disc(384, 384, 0.95, 1), int(math.Round(size*384/world))))
	}
	g := fair("pixel")
	g.files["sprites/robot.png"], g.files["sprites/wheel.png"], g.files["sprites/cloud.png"] = squares(1.5, 80), squares(1.5, 55), squares(1.5, 66)
	if got := Look(g.doc, g.load).Findings; len(got) > 0 {
		t.Fatalf("one size: %v", got)
	}
	g.files["sprites/wheel.png"] = squares(3.5, 55)
	g.files["sprites/robot.png"] = media.PNG(disc(384, 384, 0.95, 1)) // no squares at all
	if got := broken(Look(g.doc, g.load).Findings); got != Squares {
		t.Fatalf("two sizes: %q", got)
	}
	if out := Keep(g.doc, g.load, g.save, nil); len(out.Left) > 0 {
		t.Errorf("left: %v", out.Left)
	}
}

// Evening out changes how large things are drawn, never what they touch.
func TestKeepNeverChangesPlay(t *testing.T) {
	g := fair("drawn")
	g.files["sprites/robot.png"] = media.PNG(disc(200, 384, 0.7, 1))
	g.files["sprites/wheel.png"] = media.PNG(disc(384, 90, 0.7, 1))
	before := [][]float64{}
	for _, e := range g.doc.Scenes[0].Entities {
		before = append(before, append(append([]float64{}, e.Size...), e.Position...))
	}
	if out := Keep(g.doc, g.load, g.save, nil); len(out.Found) == 0 || len(out.Left) > 0 {
		t.Fatalf("%v", out)
	}
	for i, e := range g.doc.Scenes[0].Entities {
		for j, v := range append(append([]float64{}, e.Size...), e.Position...) {
			if v != before[i][j] {
				t.Errorf("%s moved or changed size: %v", e.ID, e)
			}
		}
	}
	if err := gameir.Validate(g.doc); err != nil && strings.Contains(err.Error(), "scale") {
		t.Error(err)
	}
}

// Too many pixels are taken from the places behind play.
func TestAHeavyGameIsMadeLighter(t *testing.T) {
	g := fair("drawn")
	for i, name := range []string{"one", "two", "three"} {
		p := image.NewNRGBA(image.Rect(0, 0, 2340, 5064))
		for j := range p.Pix {
			p.Pix[j] = 255
		}
		e := g.add(name, "decoration", name, 195, 422+844*float64(i), 390, p)
		e.Size = []float64{390, 844}
	}
	if out := Keep(g.doc, g.load, g.save, nil); broken(out.Found) != Weight || len(out.Left) > 0 {
		t.Errorf("%v", out)
	}
}

// Names a list knows settle by themselves; a model is asked for the rest, once
// and only when there is one, and its answer stays within the rules.
func TestAModelIsAskedLast(t *testing.T) {
	for name, want := range map[string]int{"a red berry": -1, "Strawberries": -1, "castle": 1, "cat": 0, "car key": -1} {
		if got, _ := LifeSize(name); got != want {
			t.Errorf("%s is %d", name, got)
		}
	}
	g := fair("drawn")
	g.add("goodie-2", "pickup", "zeppelin", 200, 100, 55, disc(384, 384, 0.95, 1))
	g.add("goodie-3", "pickup", "berry", 250, 100, 55, disc(384, 384, 0.95, 1))
	asked := 0
	out := Keep(g.doc, g.load, g.save, func(names []string) map[string]int {
		asked++
		if s := strings.Join(names, ","); !strings.Contains(s, "zeppelin") || strings.Contains(s, "berry") {
			t.Errorf("asked about %s", s)
		}
		return map[string]int{"zeppelin": 40}
	})
	if asked != 1 || out.Asked == 0 || len(out.Left) > 0 {
		t.Errorf("asked %d times about %d, left %v", asked, out.Asked, out.Left)
	}
	looks := map[string]float64{}
	for _, s := range Look(g.doc, g.load).Shown {
		looks[s.Asset] = s.Looks
	}
	if !(looks["zeppelin"] > looks["wheel"] && looks["wheel"] > looks["berry"]) || looks["zeppelin"] > EvenLimit*looks["berry"] {
		t.Errorf("sizes %v", looks)
	}
}

// The book is the documentation: docs/GAME_RULES.md lists every rule in it.
func TestTheBookIsWrittenDown(t *testing.T) {
	doc, err := os.ReadFile("../../docs/GAME_RULES.md")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, r := range Book {
		if seen[r.ID] || r.Says == "" || r.Fix == "" {
			t.Errorf("%s is incomplete or there twice", r.ID)
		}
		seen[r.ID] = true
		if row := []byte("| `" + r.ID + "` | " + r.Says + " | " + r.Fix + " |"); !bytes.Contains(doc, row) {
			t.Errorf("docs/GAME_RULES.md lacks\n%s", row)
		}
	}
}
