package media

import (
	"image/color"
	"math"
	"sync"
)

// Backdrops are the painted scenes behind play: one per kind of place,
// drawn in every look. They are platform art, made here with no model, and
// deliberately quiet in the middle of the screen, where play happens:
// detail sits at the edges and the ground.

// Scenes are the places a game can happen in. "sky" suits anything.
var Scenes = []string{"space", "ocean", "garden", "snack", "spooky", "snow", "forest", "beach", "city", "home", "sky"}

// Places are the grounds an adventure goes through (recipe.PlaceKind). They
// are painted to be walked or swum across: the open middle is most of the
// screen, and what makes the place itself stands at the top and the sides.
var Places = []string{"ship", "reef", "kelp", "grotto", "castle", "moon", "meadow", "sweets", "hollow", "snowfield"}

const (
	sceneW, sceneH = 390.0, 844.0
	// SceneScale is how many pixels a place has for one of the game's own:
	// sharp on every iPhone and iPad, 1092x2363.
	SceneScale = 2.8
	// SceneSquare is one square of the pixel look, in the game's own pixels.
	// Every picture of a game has squares of this size.
	SceneSquare = 1.5
	// sceneBlock is how many pixels such a square is made of.
	sceneBlock = 4
)

// sceneBase is each scene's own background color: what shows before the
// picture loads, and the color a client can put behind a preview.
var sceneBase = map[string]string{
	"space": "#1f2a63", "ocean": "#0f5e8c", "garden": "#8fd3c0", "snack": "#b98be0",
	"spooky": "#2c1f52", "snow": "#7db7e2", "sky": "#6db8ea",
	"forest": "#8fcfa0", "beach": "#a5def5", "city": "#b9dcf4", "home": "#ffe2c6",
	"ship": "#5aaee6", "reef": "#1787b8", "kelp": "#13807f", "grotto": "#2a2f74", "castle": "#2b7cc0",
	"moon": "#1f2a63", "meadow": "#8fd3a0", "sweets": "#d79be0", "hollow": "#33215f", "snowfield": "#a9d2ee",
}

// styleBase is the background color a look brings to every scene.
var styleBase = map[string]string{"sticker": "#fff4d6", "pixel": "#1d2b53", "neon": "#0d0221", "cozy": "#f6e7d3"}

// SceneColor is the background color of a scene in a style.
func SceneColor(scene, style string) string {
	base, ok := sceneBase[scene]
	if !ok {
		return ""
	}
	switch style {
	case "neon":
		return styleBase["neon"]
	case "sticker":
		c := pastel(hexColor(base))
		return "#" + hex2(c.R) + hex2(c.G) + hex2(c.B)
	case "cozy":
		c := cozyTone(hexColor(base))
		return "#" + hex2(c.R) + hex2(c.G) + hex2(c.B)
	}
	return base
}

func hex2(v uint8) string {
	const d = "0123456789abcdef"
	return string([]byte{d[v>>4], d[v&15]})
}

// pastel is a color as the sticker look prints it: light, and still itself.
// Mixing with white would turn a night sky gray.
func pastel(c color.NRGBA) color.NRGBA {
	hi := math.Max(float64(c.R), math.Max(float64(c.G), float64(c.B)))
	if hi == 0 {
		return color.NRGBA{120, 120, 140, c.A}
	}
	lift := (hi + (255-hi)*0.62) / hi
	up := func(v uint8) uint8 {
		b := math.Min(255, float64(v)*lift)
		return uint8(math.Round(b + (255-b)*0.26))
	}
	return color.NRGBA{up(c.R), up(c.G), up(c.B), c.A}
}

// cozyTone is a color as the cozy look paints it: a little softer, lifted,
// and lit by a warm lamp, so blues lean teal and whites turn to cream. The
// sprites' own version is restyle.CozyTone.
func cozyTone(c color.NRGBA) color.NRGBA {
	gray := float64(c.R)*0.3 + float64(c.G)*0.59 + float64(c.B)*0.11
	lamp := [3]float64{1.1, 1.0, 0.82}
	mix := func(v uint8, i int) uint8 {
		soft := gray + (float64(v)-gray)*0.92
		return uint8(math.Round(clampF((soft*0.88+26)*lamp[i], 0, 255)))
	}
	return color.NRGBA{mix(c.R, 0), mix(c.G, 1), mix(c.B, 2), c.A}
}

