package media

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// placePainters paint the grounds of an adventure. Each is original.
var placePainters = map[string]func(*stage){
	// The deck of a tall ship in harbor: masts and rigging over a rail,
	// and planks that run toward the player.
	"ship": func(s *stage) {
		s.sky("#3f93df", "#7fc3f0", "#d6effb")
		s.cloud(74, 206, 0.8, "#ffffff")
		s.cloud(316, 262, 0.95, "#f5fbff")
		s.put(ground(func(x float64) float64 { return 400 + 3*math.Sin(x/9) }, sceneW, sceneH), "#2f7fb8")
		for i := 0.0; i < 9; i++ {
			s.tint(ellipse(24+i*44, 424+9*math.Mod(i*5, 3), 15, 2.2), "#d8f4ff", 0.5)
		}
		s.put(hill(396, 5, 40, 0.4, 3, 17, 1).within(0, 404), "#7fae8f")
		// Masts, spars and furled sails.
		for _, m := range [][2]float64{{112, 1}, {292, 0.86}} {
			x, k := m[0], m[1]
			s.put(polygon(x-7*k, 486, x-4*k, -10, x+4*k, -10, x+7*k, 486), "#8a5a36")
			for i, y := range []float64{118, 232} {
				w := (92 + 18*float64(i)) * k
				s.put(polygon(x-w, y-4, x+w, y-4, x+w, y+4, x-w, y+4), "#6d4429")
				for j := -2.0; j <= 2; j++ {
					s.put(ellipse(x+j*w*0.38, y+13, w*0.2, 11), "#fff6e2")
				}
			}
			for j := -1.0; j <= 1; j += 2 {
				s.line(x, 60, x+j*108*k, 486, 1.6, "#4a3324", 0.75)
				s.line(x, 60, x+j*72*k, 486, 1.6, "#4a3324", 0.75)
				for r := 1.0; r < 6; r++ {
					t := 0.35 + r*0.11
					s.line(x+j*108*k*t, 60+426*t, x+j*72*k*t, 60+426*t, 1.4, "#4a3324", 0.6)
				}
			}
		}
		// A small flag of our own.
		s.put(polygon(112, 24, 168, 38, 112, 56), "#ff8a5c")
		// The deck, with planks narrowing toward the rail.
		s.put(polygon(-5, 850, -5, 486, 395, 486, 395, 850), "#c98d52")
		for i := -7.0; i <= 7; i++ {
			s.line(195+i*34, 488, 195+i*76, 850, 2, "#9a6236", 0.8)
		}
		for i, y := range []float64{560, 640, 735} {
			for j := -3.0; j <= 3; j++ {
				t := (y - 486) / 358
				x := 195 + (j*2+float64(i%2))*(34+42*t)
				s.tint(circle(x+6, y, 2), "#7c4c28", 0.8)
			}
		}
		// Rail with posts, a life ring and a coil of rope.
		for x := 14.0; x < 390; x += 40 {
			s.put(polygon(x-5, 494, x-4, 446, x+4, 446, x+5, 494), "#fff6e2")
		}
		s.put(polygon(-5, 436, 395, 436, 395, 450, -5, 450), "#a9683a")
		s.put(polygon(-5, 482, 395, 482, 395, 494, -5, 494), "#a9683a")
		s.put(circle(62, 478, 27), "#ff7a5c")
		s.put(circle(62, 478, 14), "#7fc3f0")
		for a := 0.4; a < 6; a += math.Pi / 2 {
			s.tint(circle(62+20.5*math.Cos(a), 478+20.5*math.Sin(a), 5), "#fff6e2", 1)
		}
	},
	// A sunny reef: coral at the sides, sand along the bottom.
	"reef": func(s *stage) {
		s.sky("#7fe0ee", "#2fa9d2", "#1577ab")
		s.rays()
		s.tint(ground(func(x float64) float64 { return 316 + 16*math.Sin(x/60+0.6) + 6*math.Sin(x/23+1) }, sceneW, sceneH), "#1a7fb2", 0.42)
		s.tint(ground(func(x float64) float64 { return 520 + 20*math.Sin(x/72+2.4) + 6*math.Sin(x/21) }, sceneW, sceneH), "#1a7fb2", 0.36)
		s.put(ground(func(x float64) float64 { return 742 + 12*math.Sin(x/60+0.6) + 4*math.Sin(x/19) }, sceneW, sceneH), "#f2d79b")
		s.specks(34, 2.3, 770, 842, 1, 2.2, "#c79f5c", 0.7)
		s.coral(24, 792, 1.15, "#ff7fa0")
		s.coral(372, 776, 1.25, "#ffb14f")
		s.fan(362, 246, 1, "#b07be0")
		s.fan(22, 214, 0.86, "#ff8f7a")
		s.tubes3(66, 812, 0.9, "#ffe07a")
		s.weed(388, 700, 190, 0.8)
		s.weed(4, 690, 200, 0.8)
		s.bubbles([][3]float64{{46, 470, 8}, {30, 430, 5}, {352, 426, 7}, {366, 388, 4}, {240, 250, 5}, {146, 208, 6}})
	},
	// A meadow of tall sea grass for the seahorses.
	"kelp": func(s *stage) {
		s.sky("#7fe3cf", "#2aa79f", "#0f6a74")
		s.rays()
		for i, x := range []float64{52, 124, 262, 338} {
			s.blade(x, 330, 210+30*float64(i%2), 1.1, "#2c9a86")
		}
		s.tint(ground(func(x float64) float64 { return 326 + 16*math.Sin(x/56) + 6*math.Sin(x/19+1) }, sceneW, sceneH), "#168a86", 0.5)
		s.tint(ground(func(x float64) float64 { return 540 + 18*math.Sin(x/66+2) + 6*math.Sin(x/22) }, sceneW, sceneH), "#127a78", 0.4)
		s.put(ground(func(x float64) float64 { return 764 + 12*math.Sin(x/50+2) + 4*math.Sin(x/17) }, sceneW, sceneH), "#d9cf8f")
		for _, b := range [][3]float64{{10, 800, 330}, {30, 820, 260}, {382, 800, 350}, {362, 824, 250}, {52, 846, 150}, {338, 846, 140}} {
			s.blade(b[0], b[1], b[2], 1.25, "#4cc08a")
		}
		s.specks(26, 6.1, 790, 842, 1, 2.2, "#a59a58", 0.7)
		s.bubbles([][3]float64{{110, 420, 6}, {96, 384, 4}, {282, 470, 6}, {294, 430, 4}, {330, 240, 7}})
	},
	// A cave lit by crystals and glowing mushrooms.
	"grotto": func(s *stage) {
		s.sky("#1b2060", "#33449a", "#3c3f8c")
		s.shine(ellipse(195, 470, 120, 170), 190, "#5fd6ff", 0.34)
		s.put(ground(func(x float64) float64 { return 754 + 13*math.Sin(x/44) + 5*math.Sin(x/13) }, sceneW, sceneH), "#2a2a66")
		// The cave's walls and hanging rocks.
		s.put(polygon(-10, -10, -10, 850, 30, 850, 22, 700, 44, 590, 18, 470, 40, 330, 24, 210, 74, 120, 60, -10), "#241f57")
		s.put(polygon(400, -10, 400, 850, 362, 850, 372, 720, 350, 610, 376, 480, 352, 350, 372, 220, 318, 120, 330, -10), "#241f57")
		for i, x := range []float64{64, 112, 160, 214, 262, 312} {
			h := 150 + 46*math.Mod(float64(i)*2.3, 1.7)
			s.put(polygon(x-25, -10, x+25, -10, x+4, h, x-3, h-4), "#2c2768")
		}
		for i, c := range [][3]float64{{34, 800, 1}, {356, 792, 1.2}, {372, 420, 0.7}, {22, 520, 0.7}} {
			hex := []string{"#7de8ff", "#ff8fe0", "#b79bff", "#8dffcf"}[i]
			s.shine(circle(c[0], c[1]-26*c[2], 20*c[2]), 60*c[2], hex, 0.5)
			s.crystal(c[0], c[1], c[2], hex)
		}
		s.specks(46, 9.4, 160, 740, 1, 2.4, "#bff4ff", 0.75)
		s.specks(20, 3.8, 772, 842, 1.2, 2.4, "#7d78cf", 0.7)
	},
	// The castle made of shells, with a gate in the middle.
	"castle": func(s *stage) {
		s.sky("#9fe3f7", "#4aa6dd", "#2a6fb2")
		s.rays()
		s.put(ground(func(x float64) float64 { return 486 + 8*math.Sin(x/54+1) + 3*math.Sin(x/16) }, sceneW, sceneH), "#f6dfae")
		s.shine(ellipse(195, 340, 120, 150), 90, "#fff2c9", 0.5)
		wall, trim, roof := "#ffb9c6", "#ffe3d8", "#c9a2ec"
		s.scallop(118, 226, 50, roof)
		s.scallop(272, 226, 50, roof)
		s.put(polygon(86, 500, 86, 262, 150, 262, 150, 500), wall)
		s.put(polygon(240, 500, 240, 262, 304, 262, 304, 500), wall)
		s.put(polygon(195, 172, 226, 262, 226, 330, 164, 330, 164, 262), "#ffd0a8")
		s.put(polygon(128, 502, 128, 322, 262, 322, 262, 502), trim)
		for x := 128.0; x < 260; x += 27 {
			s.put(polygon(x, 324, x, 306, x+15, 306, x+15, 324), trim)
		}
		s.put(star(195, 352, 20), "#ffcf5a")
		for _, w := range [][2]float64{{118, 306}, {272, 306}, {118, 366}, {272, 366}} {
			s.put(union(circle(w[0], w[1], 10), polygon(w[0]-10, w[1], w[0]+10, w[1], w[0]+10, w[1]+18, w[0]-10, w[1]+18)), "#7b5bb0")
		}
		s.put(union(circle(195, 430, 40), polygon(155, 430, 235, 430, 235, 502, 155, 502)), "#8d5fb8")
		s.put(union(circle(195, 432, 31), polygon(164, 432, 226, 432, 226, 502, 164, 502)), "#4b2f7a")
		s.put(union(polygon(58, 514, 58, 470, 86, 470, 86, 514), polygon(304, 514, 304, 470, 332, 470, 332, 514)), wall)
		s.put(polygon(170, 502, 220, 502, 262, 850, 128, 850), "#fff0d2")
		s.specks(40, 1.7, 520, 842, 1, 2.4, "#d2ac68", 0.65)
		s.coral(18, 640, 1, "#ff8fae")
		s.coral(376, 846, 1.15, "#ffb65c")
		s.fan(20, 838, 0.8, "#a98ae6")
		s.bubbles([][3]float64{{30, 360, 7}, {44, 322, 4}, {362, 330, 6}, {350, 296, 4}, {58, 190, 6}, {330, 170, 5}})
	},
	"moon": func(s *stage) {
		s.sky("#0f1440", "#252c78", "#4b4aa6")
		s.specks(60, 1.9, 0, 330, 0.9, 2.2, "#ffffff", 0.9)
		s.shine(circle(300, 196, 44), 60, "#7ed0ff", 0.4)
		s.put(circle(300, 196, 44), "#4aa3e0")
		s.tint(ellipse(288, 184, 20, 13), "#7fd08a", 0.95)
		s.tint(ellipse(316, 212, 14, 9), "#7fd08a", 0.95)
		s.put(ground(func(x float64) float64 { return 350 + 13*math.Sin(x/52+0.7) + 5*math.Sin(x/19) }, sceneW, sceneH), "#a9a6d8")
		for _, c := range [][4]float64{{70, 402, 34, 11}, {330, 470, 40, 13}, {150, 540, 30, 10}, {44, 622, 34, 12}, {300, 768, 46, 15}, {120, 800, 40, 13}, {238, 398, 22, 7}} {
			s.tint(ellipse(c[0], c[1], c[2], c[3]), "#8783c0", 0.95)
			s.tint(ellipse(c[0]+3, c[1]+c[3]*0.35, c[2]*0.8, c[3]*0.62), "#c0bdea", 0.8)
		}
		s.specks(34, 8.2, 380, 842, 1.2, 2.6, "#7d79b8", 0.6)
	},
	"meadow": func(s *stage) {
		s.sky("#6fc0ee", "#b8e6f2", "#e6f6dc")
		s.shine(circle(70, 176, 32), 60, "#fff3b0", 0.7)
		s.put(circle(70, 176, 32), "#ffdf6b")
		s.cloud(292, 196, 0.8, "#ffffff")
		s.put(hill(322, 20, 70, 0.4, 7, 27, 1), "#a6dba0")
		for _, t := range [][3]float64{{40, 372, 0.9}, {352, 366, 1}} {
			s.tree(t[0], t[1], t[2])
		}
		s.put(ground(func(x float64) float64 { return 366 + 9*math.Sin(x/60+2) + 4*math.Sin(x/21) }, sceneW, sceneH), "#83cb7c")
		s.path("#f0dcae")
		for i := 0.0; i < 22; i++ {
			x, y := math.Mod(i*83+20, 380), 400+math.Mod(i*137, 430)
			if x > 120 && x < 280 {
				x = math.Mod(x*1.7, 110)
			}
			c := []string{"#ffffff", "#ffd0e0", "#fff0a0"}[int(i)%3]
			for k := 0.0; k < 5; k++ {
				s.tint(circle(x+4.6*math.Cos(k*1.2566), y+4.6*math.Sin(k*1.2566), 3.4), c, 1)
			}
			s.tint(circle(x, y, 2.7), "#f2a53c", 1)
		}
	},
	"sweets": func(s *stage) {
		s.sky("#a88be6", "#e2a7e8", "#ffd6e4")
		s.cloud(86, 196, 0.8, "#fbe3f8")
		s.cloud(300, 172, 0.7, "#fbe3f8")
		s.put(hill(330, 22, 66, 1.2, 8, 29, 0), "#f0a3cb")
		for _, l := range []struct {
			x, y, r float64
			c       string
		}{{40, 316, 28, "#ff7f9f"}, {350, 306, 31, "#6cc7e8"}} {
			s.put(polygon(l.x-3.5, l.y, l.x+3.5, l.y, l.x+3.5, 420, l.x-3.5, 420), "#fff7ef")
			s.put(circle(l.x, l.y, l.r), l.c)
			s.tint(circle(l.x, l.y, l.r*0.66), "#ffffff", 0.45)
			s.tint(circle(l.x, l.y, l.r*0.36), l.c, 0.9)
		}
		s.put(ground(func(x float64) float64 { return 374 + 8*math.Sin(x/26) + 4*math.Sin(x/11+1) }, sceneW, sceneH), "#ffe6ef")
		s.path("#e9b98a")
		for i := 0.0; i < 34; i++ {
			x, y, a := math.Mod(i*97+14, 386), 402+math.Mod(i*151, 430), i*1.7
			c := []string{"#ff6b81", "#5cc0e6", "#ffd24d", "#7dce82"}[int(i)%4]
			dx, dy := 6*math.Cos(a), 6*math.Sin(a)
			s.tint(polygon(x-dx-dy*0.3, y-dy+dx*0.3, x+dx-dy*0.3, y+dy+dx*0.3, x+dx+dy*0.3, y+dy-dx*0.3, x-dx+dy*0.3, y-dy-dx*0.3), c, 0.9)
		}
	},
	"hollow": func(s *stage) {
		s.sky("#191238", "#3c2670", "#7a4a96")
		s.specks(34, 4.9, 0, 300, 0.8, 1.7, "#ffffff", 0.7)
		s.shine(circle(82, 190, 42), 80, "#ffe9b0", 0.42)
		s.put(circle(82, 190, 42), "#ffeec2")
		s.tint(circle(70, 178, 8), "#e4cd96", 0.7)
		s.put(hill(336, 18, 58, 0.9, 6, 21, 0), "#38246a")
		for _, t := range [][2]float64{{22, 1}, {372, -1}} {
			x, d := t[0], t[1]
			s.put(polygon(x-9, 470, x-6, 330, x-d*26, 268, x-d*20, 264, x, 304, x+d*4, 236, x+d*10, 238, x+d*8, 306, x+d*42, 270, x+d*46, 276, x+d*12, 336, x+11, 470), "#1d1138")
		}
		s.put(ground(func(x float64) float64 { return 372 + 9*math.Sin(x/48) + 4*math.Sin(x/17) }, sceneW, sceneH), "#45307c")
		s.path("#6a4f9e")
		for i, p := range [][3]float64{{34, 520, 1}, {360, 612, 1.1}, {28, 760, 1.2}, {352, 812, 0.9}} {
			s.pumpkin(p[0], p[1], p[2], i%2 == 0)
		}
		s.specks(16, 7.7, 400, 820, 1.4, 2.6, "#ffd98a", 0.7)
	},
	"snowfield": func(s *stage) {
		s.sky("#5fa7dc", "#a3d2f0", "#e6f4fd")
		s.put(polygon(-40, 380, 96, 176, 230, 380), "#86b2d8")
		s.put(polygon(62, 227, 96, 176, 130, 227, 112, 218, 96, 236, 80, 218), "#ffffff")
		s.put(polygon(170, 380, 300, 150, 440, 380), "#97bfdf")
		s.put(polygon(263, 216, 300, 150, 339, 216, 320, 206, 300, 226, 282, 206), "#ffffff")
		s.pine(36, 410, 0.9, "#3f8a7a", "#ffffff")
		s.pine(356, 404, 1, "#357a6c", "#ffffff")
		s.put(ground(func(x float64) float64 { return 374 + 10*math.Sin(x/58+1.9) + 4*math.Sin(x/20) }, sceneW, sceneH), "#f1f8fe")
		s.path("#d5e8f6")
		for i := 0.0; i < 11; i++ { // footprints
			s.tint(ellipse(150+i*13+7*math.Mod(i, 2), 800-i*36, 5, 7), "#b9d5ea", 0.9)
		}
		s.specks(54, 5.1, 0, 820, 1.4, 3.2, "#ffffff", 0.85)
	},
}

