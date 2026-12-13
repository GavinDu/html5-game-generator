package pipeline

// Mechanic kits: deterministic compilers from a kit-based DesignDoc to
// Game IR 1.2. The model never writes IR; it fills a typed design whose
// values are clamped and checked here, so a valid design always compiles
// to IR that passes structural and experience validation.

import (
	"fmt"
	"math"
	"strings"

	"doodlequest/internal/gameir"
	"doodlequest/internal/model"
)

// spriteRef is one image asset of the plan.
type spriteRef struct {
	AssetID   string
	URI       string
	Alt       string
	ElementID string // source element ("" = procedural)
	Procedure string // star | label (procedural renderer when not cut out)
}

// artPlan names every sprite a design needs. ART renders it and CODEGEN
// and PUBLISH reference it, so the three stages cannot disagree.
type artPlan struct {
	Hero        spriteRef
	Collectible spriteRef
	Hazard      *spriteRef
	Decorations []spriteRef
}

func elementSprite(doc *model.DesignDoc, id string) (spriteRef, bool) {
	for i, e := range doc.Elements {
		if e.ID == id {
			sid := fmt.Sprintf("el_%d", i+1)
			return spriteRef{AssetID: sid, URI: "sprites/" + sid + ".png", Alt: e.Label, ElementID: e.ID, Procedure: "label"}, true
		}
	}
	return spriteRef{}, false
}

// planArt derives the sprite plan from a design. Legacy designs keep the
// historical layout (el_1..el_4, star); kit designs use the role fields.
func planArt(doc *model.DesignDoc) artPlan {
	if doc.Kit == "" {
		var p artPlan
		for i, e := range doc.Elements {
			if i >= 4 {
				break
			}
			sid := fmt.Sprintf("el_%d", i+1)
			ref := spriteRef{AssetID: sid, URI: "sprites/" + sid + ".png", Alt: e.Label, ElementID: e.ID, Procedure: "label"}
			if i == 0 {
				p.Hero = ref
			} else {
				p.Decorations = append(p.Decorations, ref)
			}
		}
		if len(doc.Elements) == 0 {
			p.Hero = spriteRef{AssetID: "player", URI: "sprites/el_1.png", Alt: "friendly player", Procedure: "label"}
		}
		p.Collectible = spriteRef{AssetID: "star", URI: "sprites/star.png", Alt: "collectible star", Procedure: "star"}
		return p
	}
	var p artPlan
	p.Hero, _ = elementSprite(doc, doc.HeroID)
	if ref, ok := elementSprite(doc, doc.CollectibleID); ok {
		p.Collectible = ref
	} else {
		label := strings.TrimSpace(doc.CollectibleLabel)
		if label == "" {
			label = "star"
		}
		p.Collectible = spriteRef{AssetID: "collectible", URI: "sprites/collectible.png", Alt: label, Procedure: "star"}
	}
	if doc.Kit == "dodger" {
		if ref, ok := elementSprite(doc, doc.HazardID); ok {
			p.Hazard = &ref
		} else {
			p.Hazard = &spriteRef{AssetID: "hazard", URI: "sprites/hazard.png", Alt: strings.TrimSpace(doc.HazardLabel), Procedure: "label"}
		}
	}
	used := map[string]bool{doc.HeroID: true, doc.CollectibleID: true, doc.HazardID: true}
	for _, e := range doc.Elements {
		if len(p.Decorations) == 2 {
			break
		}
		if used[e.ID] || e.Kind == "background" {
			continue
		}
		ref, _ := elementSprite(doc, e.ID)
		p.Decorations = append(p.Decorations, ref)
	}
	return p
}

// sprites lists every sprite of the plan in a stable order.
func (p artPlan) sprites() []spriteRef {
	out := []spriteRef{p.Hero, p.Collectible}
	if p.Hazard != nil {
		out = append(out, *p.Hazard)
	}
	return append(out, p.Decorations...)
}

func (p artPlan) imageAsset(ref spriteRef, cut map[string]bool) gameir.Asset {
	source := "generated"
	if cut[ref.AssetID] {
		source = "user_drawing"
	}
	return gameir.Asset{ID: ref.AssetID, Kind: "image", URI: ref.URI, MIMEType: "image/png", Source: source, AltText: ref.Alt}
}