// HasBackdrop reports whether BackdropPNG paints a scene in a style, without
// painting it.
func HasBackdrop(scene, style string) bool {
	_, ok := painterOf(scene, style)
	return ok
}

func painterOf(scene, style string) (func(*stage), bool) {
	paint, ok := scenePainters[scene]
	if !ok {
		paint, ok = worldPainters[scene]
	}
	if !ok {
		paint, ok = placePainters[scene]
	}
	return paint, ok && (style == "" || style == "drawn" || styleBase[style] != "")
}

var backdrops sync.Map // "scene/style" -> []byte

// BackdropPNG paints a scene in a style ("" and "drawn" are the scene as
// painted). ok is false for a scene or style that does not exist. Only
// Scenes and Places times styles exist, so the cache is bounded.
func BackdropPNG(scene, style string) ([]byte, bool) {
	if style == "" {
		style = "drawn"
	}
	paint, ok := painterOf(scene, style)
	if !ok {
		return nil, false
	}
	key := scene + "/" + style
	if v, ok := backdrops.Load(key); ok {
		return v.([]byte), true
	}
	scale := SceneScale
	if style == "pixel" {
		scale = 1 / float64(SceneSquare) // square pixels, enlarged below
	}
	s := &stage{p: newPainter(sceneW, sceneH, scale), style: style}
	s.p.hard = style == "pixel"
	paint(s)
	if style == "pixel" {
		s.p = enlarge(s.p, sceneBlock)
	}
	out := s.p.png()
	backdrops.Store(key, out)
	return out, true
}

// enlarge repeats every pixel n times each way.
func enlarge(p *painter, n int) *painter {
	b := p.img.Bounds()
	out := newPainter(float64(b.Dx()*n), float64(b.Dy()*n), 1)
	for y := 0; y < b.Dy()*n; y++ {
		for x := 0; x < b.Dx()*n; x++ {
			out.img.SetNRGBA(x, y, p.img.NRGBAAt(x/n, y/n))
		}
	}
	return out
}

// stage paints a scene's shapes in the look that was asked for, so each
// scene is described once.
type stage struct {
	p     *painter
	style string
	tubes int
}

var neonTubes = []string{"#35e7ff", "#ff4fd8", "#8dff6a", "#ffd34f", "#a58bff"}

func (s *stage) sky(hexes ...string) {
	stops := make([]color.NRGBA, len(hexes))
	for i, h := range hexes {
		stops[i] = s.wash(hexColor(h))
	}
	if s.style == "neon" {
		stops = []color.NRGBA{hexColor("#0d0221"), hexColor("#150433"), hexColor("#240a4a")}
	}
	if s.style == "pixel" {
		// Flat bands instead of a smooth blend.
		var bands []color.NRGBA
		const n = 9
		for i := 0; i < n; i++ {
			t := float64(i) / (n - 1) * float64(len(stops)-1)
			k := min(int(t), len(stops)-2)
			bands = append(bands, mixColor(stops[k], stops[k+1], t-float64(k)))
		}
		b := s.p.img.Bounds()
		for y := 0; y < b.Dy(); y++ {
			s.p.run(0, b.Dx(), y, bands[y*n/b.Dy()])
		}
		return
	}
	s.p.sky(stops...)
}

func (s *stage) wash(c color.NRGBA) color.NRGBA {
	switch s.style {
	case "sticker":
		return pastel(c)
	case "cozy":
		return cozyTone(c)
	}
	return c
}

// put paints a solid thing. Sticker gives it a white border, neon draws it
// as a dim pane inside a glowing tube.
func (s *stage) put(sh shape, hex string) {
	c := hexColor(hex)
	switch s.style {
	case "sticker":
		s.p.stroke(sh, 7, color.NRGBA{255, 255, 255, 255})
		s.p.fill(sh, s.wash(c))
	case "neon":
		tube := hexColor(neonTubes[s.tubes%len(neonTubes)])
		s.tubes++
		s.p.fill(sh, mixColor(hexColor("#0d0221"), tube, 0.09))
		s.p.cover(sh, 12, alpha(tube, 0.22), func(d float64) float64 {
			t := clampF(1-math.Abs(d)/12, 0, 1)
			return t * t
		}, func(d float64) float64 { return math.Abs(d) - 12 })
		s.p.stroke(sh, 2.5, alpha(tube, 0.62))
	case "cozy":
		// A soft shadow under every thing and no hard edge.
		s.p.glow(sh, 16, alpha(hexColor("#7a5236"), 0.2))
		s.p.fill(sh, s.wash(c))
	default:
		s.p.fill(sh, c)
	}
}