// within keeps a shape between two heights, for ground that ends.
func (sh shape) within(y0, y1 float64) shape {
	d := sh.dist
	sh.dist = func(x, y float64) float64 { return math.Max(d(x, y), math.Max(y0-y, y-y1)) }
	sh.y0, sh.y1 = math.Max(sh.y0, y0), math.Min(sh.y1, y1)
	return sh
}

func star(cx, cy, r float64) shape {
	pts := make([]float64, 0, 20)
	for i := 0.0; i < 10; i++ {
		k := r
		if int(i)%2 == 1 {
			k = r * 0.48
		}
		a := -math.Pi/2 + i*math.Pi/5
		pts = append(pts, cx+k*math.Cos(a), cy+k*math.Sin(a))
	}
	return polygon(pts...)
}

// line is a straight stroke between two points.
func (s *stage) line(x0, y0, x1, y1, w float64, hex string, a float64) {
	l := math.Hypot(x1-x0, y1-y0)
	if s.style == "pixel" {
		w = math.Max(w, 4)
	}
	dx, dy := -(y1-y0)/l*w/2, (x1-x0)/l*w/2
	s.tint(polygon(x0+dx, y0+dy, x1+dx, y1+dy, x1-dx, y1-dy, x0-dx, y0-dy), hex, a)
}