// kitPacing derives the pickup spawn interval and the session length from
// the target so the platform balance model (expected win time within
// 0.7-1.3x of the session target) holds by construction. Sessions aim
// for ~40s: one short, complete play in the feed.
func kitPacing(target int, catchRate float64) (intervalMs, sessionSec int, ramp []gameir.ExpRampStep) {
	interval := clampF(40000*catchRate/float64(target), 700, 2500)
	late := math.Round(interval * 0.85)
	ramp = []gameir.ExpRampStep{
		{At: 0, SpawnIntervalMs: int(interval), SpeedMul: 1},
		{At: 0.6, SpawnIntervalMs: int(late), SpeedMul: 1.2},
	}
	mean := (interval + late) / 2
	sessionSec = int(math.Round(float64(target) * mean / (1000 * catchRate)))
	sessionSec = int(clampF(float64(sessionSec), 10, 1200))
	return int(interval), sessionSec, ramp
}

func clampF(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// compileKit compiles a kit design. cut lists asset IDs whose bytes were
// cut out of the creator's drawing (recorded as user_drawing).
func compileKit(doc *model.DesignDoc, gameID string, cut map[string]bool) (*gameir.Document, error) {
	if doc.Kit != "catcher" && doc.Kit != "dodger" {
		return nil, fmt.Errorf("unknown kit %q", doc.Kit)
	}
	plan := planArt(doc)
	if plan.Hero.AssetID == "" {
		return nil, fmt.Errorf("hero_id %q does not match an element", doc.HeroID)
	}
	target := int(clampF(float64(doc.Target), 5, 30))
	const catchRate = 0.7
	interval, session, ramp := kitPacing(target, catchRate)
	fallSpeed := 170.0
	hero, pick := plan.Hero.AssetID, plan.Collectible.AssetID

	assets := []gameir.Asset{plan.imageAsset(plan.Hero, cut), plan.imageAsset(plan.Collectible, cut)}
	entities := []gameir.Entity{{
		ID: hero, Kind: "player", AssetID: hero, Position: []float64{195, 700}, Size: []float64{80, 80},
		Components: []string{"movement", "collider", "score"},
		Properties: map[string]any{"sourceLabel": plan.Hero.Alt},
	}}
	// Two pickups already falling make the first reward arrive within ~3s.
	for i, pos := range [][]float64{{120, 260}, {270, 170}} {
		entities = append(entities, gameir.Entity{
			ID: fmt.Sprintf("%s-%d", pick, i+1), Kind: "pickup", AssetID: pick, Position: pos, Size: []float64{40, 40},
			Components: []string{"collider", "collectible"}, Behavior: &gameir.Behavior{Type: "fall", Speed: &fallSpeed},
		})
	}
	pickupTemplate := gameir.Entity{
		ID: pick + "-template", Kind: "pickup", AssetID: pick, Position: []float64{195, 100}, Size: []float64{40, 40},
		Components: []string{"collider", "collectible"}, Behavior: &gameir.Behavior{Type: "fall", Speed: &fallSpeed},
	}
	collect := []gameir.Action{{Type: "add_score", Value: 1}, {Type: "destroy_entity"}}
	targetScore := float64(target)
	rules := []gameir.Rule{
		{ID: "start-theme", When: gameir.Condition{Event: "game_start"}, Actions: []gameir.Action{{Type: "play_sound", AssetID: "theme"}}},
		{ID: "collect-1", When: gameir.Condition{Event: "collected", Source: hero, Target: pick + "-1"}, Actions: collect},
		{ID: "collect-2", When: gameir.Condition{Event: "collected", Source: hero, Target: pick + "-2"}, Actions: collect},
		{ID: "collect-spawned", When: gameir.Condition{Event: "collected", Source: hero, Target: pickupTemplate.ID}, Actions: collect},
		{ID: "spawn-pickups", When: gameir.Condition{Event: "timer_elapsed", Value: floatPtr(float64(interval) / 1000)}, Actions: []gameir.Action{{Type: "spawn_entity", Target: pickupTemplate.ID}}},
		{ID: "win", When: gameir.Condition{Event: "score_reached", Source: hero, Value: &targetScore}, Actions: []gameir.Action{{Type: "show_text", Value: "You did it!"}, {Type: "end_game", Value: true}}},
	}

	collectibleName := plan.Collectible.Alt
	label := strings.TrimSpace(doc.WinCondition)
	if label == "" || len(label) > 60 {
		label = capTitle(fmt.Sprintf("Catch %d %s", target, collectibleName), 60)
	}
	exp := &gameir.Experience{
		Archetype:        "catcher",
		Controls:         gameir.ExpControls{Scheme: "drag_x", Hint: capTitle("Drag to move "+plan.Hero.Alt, 80)},
		Objective:        gameir.ExpObjective{Kind: "collect", Target: target, Label: label},
		HUD:              gameir.ExpHUD{Left: "objective_progress", Right: "score"},
		Start:            gameir.ExpStart{Mode: "tap_to_start"},
		Failure:          gameir.ExpFailure{Mode: "gentle"},
		Pacing:           gameir.ExpPacing{TargetSessionSec: session, FirstRewardWithinSec: 3, ExpectedCatchRate: catchRate, Ramp: ramp},
		Milestones:       []float64{0.25, 0.5, 0.75, 1},
		MilestoneVisuals: map[string]string{"0.25": pick, "0.5": pick, "0.75": pick, "1": hero},
		Result:           gameir.ExpResult{Win: gameir.ExpResultSide{Title: "You did it!"}},
		Leaderboard:      gameir.ExpLeaderboard{Metric: "score", Order: "desc"},
		Feedback:         gameir.ExpFeedback{Juice: "standard"},
	}
	tags := []string{"generated", "kit:" + doc.Kit}

	if doc.Kit == "dodger" {
		hz := plan.Hazard
		assets = append(assets, plan.imageAsset(*hz, cut))
		hazardSpeed := 190.0
		// A fixed set of falling hazards recycles to new columns when it
		// leaves the screen: constant density, never an unbounded stream.
		for i, pos := range [][]float64{{80, -120}, {300, -420}, {190, -720}} {
			id := fmt.Sprintf("%s-hazard-%d", hz.AssetID, i+1)
			entities = append(entities, gameir.Entity{
				ID: id, Kind: "obstacle", AssetID: hz.AssetID, Position: pos, Size: []float64{56, 56},
				Components: []string{"collider"}, Behavior: &gameir.Behavior{Type: "fall", Speed: &hazardSpeed},
			})
			rules = append(rules, gameir.Rule{
				ID: fmt.Sprintf("hit-%d", i+1), When: gameir.Condition{Event: "collision", Source: hero, Target: id},
				Actions: []gameir.Action{{Type: "change_health", Value: -1}, {Type: "show_text", Value: "Ouch!"}},
			})
		}
		exp.Archetype = "dodger"
		exp.HUD = gameir.ExpHUD{Left: "objective_progress", Right: "health"}
		exp.Failure = gameir.ExpFailure{Mode: "health", Health: 3, InvulnerableMs: 1200}
		exp.Result.Lose = gameir.ExpResultSide{Title: "Try again!"}
		exp.Controls.Hint = capTitle("Drag to catch "+collectibleName+" and dodge "+hz.Alt, 80)
	}
	for i, d := range plan.Decorations {
		assets = append(assets, plan.imageAsset(d, cut))
		entities = append(entities, gameir.Entity{
			ID: d.AssetID, Kind: "decoration", AssetID: d.AssetID,
			Position: []float64{float64(45 + i*300), 800}, Size: []float64{56, 56},
			Properties: map[string]any{"sourceLabel": d.Alt},
		})
	}
	assets = append(assets, gameir.Asset{ID: "theme", Kind: "audio", URI: "audio/theme.wav", MIMEType: "audio/wav", Source: "generated", AltText: "background music"})

	return &gameir.Document{
		IRVersion:    gameir.Version12,
		Capabilities: []string{"shell.v1", "audio"},
		Game: gameir.Game{
			ID: gameID, Title: doc.Title, Description: doc.Plot,
			EntryScene: "main", Orientation: "portrait", SessionTargetSeconds: session, Audience: "family",
		},
		Assets:        assets,
		Scenes:        []gameir.Scene{{ID: "main", Entities: entities, Templates: []gameir.Entity{pickupTemplate}}},
		InputBindings: []gameir.InputBinding{{Action: "move", Input: "drag"}, {Action: "move", Input: "tap"}},
		Rules:         rules,
		Experience:    exp,
		Metadata:      gameir.Metadata{Tags: tags},
	}, nil
}