// tint paints something soft: light, mist, a shadow, a far-off speck.
func (s *stage) tint(sh shape, hex string, a float64) {
	if s.style == "neon" {
		a *= 0.5
	}
	s.p.fill(sh, alpha(s.wash(hexColor(hex)), a))
}

// shine is a glow of light around a thing.
func (s *stage) shine(sh shape, r float64, hex string, a float64) {
	if s.style == "pixel" {
		s.tint(sh, hex, a*0.6)
		return
	}
	s.p.glow(sh, r, alpha(hexColor(hex), a))
}

// specks scatters n small dots; spread is fixed by seed, never random.
func (s *stage) specks(n int, seed, y0, y1, r0, r1 float64, hex string, a float64) {
	for i := 0; i < n; i++ {
		t := float64(i)
		u := func(k float64) float64 { return math.Mod(math.Abs(math.Sin((t+1)*k+seed)*43758.5453), 1) }
		r := r0 + (r1-r0)*u(3.17)
		if s.style == "pixel" {
			r = math.Max(r, 2.6)
		}
		s.tint(circle(sceneW*u(12.9898), y0+(y1-y0)*u(78.233), r), hex, a*(0.45+0.55*u(5.7)))
	}
}

// hill is rolling ground: a base height and two waves.
func hill(base, a1, l1, p1, a2, l2, p2 float64) shape {
	return ground(func(x float64) float64 {
		return base + a1*math.Sin(x/l1+p1) + a2*math.Sin(x/l2+p2)
	}, sceneW, sceneH)
}

func (s *stage) cloud(x, y, k float64, hex string) {
	s.put(union(circle(x-34*k, y+4*k, 20*k), circle(x-8*k, y-10*k, 28*k), circle(x+26*k, y, 22*k),
		ellipse(x, y+14*k, 52*k, 14*k)), hex)
}

func (s *stage) pine(x, base, k float64, leaf, snow string) {
	s.put(polygon(x-6*k, base, x-6*k, base-18*k, x+6*k, base-18*k, x+6*k, base), "#7a5236")
	for i := 0.0; i < 3; i++ {
		y, w := base-14*k-i*30*k, (44-i*10)*k
		s.put(polygon(x-w, y, x, y-52*k, x+w, y), leaf)
		if snow != "" {
			s.put(polygon(x-w*0.42, y-30*k, x, y-52*k, x+w*0.42, y-30*k), snow)
		}
	}
}