func (s *stage) rays() {
	for i := 0.0; i < 4; i++ {
		x := 30 + i*105
		s.tint(polygon(x, -10, x+46, -10, x-70+i*8, 850, x-170+i*8, 850), "#ffffff", 0.08)
	}
}

func (s *stage) bubbles(bs [][3]float64) {
	for _, b := range bs {
		s.tint(circle(b[0], b[1], b[2]), "#e4faff", 0.32)
		s.tint(circle(b[0]-b[2]*0.3, b[1]-b[2]*0.3, b[2]*0.3), "#ffffff", 0.75)
	}
}

// coral is a branching coral with round tips.
func (s *stage) coral(x, base, k float64, hex string) {
	limb := func(x0, y0, x1, y1, r float64) shape {
		a := math.Atan2(y1-y0, x1-x0) + math.Pi/2
		cx, cy := r*math.Cos(a), r*math.Sin(a)
		return union(polygon(x0+cx, y0+cy, x1+cx*0.8, y1+cy*0.8, x1-cx*0.8, y1-cy*0.8, x0-cx, y0-cy), circle(x1, y1, r*0.95))
	}
	at := func(dx, dy float64) (float64, float64) { return x + dx*k, base + dy*k }
	x0, y0 := at(0, 8)
	x1, y1 := at(0, -62)
	x2, y2 := at(-26, -84)
	x3, y3 := at(24, -100)
	x4, y4 := at(-4, -36)
	x5, y5 := at(34, -56)
	x6, y6 := at(-34, -46)
	s.put(union(limb(x0, y0, x1, y1, 10*k), limb(x1, y1, x2, y2, 8*k), limb(x1, y1, x3, y3, 8*k), limb(x4, y4, x5, y5, 7*k), limb(x4, y4, x6, y6, 7*k)), hex)
}

