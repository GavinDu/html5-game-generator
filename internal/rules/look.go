package rules

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	_ "image/jpeg" // places from photos
	_ "image/png"
	"math"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
)

// Loader returns the stored bytes of an asset by its URI.
type Loader func(uri string) ([]byte, bool)

// Finding is one broken rule.
type Finding struct {
	Rule   string `json:"rule"`
	Entity string `json:"entity,omitempty"`
	Asset  string `json:"asset,omitempty"`
	Why    string `json:"why"`
}

func (f Finding) String() string {
	return strings.TrimSpace(f.Rule + " " + f.Entity + ": " + f.Why)
}

// Shown is one picture as a player sees it. Sizes are in the game's own
// pixels.
type Shown struct {
	Entity string `json:"entity"`
	Asset  string `json:"asset"`
	Role   string `json:"role"`
	// W and H are how large it is drawn at its largest, SeenW and SeenH the
	// part of that which is not see-through as the game begins.
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	SeenW float64 `json:"seen_w"`
	SeenH float64 `json:"seen_h"`
	// Looks is the size it looks: the width of a disc with as much in it.
	Looks float64 `json:"looks"`
	// Pixels is how many of its pixels there are for one of the screen's.
	Pixels float64 `json:"pixels"`
	// Edge is how many screen pixels its edges take; 0 has none to judge.
	Edge float64 `json:"edge,omitempty"`
	// Square is the size of its squares, for a picture made of them.
	Square  float64 `json:"square,omitempty"`
	Stretch float64 `json:"stretch,omitempty"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	act     string
	grown   float64 // how many times larger it becomes as it plays
	life    int     // how large it is in real life (LifeSize)
}

// Report is what looking at a game showed.
type Report struct {
	Mechanic string    `json:"mechanic"`
	Style    string    `json:"style"`
	Shown    []Shown   `json:"shown"`
	Findings []Finding `json:"findings"`
	// AllPixels is every picture together.
	AllPixels int `json:"all_pixels"`
}

// picture is what an asset's bytes say.
type picture struct {
	w, h            int
	x0, y0, x1, y1  int // the solid part
	area            float64
	edge            float64 // in its own pixels
	square          int
	cut, seeThrough bool
}

// cache keeps what was read of pictures between two looks at one game.
type cache map[string]*picture

func tag(doc *gameir.Document, prefix string) string {
	for _, t := range doc.Metadata.Tags {
		if v, ok := strings.CutPrefix(t, prefix); ok {
			return v
		}
	}
	return ""
}

func roleOf(e gameir.Entity) string {
	id := e.ID
	switch {
	case e.Kind == "player":
		return "hero"
	case id == "bonus" || strings.HasSuffix(id, "-bonus"):
		return "bonus"
	case strings.HasPrefix(id, "item-"):
		return "item"
	case e.Kind == "pickup":
		if marked, _ := e.Properties["prize"].(bool); marked {
			return "prize"
		}
		return "goodie"
	case strings.HasSuffix(id, "-chaser") || strings.HasSuffix(id, "-giant"):
		return "giant" // of an adventure: big on purpose
	case e.Kind == "obstacle" || e.Kind == "enemy":
		return "hazard"
	case strings.HasPrefix(id, "scenery-"):
		return "scenery"
	case strings.HasSuffix(id, "-keeper") || strings.HasSuffix(id, "-keeper-done"):
		return "keeper"
	case strings.Contains(id, "-cheer-"):
		return "friend"
	case len(e.Size) == 2 && e.Size[0] >= 380 && e.Size[1] >= 800:
		return "place"
	}
	return "picture"
}

// Look measures every picture of a game as it will be shown and says which
// rules it breaks.
func Look(doc *gameir.Document, load Loader) *Report { return look(doc, load, cache{}, nil) }

func look(doc *gameir.Document, load Loader, seen cache, told map[string]int) *Report {
	r := &Report{Mechanic: tag(doc, "mechanic:"), Style: tag(doc, "style:")}
	if len(doc.Scenes) == 0 {
		return r
	}
	scene := doc.Scenes[0]
	assets := map[string]gameir.Asset{}
	for _, a := range doc.Assets {
		assets[a.ID] = a
	}
	readAll(doc.Assets, load, seen, r.Style == "pixel")
	pic := func(id string) *picture {
		a, ok := assets[id]
		if !ok || a.Kind != "image" {
			return nil
		}
		if p, ok := seen[a.URI]; ok {
			return p
		}
		return nil
	}
	counted := map[string]bool{}
	count := func(id string) {
		if p := pic(id); p != nil && !counted[id] {
			counted[id] = true
			r.AllPixels += p.w * p.h
		}
	}
	for _, a := range doc.Assets {
		count(a.ID)
	}

	grown := map[string]float64{}
	for _, rule := range doc.Rules {
		for _, a := range rule.Actions {
			if v, ok := number(a.Value); ok && a.Type == "scale_entity" {
				grown[a.Target] = math.Max(grown[a.Target], v)
			}
		}
	}
	// What waits for its act far away comes in where a rule puts it.
	enters := map[string][]any{}
	for _, rule := range doc.Rules {
		if !strings.HasPrefix(rule.ID, "act-") {
			continue
		}
		for _, a := range rule.Actions {
			if at, ok := a.Value.([]any); ok && a.Type == "teleport_entity" && len(at) == 2 {
				enters[a.Target] = at
			}
		}
	}
	entities := scene.Entities
	if scene.BackgroundAssetID != "" {
		entities = append([]gameir.Entity{{ID: "background", Kind: "decoration", AssetID: scene.BackgroundAssetID,
			Position: []float64{195, 422}, Size: []float64{390, 844}}}, entities...)
	}
	for _, e := range entities {
		p := pic(e.AssetID)
		if p == nil || len(e.Size) != 2 || len(e.Position) != 2 {
			continue
		}
		sx, sy := 1.0, 1.0
		if e.Render != nil && len(e.Render.Scale) == 2 {
			sx, sy = math.Abs(e.Render.Scale[0]), math.Abs(e.Render.Scale[1])
		}
		w, h := e.Size[0]*sx, e.Size[1]*sy
		most := math.Max(1, grown[e.ID])
		s := Shown{Entity: e.ID, Asset: e.AssetID, Role: roleOf(e), W: w * most, H: h * most, X: e.Position[0], Y: e.Position[1]}
		s.Stretch = (w / h) / (float64(p.w) / float64(p.h))
		if s.Stretch < 1 {
			s.Stretch = 1 / s.Stretch
		}
		s.Stretch--
		s.SeenW, s.SeenH = w*float64(p.x1-p.x0)/float64(p.w), h*float64(p.y1-p.y0)/float64(p.h)
		s.Looks = math.Sqrt(p.area * w * h * 4 / math.Pi)
		perScreen := math.Min(float64(p.w)/s.W, float64(p.h)/s.H) / ScreenDensity
		s.Pixels = perScreen
		s.Edge = p.edge / perScreen
		s.Square = float64(p.square) * w / float64(p.w)
		s.act = fmt.Sprint(e.Properties["act"])
		s.grown = most
		s.life = lifeSize(assets[e.AssetID].AltText, told)
		if at, ok := enters[e.ID]; ok {
			s.X, _ = number(at[0])
			s.Y, _ = number(at[1])
		}
		r.Shown = append(r.Shown, s)
	}
	r.judge(assets, seen)
	return r
}

// readAll reads the pictures not seen yet, several at a time.
func readAll(assets []gameir.Asset, load Loader, seen cache, squares bool) {
	var fresh []string
	for _, a := range assets {
		if _, ok := seen[a.URI]; !ok && a.Kind == "image" && !slices.Contains(fresh, a.URI) {
			fresh = append(fresh, a.URI)
		}
	}
	got := make([]*picture, len(fresh))
	var next atomic.Int64
	var wait sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(fresh)) {
		wait.Go(func() {
			for i := int(next.Add(1)) - 1; i < len(fresh); i = int(next.Add(1)) - 1 {
				if data, ok := load(fresh[i]); ok {
					got[i] = read(data, squares)
				}
			}
		})
	}
	wait.Wait()
	for i, uri := range fresh {
		seen[uri] = got[i]
	}
}

func lifeSize(name string, told map[string]int) int {
	size, known := LifeSize(name)
	if !known {
		size = max(-1, min(1, told[name]))
	}
	return size
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	}
	return 0, false
}

func (r *Report) find(rule, entity, asset, why string, args ...any) {
	r.Findings = append(r.Findings, Finding{Rule: rule, Entity: entity, Asset: asset, Why: fmt.Sprintf(why, args...)})
}

func (r *Report) judge(assets map[string]gameir.Asset, seen cache) {
	var hero *Shown
	for i := range r.Shown {
		if r.Shown[i].Role == "hero" {
			hero = &r.Shown[i]
		}
	}
	once := map[string]bool{}
	first := func(rule, asset string) bool {
		k := rule + "/" + asset
		was := once[k]
		once[k] = true
		return !was
	}
	for _, s := range r.Shown {
		p := seen[assets[s.Asset].URI]
		if s.Stretch > MaxStretch && first(Stretched, s.Asset) {
			r.find(Stretched, s.Entity, s.Asset, "%.0f%% off its own shape", 100*s.Stretch)
		}
		// Squares are sharp however few pixels they have.
		if s.Pixels < MinPixels && s.Square == 0 && first(Pixels, s.Asset) {
			r.find(Pixels, s.Entity, s.Asset, "%.2f of its pixels for one of the screen's", s.Pixels)
		}
		most := MaxEdge
		if s.Role == "place" {
			most = MaxEdgePlace
		}
		// Only a photo can be out of focus; what is drawn here is as soft as
		// it is meant to be.
		if s.Edge > most && s.Square == 0 && assets[s.Asset].Source == "user_drawing" && first(Soft, s.Asset) {
			r.find(Soft, s.Entity, s.Asset, "its edges take %.1f of the screen's pixels", s.Edge)
		}
		if s.Role == "place" {
			if r.Style == "pixel" && s.Square > 0 && off(s.Square, SquareSize) > SquareSlack && first(Squares, s.Asset) {
				r.find(Squares, s.Entity, s.Asset, "squares of %.1f", s.Square)
			}
			continue
		}
		switch s.Role {
		case "hero", "goodie", "prize", "hazard", "item", "scenery", "keeper", "bonus":
			if p.seeThrough && p.cut && first(Cut, s.Asset) {
				r.find(Cut, s.Entity, s.Asset, "ends in a straight cut")
			}
			if fill := math.Max(float64(p.x1-p.x0)/float64(p.w), float64(p.y1-p.y0)/float64(p.h)); fill < MinFill && first(Fill, s.Asset) {
				r.find(Fill, s.Entity, s.Asset, "fills %.0f%% of its square", 100*fill)
			}
		}
		if r.Style == "pixel" {
			switch s.Role {
			case "hero", "goodie", "prize", "hazard", "scenery", "keeper":
				if s.Square == 0 && first(Squares, s.Asset) {
					r.find(Squares, s.Entity, s.Asset, "not made of squares")
				} else if off(s.Square, SquareSize) > SquareSlack && first(Squares, s.Asset) {
					r.find(Squares, s.Entity, s.Asset, "squares of %.1f", s.Square)
				}
			}
		}
	}
	if r.AllPixels > MaxPixels {
		r.find(Weight, "", "", "%.1f million pixels", float64(r.AllPixels)/1e6)
	}
	if hero == nil {
		return
	}
	// The same picture at two sizes in play.
	least := map[string]float64{}
	for _, s := range r.Shown {
		if s.Role == "goodie" || s.Role == "hazard" {
			if v, ok := least[s.Asset]; !ok || s.Looks < v {
				least[s.Asset] = s.Looks
			}
		}
	}
	role := map[string][]Shown{}
	for i := range r.Shown {
		s := &r.Shown[i]
		if s.Role != "goodie" && s.Role != "hazard" {
			continue
		}
		if s.Looks > TwiceLimit*least[s.Asset]*1.001 {
			if first(Twice, s.Asset) {
				r.find(Twice, s.Entity, s.Asset, "%.0f and %.0f in one game", least[s.Asset], s.Looks)
			}
			continue
		}
		role[s.Role] = append(role[s.Role], *s)
	}
	for _, s := range r.Shown {
		share, ok := shareOf(r.Mechanic, s.Role)
		if !ok {
			continue
		}
		if got := s.Looks / hero.Looks; (got < share.Min || got > share.Max) && first(Proportion, s.Asset+s.Role) {
			r.find(Proportion, s.Entity, s.Asset, "looks %.2f of the hero (%s: %.2f to %.2f)", got, s.Role, share.Min, share.Max)
		}
	}
	for _, name := range []string{"goodie", "hazard"} {
		list := role[name]
		sort.Slice(list, func(i, j int) bool { return list[i].Looks < list[j].Looks })
		if n := len(list); n > 1 && list[n-1].Looks > EvenLimit*list[0].Looks {
			r.find(Even, list[0].Entity, list[0].Asset, "looks %.0f, and %s %.0f", list[0].Looks, list[n-1].Entity, list[n-1].Looks)
		}
		var tiny, huge *Shown // the largest small thing and the smallest large one
		for i := range list {
			if list[i].life < 0 {
				tiny = &list[i]
			}
			if list[i].life > 0 && huge == nil {
				huge = &list[i]
			}
		}
		if tiny != nil && huge != nil && huge.Looks < 0.98*tiny.Looks {
			r.find(Sense, huge.Entity, huge.Asset, "looks %.0f beside %s's %.0f", huge.Looks, tiny.Entity, tiny.Looks)
		}
	}
	r.apart()
	r.fits(hero)
}

// apart looks for things of one act, falling together, that hide each other.
func (r *Report) apart() {
	var falling []Shown
	for _, s := range r.Shown {
		if (s.Role == "goodie" || s.Role == "prize" || s.Role == "hazard") && s.act != "<nil>" {
			falling = append(falling, s)
		}
	}
	for i, a := range falling {
		for _, b := range falling[i+1:] {
			if a.act != b.act || a.Y != b.Y {
				continue
			}
			w := math.Min(a.X+a.SeenW/2, b.X+b.SeenW/2) - math.Max(a.X-a.SeenW/2, b.X-b.SeenW/2)
			if small := math.Min(a.SeenW, b.SeenW); w > MaxCover*small {
				r.find(Apart, a.Entity, a.Asset, "%s hides %.0f%% of it", b.Entity, 100*w/small)
				return
			}
		}
	}
}

func (r *Report) fits(hero *Shown) {
	for _, s := range r.Shown {
		var over float64
		switch s.Role {
		case "goodie", "prize", "hazard":
			if r.Mechanic == "quest" || r.Mechanic == "wander" {
				continue
			}
			over = math.Max(s.SeenW/2-s.X, s.X+s.SeenW/2-390)
		case "scenery":
			if r.Mechanic == "quest" || r.Mechanic == "wander" {
				continue
			}
			over = math.Max(math.Max(s.SeenW/2-s.X, s.X+s.SeenW/2-390), s.Y+s.SeenH/2-844)
		default:
			continue
		}
		if over > 3 {
			r.find(Fits, s.Entity, s.Asset, "sticks out by %.0f", over)
			return
		}
	}
}

func off(a, b float64) float64 { return math.Max(a/b, b/a) - 1 }

// read measures a picture.
func read(data []byte, squares bool) *picture {
	key := lookKey{sha256.Sum256(data), squares}
	if p, ok := looked.Load(key); ok {
		return p.(*picture)
	}
	p := measure(data, squares)
	if kept.Add(1) > maxLooked {
		looked.Clear()
		kept.Store(1)
	}
	looked.Store(key, p)
	return p
}

// looked keeps what pictures measured, by their bytes: scenes, rainbows and
// ready-made art are the same in thousands of games. A picture is never
// changed once measured.
var (
	looked sync.Map // lookKey -> *picture
	kept   atomic.Int64
)

const maxLooked = 2000

type lookKey struct {
	sum     [sha256.Size]byte
	squares bool
}

func measure(data []byte, squares bool) *picture {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	n := media.Pixels(img)
	b := n.Bounds()
	p := &picture{w: b.Dx(), h: b.Dy(), x0: b.Dx(), y0: b.Dy()}
	solid, clear := 0, 0
	for y := 0; y < p.h; y++ {
		row := n.Pix[y*n.Stride:]
		for x := 0; x < p.w; x++ {
			a := row[x*4+3]
			if a < 16 {
				clear++
			}
			if a >= 128 {
				solid++
				p.x0, p.x1 = min(p.x0, x), max(p.x1, x+1)
				p.y0, p.y1 = min(p.y0, y), max(p.y1, y+1)
			}
		}
	}
	if p.x1 <= p.x0 {
		p.x0, p.x1, p.y0, p.y1 = 0, p.w, 0, p.h
	}
	p.area = float64(solid) / float64(p.w*p.h)
	p.seeThrough = clear*50 > p.w*p.h
	if squares {
		p.square = squareOf(n)
	}
	if p.seeThrough && p.square == 0 {
		// Squares end straight wherever they end.
		p.cut = media.CutOff(n)
	}
	if p.square == 0 {
		p.edge = edgeWidth(n)
	}
	return p
}

// squareOf is the size of the squares a picture is made of, or 0: the largest
// step at which nearly all changes of color fall.
func squareOf(p *image.NRGBA) int {
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	var at []int // where the colors change, along rows
	hist := map[int]int{}
	for y := h / 8; y < h; y += max(1, h/24) {
		last := 0
		for x := 1; x < w; x++ {
			i, j := y*p.Stride+x*4, y*p.Stride+x*4-4
			if p.Pix[i] != p.Pix[j] || p.Pix[i+1] != p.Pix[j+1] || p.Pix[i+2] != p.Pix[j+2] || p.Pix[i+3] != p.Pix[j+3] {
				at = append(at, x)
				hist[x-last]++
				last = x
			}
		}
	}
	if len(at) < 20 {
		return 0
	}
	for s := 40; s >= 2; s-- {
		// The first square may be cut, so any offset will do.
		best := 0
		count := make([]int, s)
		for _, x := range at {
			count[x%s]++
			best = max(best, count[x%s])
		}
		if best*100 >= 94*len(at) {
			return s
		}
	}
	return 0
}

// edgeWidth is how many pixels the clear edges inside a picture take from
// one color to the other. Only what is inside counts: an outline cut out with
// scissors is sharp around the softest photo. 0 when there are too few edges
// to say.
func edgeWidth(p *image.NRGBA) float64 {
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	var widths []float64
	line := make([]float64, 0, max(w, h))
	flush := func() {
		if len(line) >= 6 {
			widths = rises(line, widths)
		}
		line = line[:0]
	}
	lum := func(i int) float64 {
		return 0.3*float64(p.Pix[i]) + 0.59*float64(p.Pix[i+1]) + 0.11*float64(p.Pix[i+2])
	}
	step := max(1, max(w, h)/160)
	for y := 0; y < h; y += step {
		for x := 0; x < w; x++ {
			i := y*p.Stride + x*4
			if p.Pix[i+3] < 250 {
				flush()
				continue
			}
			line = append(line, lum(i))
		}
		flush()
	}
	for x := 0; x < w; x += step {
		for y := 0; y < h; y++ {
			i := y*p.Stride + x*4
			if p.Pix[i+3] < 250 {
				flush()
				continue
			}
			line = append(line, lum(i))
		}
		flush()
	}
	if len(widths) < 40 {
		return 0
	}
	sort.Float64s(widths)
	return widths[len(widths)/4]
}

// rises measures every clear step along a line: from a tenth of the way to
// nine tenths.
func rises(line, out []float64) []float64 {
	const clear = 44
	for i := 0; i+1 < len(line); {
		up := line[i+1] > line[i]
		j := i + 1
		for j+1 < len(line) && (line[j+1] > line[j]) == up && line[j+1] != line[j] {
			j++
		}
		if d := math.Abs(line[j] - line[i]); d >= clear {
			at := func(t float64) float64 {
				want := line[i] + (line[j]-line[i])*t
				for k := i; k < j; k++ {
					a, b := line[k], line[k+1]
					if (a <= want) == (want <= b) {
						return float64(k) + (want-a)/(b-a)
					}
				}
				return float64(j)
			}
			out = append(out, at(0.9)-at(0.1))
		}
		i = j
	}
	return out
}