var scenePainters = map[string]func(*stage){
	"space": func(s *stage) {
		s.sky("#10153f", "#232a70", "#4a3a94")
		s.shine(ellipse(70, 250, 60, 40), 150, "#7a5bd6", 0.35)
		s.shine(ellipse(330, 470, 50, 60), 150, "#3f74d8", 0.32)
		s.specks(70, 1.3, 0, 700, 0.9, 2.2, "#ffffff", 0.85)
		s.specks(9, 7.1, 20, 640, 2.4, 3.4, "#ffe9a8", 0.95)
		s.put(circle(338, 150, 34), "#6f63c9")
		s.tint(circle(326, 140, 8), "#4d43a1", 0.7)
		s.tint(circle(346, 164, 5), "#4d43a1", 0.7)
		s.put(hill(752, 12, 70, 0.6, 5, 23, 1), "#5b4fa8")
		s.put(hill(792, 8, 52, 2.2, 4, 19, 0), "#443a88")
		s.tint(ellipse(84, 782, 30, 8), "#332b6d", 0.8)
		s.tint(ellipse(250, 804, 40, 9), "#2f2767", 0.8)
		s.tint(ellipse(338, 786, 20, 6), "#332b6d", 0.8)
	},
	"ocean": func(s *stage) {
		s.sky("#2f9fd0", "#13699a", "#0b4470")
		for i := 0.0; i < 4; i++ {
			x := 30 + i*105
			s.tint(polygon(x, -10, x+46, -10, x-70+i*8, 850, x-170+i*8, 850), "#bff1ff", 0.075)
		}
		for _, b := range [][3]float64{{44, 520, 9}, {62, 470, 5}, {38, 430, 7}, {350, 610, 8}, {336, 556, 5}, {356, 505, 10}, {206, 96, 6}, {190, 60, 4}} {
			s.tint(circle(b[0], b[1], b[2]), "#d8f6ff", 0.24)
			s.tint(circle(b[0]-b[2]*0.3, b[1]-b[2]*0.3, b[2]*0.3), "#ffffff", 0.6)
		}
		s.put(hill(742, 16, 64, 1.1, 6, 21, 0), "#0c4f74")
		for _, w := range []struct{ x, h, k float64 }{{26, 190, 1}, {54, 130, 0.8}, {362, 210, 1}, {334, 140, 0.8}} {
			s.weed(w.x, 800, w.h, w.k)
		}
		s.put(hill(786, 9, 58, 0.4, 4, 17, 2), "#d9b777")
		s.specks(26, 3.3, 800, 842, 1, 2, "#a8874e", 0.7)
	},
	"garden": func(s *stage) {
		s.sky("#7cc8ee", "#b5e4ee", "#dff3d6")
		s.shine(circle(322, 104, 34), 70, "#fff3b0", 0.7)
		s.put(circle(322, 104, 34), "#ffdf6b")
		s.cloud(88, 150, 0.85, "#ffffff")
		s.cloud(252, 262, 0.6, "#f4fbff")
		s.put(hill(604, 30, 92, 0.2, 8, 37, 1), "#a9d9a0")
		s.put(hill(672, 24, 78, 2.4, 7, 29, 0), "#84c481")
		for _, t := range [][3]float64{{34, 668, 1}, {352, 660, 1.1}} {
			x, y, k := t[0], t[1], t[2]
			s.put(polygon(x-6*k, y+30*k, x-5*k, y-20*k, x+5*k, y-20*k, x+6*k, y+30*k), "#8a6243")
			s.put(union(circle(x-18*k, y-26*k, 22*k), circle(x+18*k, y-26*k, 22*k), circle(x, y-48*k, 26*k)), "#5fa968")
		}
		s.put(hill(752, 12, 66, 1.2, 5, 22, 0), "#63ab64")
		for i, x := range []float64{22, 74, 128, 262, 318, 368} {
			c := []string{"#ffffff", "#ffd0e0", "#fff0a0"}[i%3]
			y := 800 + 14*math.Sin(x)
			for k := 0.0; k < 5; k++ {
				s.tint(circle(x+5*math.Cos(k*1.2566), y+5*math.Sin(k*1.2566), 3.8), c, 1)
			}
			s.tint(circle(x, y, 3), "#f2a53c", 1)
		}
	},
	"snack": func(s *stage) {
		s.sky("#9d7fe0", "#cf9be6", "#ffc4dc")
		s.cloud(76, 128, 0.8, "#f7d9f5")
		s.cloud(306, 214, 0.95, "#f3cdf0")
		s.specks(30, 2.2, 40, 560, 1.6, 2.8, "#ffffff", 0.55)
		s.put(hill(640, 34, 84, 1.7, 8, 31, 0), "#e58fbe")
		for _, l := range []struct {
			x, y, r float64
			c       string
		}{{42, 620, 30, "#ff7f9f"}, {350, 600, 34, "#6cc7e8"}, {306, 668, 22, "#ffc65c"}} {
			s.put(polygon(l.x-3.5, l.y, l.x+3.5, l.y, l.x+3.5, 790, l.x-3.5, 790), "#fff7ef")
			s.put(circle(l.x, l.y, l.r), l.c)
			s.tint(circle(l.x, l.y, l.r*0.66), "#ffffff", 0.45)
			s.tint(circle(l.x, l.y, l.r*0.36), l.c, 0.9)
		}
		s.put(hill(738, 13, 30, 0.3, 4, 13, 1), "#8a5a44")
		s.put(hill(716, 12, 24, 1.8, 3, 11, 0), "#ffe3ee")
		s.put(hill(790, 6, 45, 0, 2, 13, 1), "#a56e50")
		for i := 0.0; i < 16; i++ {
			x, y := 12+i*25, 746+7*math.Sin(i*2.1)
			a := i * 1.7
			c := []string{"#ff6b81", "#5cc0e6", "#ffd24d", "#7dce82"}[int(i)%4]
			dx, dy := 6*math.Cos(a), 6*math.Sin(a)
			s.tint(polygon(x-dx-dy*0.3, y-dy+dx*0.3, x+dx-dy*0.3, y+dy+dx*0.3, x+dx+dy*0.3, y+dy-dx*0.3, x-dx+dy*0.3, y-dy-dx*0.3), c, 1)
		}
	},
	"spooky": func(s *stage) {
		s.sky("#161033", "#33205f", "#6b3f8c")
		s.specks(34, 4.4, 0, 420, 0.8, 1.7, "#ffffff", 0.7)
		s.shine(circle(300, 138, 50), 90, "#ffe9b0", 0.42)
		s.put(circle(300, 138, 50), "#ffeec2")
		s.tint(circle(284, 124, 9), "#e4cd96", 0.7)
		s.tint(circle(316, 152, 12), "#e4cd96", 0.6)
		s.put(hill(640, 22, 74, 0.9, 7, 27, 0), "#2f1f59")
		s.put(polygon(52, 650, 52, 548, 62, 520, 72, 548, 72, 580, 92, 580, 92, 530, 104, 496, 116, 530, 116, 580, 136, 580, 136, 556, 146, 530, 156, 556, 156, 655), "#241645")
		for _, w := range [][2]float64{{62, 566}, {104, 552}, {146, 584}, {104, 604}} {
			s.tint(polygon(w[0]-4, w[1]+8, w[0]-4, w[1]-3, w[0], w[1]-8, w[0]+4, w[1]-3, w[0]+4, w[1]+8), "#ffc65c", 0.95)
		}
		s.put(hill(716, 14, 60, 2.1, 5, 19, 1), "#231543")
		s.put(polygon(338, 790, 344, 690, 312, 640, 318, 636, 346, 668, 346, 610, 354, 610, 356, 662, 380, 622, 386, 627, 358, 690, 366, 790), "#170d30")
		s.put(hill(782, 6, 48, 0.4, 3, 15, 0), "#170d30")
		for x := 10.0; x < 300; x += 32 {
			s.put(polygon(x, 806, x, 768, x+6, 758, x+12, 768, x+12, 806), "#3b2768")
		}
		s.put(polygon(0, 786, 304, 786, 304, 779, 0, 779), "#3b2768")
	},
	"snow": func(s *stage) {
		s.sky("#5b9fd6", "#93c7ea", "#d9eefb")
		s.put(polygon(-40, 640, 84, 402, 210, 640), "#7fa9cf")
		s.put(polygon(48, 471, 84, 402, 121, 471, 104, 460, 86, 480, 68, 460), "#f6fbff")
		s.put(polygon(150, 650, 296, 360, 440, 650), "#90b7d8")
		s.put(polygon(254, 444, 296, 360, 338, 444, 318, 430, 298, 456, 276, 430), "#ffffff")
		s.put(hill(620, 18, 82, 0.3, 6, 29, 1), "#c4ddf1")
		s.pine(38, 706, 0.95, "#3f8a7a", "#ffffff")
		s.pine(350, 700, 1.1, "#357a6c", "#ffffff")
		s.pine(306, 722, 0.7, "#4b9a88", "#ffffff")
		s.put(hill(712, 14, 64, 1.9, 5, 21, 0), "#dcecf8")
		s.put(hill(770, 9, 55, 0.2, 4, 18, 2), "#f3f9ff")
		s.specks(60, 5.9, 0, 760, 1.4, 3.2, "#ffffff", 0.8)
	},
	"sky": func(s *stage) {
		s.sky("#4f9fe0", "#86c5f0", "#cdeafb")
		s.cloud(82, 132, 1, "#ffffff")
		s.cloud(314, 236, 0.8, "#f3faff")
		s.cloud(54, 432, 0.65, "#eaf6ff")
		s.cloud(338, 520, 0.7, "#eaf6ff")
		s.put(hill(676, 26, 88, 1.4, 7, 33, 0), "#8ecf9b")
		s.put(hill(738, 16, 66, 0.1, 6, 23, 1), "#6dbb81")
		s.put(hill(790, 8, 50, 2, 3, 16, 0), "#55a56d")
	},
}

// weed is a wavy strip of seaweed standing on the sea floor.
func (s *stage) weed(x, base, h, k float64) {
	var left, right []float64
	const n = 12
	for i := 0; i <= n; i++ {
		t := float64(i) / n
		cx := x + 9*k*math.Sin(t*6)
		w := 7 * k * (1 - t*0.8)
		left = append(left, cx-w, base-h*t)
		right = append([]float64{cx + w, base - h*t}, right...)
	}
	s.put(polygon(append(left, right...)...), "#2f8f76")
}