// fan is a flat sea fan.
func (s *stage) fan(x, base, k float64, hex string) {
	s.put(union(ellipse(x, base-34*k, 36*k, 32*k), polygon(x-5*k, base+14*k, x-5*k, base-10*k, x+5*k, base-10*k, x+5*k, base+14*k)), hex)
	for i := -2.0; i <= 2; i++ {
		s.line(x, base-6*k, x+i*13*k, base-(60-4*math.Abs(i))*k, 2.4*k, "#ffffff", 0.45)
	}
}

// tubes3 is a clump of tube sponges.
func (s *stage) tubes3(x, base, k float64, hex string) {
	for _, t := range [][2]float64{{-20, 46}, {18, 38}, {0, 66}} {
		cx, h := x+t[0]*k, t[1]*k
		s.put(union(polygon(cx-10*k, base, cx-10*k, base-h, cx+10*k, base-h, cx+10*k, base), ellipse(cx, base-h, 12*k, 5*k)), hex)
		s.tint(ellipse(cx, base-h, 7*k, 2.6*k), "#9a6a2c", 0.75)
	}
}

// blade is one long leaf of sea grass.
func (s *stage) blade(x, base, h, k float64, hex string) {
	var left, right []float64
	const n = 14
	for i := 0; i <= n; i++ {
		t := float64(i) / n
		cx := x + 13*k*math.Sin(t*5+x)
		w := 9 * k * math.Sin(math.Pi*(0.18+0.82*(1-t))) * (1 - 0.25*t)
		left = append(left, cx-w, base-h*t)
		right = append([]float64{cx + w, base - h*t}, right...)
	}
	s.put(polygon(append(left, right...)...), hex)
}

