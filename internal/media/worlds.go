package media

import "math"

// worldPainters paint the everyday places a creator's pictures show most: a
// forest, a beach, a city and a home. Like every scene they are quiet in the
// middle, where play happens. Each is original.
var worldPainters = map[string]func(*stage){
	// Sun falls through tall trees onto a mossy clearing.
	"forest": func(s *stage) {
		s.sky("#bfe6c8", "#8fcfa0", "#5fae80")
		s.shine(circle(196, 90, 60), 150, "#fff6c4", 0.55)
		for i := 0.0; i < 4; i++ {
			x := 70 + i*84
			s.tint(polygon(x, -10, x+40, -10, x-40+i*10, 700, x-120+i*10, 700), "#fffbd9", 0.1)
		}
		// Far trunks are pale, near ones dark, so the wood has depth.
		for i, x := range []float64{92, 150, 236, 300} {
			s.tint(polygon(x-9, 690, x-6, -10, x+6, -10, x+10, 690), "#6fae86", 0.55-0.06*float64(i%2))
		}
		s.put(hill(640, 20, 70, 0.6, 7, 26, 1), "#6fb87a")
		for _, t := range [][2]float64{{22, 1}, {368, -1}} {
			x, d := t[0], t[1]
			s.put(polygon(x-24, 800, x-17, 500, x-15, -10, x+15, -10, x+17, 500, x+24, 800), "#7d5a3c")
			s.put(polygon(x, 330, x+d*52, 268, x+d*56, 278, x+d*6, 356), "#7d5a3c")
			s.tint(ellipse(x+d*2, 470, 6, 11), "#5b3f29", 0.8)
		}
		// Leaves close the picture at the top.
		for i, c := range [][3]float64{{12, 20, 62}, {92, -6, 52}, {300, -8, 54}, {382, 24, 64}, {44, 84, 34}, {352, 90, 36}} {
			s.put(circle(c[0], c[1], c[2]), []string{"#4f9d63", "#5fae6d", "#58a768"}[i%3])
		}
		s.put(hill(738, 13, 60, 1.4, 5, 20, 0), "#4f9a5f")
		s.put(hill(792, 8, 46, 0.3, 4, 15, 2), "#3f8450")
		for _, m := range [][3]float64{{62, 786, 1}, {84, 794, 0.7}, {330, 790, 0.95}} {
			x, y, k := m[0], m[1], m[2]
			s.put(polygon(x-5*k, y, x-4*k, y-16*k, x+4*k, y-16*k, x+5*k, y), "#fff3df")
			s.put(ellipse(x, y-18*k, 15*k, 9*k).within(0, y-14*k), "#ff7a5c")
			s.tint(circle(x-5*k, y-21*k, 2.2*k), "#ffffff", 0.95)
			s.tint(circle(x+5*k, y-20*k, 2.2*k), "#ffffff", 0.95)
		}
		s.specks(22, 6.6, 160, 700, 1.4, 2.8, "#fff6b8", 0.8)
	},
	// A bright shore: surf in the distance, sand at the feet.
	"beach": func(s *stage) {
		s.sky("#58b7ec", "#a5def5", "#e8f8f4")
		s.shine(circle(82, 118, 38), 80, "#fff3b0", 0.7)
		s.put(circle(82, 118, 38), "#ffdf6b")
		s.cloud(286, 150, 0.9, "#ffffff")
		s.cloud(196, 262, 0.55, "#f4fcff")
		s.put(ground(func(x float64) float64 { return 540 + 1.5*math.Sin(x/14) }, sceneW, sceneH), "#2f9fcf")
		for i := 0.0; i < 10; i++ {
			s.tint(ellipse(22+i*40, 560+16*math.Mod(i*3, 4), 17, 2.4), "#d5f4ff", 0.6)
		}
		// A sail far out, small enough never to look like part of the game.
		s.put(polygon(300, 536, 300, 494, 326, 536), "#ffffff")
		s.put(polygon(286, 540, 332, 540, 324, 550, 294, 550), "#ff7a5c")
		s.put(hill(640, 7, 54, 0.2, 3, 18, 1), "#8fdcea")
		s.put(hill(654, 7, 54, 0.2, 3, 18, 1), "#ffffff")
		s.put(hill(664, 7, 54, 0.2, 3, 18, 1), "#f6dfa6")
		s.put(hill(760, 9, 62, 1.8, 4, 21, 0), "#efcf8b")
		// A palm leans in from the side.
		s.put(polygon(352, 780, 362, 640, 340, 520, 330, 440, 340, 438, 354, 516, 378, 636, 380, 780), "#a9743f")
		for _, l := range [][2]float64{{-86, 26}, {-70, -28}, {-18, -58}, {40, -34}, {58, 22}} {
			x, y := 336+l[0], 436+l[1]
			s.put(polygon(336, 432, 336+l[0]*0.5-l[1]*0.2, 432+l[1]*0.7-20, x, y+12, 336+l[0]*0.5, 432+l[1]*0.6+6), "#4aa765")
		}
		s.put(union(circle(330, 446, 8), circle(344, 448, 8)), "#7d5a3c")
		// A towel and a bucket nobody has to dodge.
		s.put(polygon(26, 800, 92, 786, 112, 812, 44, 828), "#ff8fae")
		s.tint(polygon(46, 796, 58, 793, 78, 820, 64, 823), "#ffffff", 0.8)
		s.specks(46, 3.9, 690, 842, 1, 2.2, "#c99f56", 0.65)
	},
	// Morning in a small city: rooftops behind, a quiet street in front.
	"city": func(s *stage) {
		s.sky("#7db8ee", "#b9dcf4", "#ffe6c9")
		s.cloud(82, 120, 0.8, "#ffffff")
		s.cloud(300, 196, 0.65, "#f7fbff")
		tower := func(x, w, top float64, hex, light string, a float64) {
			s.put(polygon(x, 780, x, top, x+w, top, x+w, 780), hex)
			for y := top + 18; y < 660; y += 30 {
				for c := x + 10; c+10 <= x+w-6; c += 20 {
					if math.Mod(math.Floor(c*3+y), 5) == 0 {
						continue
					}
					s.tint(polygon(c, y, c+10, y, c+10, y+14, c, y+14), light, a)
				}
			}
		}
		// The far row is pale; the near one stands at the edges.
		for i, b := range [][3]float64{{70, 58, 430}, {134, 46, 486}, {186, 60, 452}, {252, 50, 500}} {
			tower(b[0], b[1], b[2], []string{"#a9c3e2", "#b6cde8"}[i%2], "#dcebf8", 0.6)
		}
		tower(-14, 88, 356, "#6f86b8", "#ffe9a8", 0.85)
		tower(316, 90, 392, "#7f73b4", "#ffe9a8", 0.85)
		s.put(polygon(-14, 356, 30, 318, 74, 356), "#5a6fa2")
		s.put(polygon(352, 392, 356, 336, 360, 392), "#6a5fa0")
		s.put(polygon(-5, 700, 395, 700, 395, 850, -5, 850), "#8b93a8")
		s.put(polygon(-5, 692, 395, 692, 395, 714, -5, 714), "#d8dbe4")
		for x := 14.0; x < 390; x += 74 {
			s.tint(polygon(x, 782, x+40, 782, x+40, 790, x, 790), "#fff3c4", 0.9)
		}
		for _, t := range [][2]float64{{40, 0.72}, {346, 0.8}} {
			s.tree(t[0], 684, t[1])
		}
		// A street lamp.
		s.put(polygon(98, 700, 98, 590, 104, 590, 104, 700), "#4b5575")
		s.shine(circle(101, 584, 10), 30, "#fff0b0", 0.6)
		s.put(circle(101, 584, 10), "#ffe9a8")
	},
	// A sunny room: a window, a shelf, a sofa and a soft rug.
	"home": func(s *stage) {
		s.sky("#ffe9d2", "#ffe2c6", "#ffdcbb")
		for x := 26.0; x < 390; x += 52 {
			s.tint(polygon(x-9, -10, x+9, -10, x+9, 640, x-9, 640), "#ffffff", 0.22)
		}
		// The window looks out on a clear day.
		s.put(polygon(228, 96, 366, 96, 366, 274, 228, 274), "#ffffff")
		s.put(polygon(238, 106, 292, 106, 292, 264, 238, 264), "#9fd8f2")
		s.put(polygon(302, 106, 356, 106, 356, 264, 302, 264), "#9fd8f2")
		s.tint(circle(262, 236, 26), "#8fd08a", 0.9)
		s.tint(circle(334, 246, 30), "#8fd08a", 0.9)
		s.tint(polygon(238, 264, 238, 262, 292, 262, 292, 264), "#ffffff", 1)
		// A shelf of books and a plant.
		s.put(polygon(18, 246, 172, 246, 172, 258, 18, 258), "#b57f52")
		for i, b := range [][2]float64{{28, 52}, {44, 62}, {60, 46}, {76, 58}} {
			s.put(polygon(b[0], 246, b[0], 246-b[1], b[0]+13, 246-b[1], b[0]+13, 246), []string{"#ff8f7a", "#6cc0c7", "#ffd06b", "#a58be0"}[i])
		}
		s.put(union(ellipse(132, 208, 9, 18), ellipse(118, 214, 9, 16), ellipse(146, 214, 9, 16)), "#5fae6d")
		s.put(polygon(116, 220, 148, 220, 143, 246, 121, 246), "#ffffff")
		// Floor boards, a rug, and the sofa and lamp at the edges.
		s.put(polygon(-5, 640, 395, 640, 395, 850, -5, 850), "#d9a877")
		s.put(polygon(-5, 628, 395, 628, 395, 642, -5, 642), "#fff4e6")
		for _, y := range []float64{688, 740, 796} {
			s.line(0, y, 390, y, 2, "#b98553", 0.5)
		}
		s.put(union(polygon(-20, 520, 84, 520, 84, 690, -20, 690), circle(84, 610, 22), polygon(62, 610, 106, 610, 106, 690, 62, 690)), "#6fb3b8")
		s.put(polygon(-20, 596, 66, 596, 66, 640, -20, 640), "#8accd0")
		s.put(polygon(352, 690, 352, 470, 358, 470, 358, 690), "#8a6243")
		s.shine(circle(355, 446, 34), 60, "#fff0b8", 0.55)
		s.put(polygon(334, 414, 376, 414, 392, 474, 318, 474), "#ffd98a")
		s.put(ellipse(200, 772, 150, 34), "#ff9f86")
		s.tint(ellipse(200, 772, 116, 25), "#ffd9c4", 0.8)
	},
}