func (s *stage) crystal(x, base, k float64, hex string) {
	for _, c := range [][3]float64{{-15, 40, -0.32}, {15, 46, 0.3}, {0, 68, 0}} {
		cx, h, lean := x+c[0]*k, c[1]*k, c[2]*c[1]*k
		s.put(polygon(cx-9*k, base, cx-9*k+lean*0.7, base-h*0.72, cx+lean, base-h, cx+9*k+lean*0.7, base-h*0.72, cx+9*k, base), hex)
		s.line(cx, base-2, cx+lean*0.9, base-h*0.86, 2.2*k, "#ffffff", 0.5)
	}
}

// scallop is a tower roof shaped like a shell.
func (s *stage) scallop(x, base, r float64, hex string) {
	var lobes []shape
	for i := 0.0; i < 7; i++ {
		a := math.Pi + i*math.Pi/6
		lobes = append(lobes, circle(x+r*0.78*math.Cos(a), base+20+r*0.86*math.Sin(a), r*0.3))
	}
	lobes = append(lobes, circle(x, base+8, r*0.74), polygon(x-r*0.98, base+18, x+r*0.98, base+18, x+r*0.62, base+44, x-r*0.62, base+44))
	s.put(union(lobes...), hex)
	for i := 1.0; i < 6; i++ {
		a := math.Pi + i*math.Pi/6
		s.line(x, base+38, x+r*0.86*math.Cos(a), base+18+r*0.9*math.Sin(a), 2.4, "#8d62bd", 0.55)
	}
}

func (s *stage) tree(x, y, k float64) {
	s.put(polygon(x-6*k, y+30*k, x-5*k, y-20*k, x+5*k, y-20*k, x+6*k, y+30*k), "#8a6243")
	s.put(union(circle(x-18*k, y-26*k, 22*k), circle(x+18*k, y-26*k, 22*k), circle(x, y-48*k, 26*k)), "#5fa968")
}

// path winds up the middle of a walked ground and gets smaller far away.
func (s *stage) path(hex string) {
	var left, right []float64
	const n = 18
	for i := 0; i <= n; i++ {
		t := float64(i) / n
		y := 850 - t*468
		cx := 195 + 46*math.Sin(t*4.4+0.4)*(1-t*0.45)
		w := 58 - 44*t
		left = append(left, cx-w, y)
		right = append([]float64{cx + w, y}, right...)
	}
	s.tint(polygon(append(left, right...)...), hex, 1)
}

func (s *stage) pumpkin(x, base, k float64, face bool) {
	s.put(union(ellipse(x-13*k, base, 16*k, 19*k), ellipse(x+13*k, base, 16*k, 19*k), ellipse(x, base, 15*k, 21*k)), "#f28c3a")
	s.put(polygon(x-4*k, base-18*k, x-2*k, base-30*k, x+5*k, base-30*k, x+4*k, base-18*k), "#5f8f4a")
	if face {
		s.tint(polygon(x-13*k, base-2*k, x-7*k, base-11*k, x-2*k, base-2*k), "#ffe58a", 1)
		s.tint(polygon(x+13*k, base-2*k, x+7*k, base-11*k, x+2*k, base-2*k), "#ffe58a", 1)
		s.tint(polygon(x-13*k, base+6*k, x+13*k, base+6*k, x+6*k, base+13*k, x-6*k, base+13*k), "#ffe58a", 1)
	}
}

// placeViews is where the square picture of a place starts, from the top.
var placeViews = map[string]int{"ship": 160, "reef": 420, "kelp": 380, "grotto": 454, "castle": 150}

// PlacePNG is a square picture of a place, for picking it.
func PlacePNG(place, style string) ([]byte, bool) {
	if _, ok := placePainters[place]; !ok {
		return nil, false
	}
	key := "place " + place + "/" + style
	if v, ok := backdrops.Load(key); ok {
		return v.([]byte), true
	}
	whole, ok := BackdropPNG(place, style)
	if !ok {
		return nil, false
	}
	img, err := png.Decode(bytes.NewReader(whole))
	if err != nil {
		return nil, false
	}
	top, ok := placeViews[place]
	if !ok {
		top = 130
	}
	// The mean of each 3x3 block of the 780-pixel-wide scene.
	const size, block = 260, 3
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b uint32
			for i := 0; i < block*block; i++ {
				cr, cg, cb, _ := img.At(x*block+i%block, 2*top+y*block+i/block).RGBA()
				r, g, b = r+cr>>8, g+cg>>8, b+cb>>8
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / 9), uint8(g / 9), uint8(b / 9), 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, false
	}
	backdrops.Store(key, buf.Bytes())
	return buf.Bytes(), true
}
