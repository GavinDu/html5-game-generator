package gameir

import (
	"fmt"
	"strings"
)

// CapabilityPlaces is the versioned contract for a journey: one world made
// of places, with the camera and the hero kept inside the place they are
// in, a hero who walks to where the player points, and an action that
// takes the hero to another place without ending the run.
//
// It is one capability because its parts mean nothing alone: a world
// bigger than the screen needs a camera that knows where to stop, touches
// read in world space, and a way on. Documents without it keep the exact
// movement and camera behavior they were published with.
const CapabilityPlaces = "explore.places.v1"

// MaxPlaces bounds the places of one scene.
const MaxPlaces = 16

// Place is one stop of a journey. Coordinates are world pixels.
type Place struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	// Step is the place's position along the journey, from 1. Places the
	// player chooses between share one.
	Step int `json:"step"`
	// Bounds is what the camera may show: x, y, width, height.
	Bounds []float64 `json:"bounds"`
	// Area is where the hero may go, inside Bounds; absent, all of it.
	Area []float64 `json:"area,omitempty"`
	// Entry is where the hero arrives.
	Entry []float64 `json:"entry"`
}

// validatePlaces checks the places of every scene, and that nothing uses
// them without declaring the capability.
func validatePlaces(d *Document) error {
	declared := false
	for _, c := range d.Capabilities {
		declared = declared || c == CapabilityPlaces
	}
	places := map[string]bool{}
	used := false
	for _, s := range d.Scenes {
		if len(s.Places) == 0 {
			continue
		}
		used = true
		if len(s.Places) > MaxPlaces {
			return fmt.Errorf("scene %q place limit exceeded: %d > %d", s.ID, len(s.Places), MaxPlaces)
		}
		if len(s.WorldSize) != 2 {
			return fmt.Errorf("scene %q has places and needs a worldSize", s.ID)
		}
		world := []float64{0, 0, s.WorldSize[0], s.WorldSize[1]}
		viewW, viewH := 390.0, 844.0
		if d.Game.Orientation == "landscape" {
			viewW, viewH = viewH, viewW
		}
		player := false
		for _, e := range s.Entities {
			player = player || e.Kind == "player"
		}
		if !player {
			return fmt.Errorf("scene %q has places and needs a player", s.ID)
		}
		for i, p := range s.Places {
			if !validID(p.ID) || places[p.ID] {
				return fmt.Errorf("scene %q has invalid or duplicate place id %q", s.ID, p.ID)
			}
			places[p.ID] = true
			if len(p.Name) > 60 {
				return fmt.Errorf("place %q name exceeds 60 characters", p.ID)
			}
			if p.Step < 1 || p.Step > MaxPlaces || i == 0 && p.Step != 1 {
				return fmt.Errorf("place %q step must be 1 to %d, and 1 for the first place", p.ID, MaxPlaces)
			}
			if !validBox(p.Bounds) || !insideBox(p.Bounds, world) {
				return fmt.Errorf("place %q bounds must be a box inside the world", p.ID)
			}
			if p.Bounds[2] < viewW || p.Bounds[3] < viewH {
				return fmt.Errorf("place %q bounds must be at least the %gx%g screen", p.ID, viewW, viewH)
			}
			area := p.Bounds
			if len(p.Area) != 0 {
				if area = p.Area; !validBox(area) || !insideBox(area, p.Bounds) {
					return fmt.Errorf("place %q area must be a box inside its bounds", p.ID)
				}
			}
			if len(p.Entry) != 2 || !insideBox([]float64{p.Entry[0], p.Entry[1], 0, 0}, area) {
				return fmt.Errorf("place %q entry must be a point inside its area", p.ID)
			}
		}
	}
	reached := map[string]bool{}
	for _, r := range d.Rules {
		for _, a := range r.Actions {
			if a.Type != "enter_place" {
				continue
			}
			id, ok := a.Value.(string)
			if !ok || !places[id] {
				return fmt.Errorf("rule %q enter_place value must name a place", r.ID)
			}
			reached[id] = true
		}
	}
	if used && !declared {
		return fmt.Errorf("places require the %s capability", CapabilityPlaces)
	}
	if !used && declared {
		return fmt.Errorf("%s is declared but no scene has places", CapabilityPlaces)
	}
	for _, s := range d.Scenes {
		for i, p := range s.Places {
			if i > 0 && !reached[p.ID] {
				return fmt.Errorf("place %q cannot be reached: no rule enters it", p.ID)
			}
		}
	}
	speed := 0.0
	if d.Experience != nil {
		speed = d.Experience.Controls.MoveSpeed
	}
	if !used {
		if speed != 0 {
			return fmt.Errorf("experience.controls.moveSpeed requires the %s capability", CapabilityPlaces)
		}
		return nil
	}
	if d.IRVersion != Version12 || d.Experience == nil {
		return fmt.Errorf("%s requires Game IR 1.2 with an experience", CapabilityPlaces)
	}
	if d.Experience.Controls.Scheme != "drag_free" {
		return fmt.Errorf("%s requires the drag_free control scheme, not %q", CapabilityPlaces, strings.TrimSpace(d.Experience.Controls.Scheme))
	}
	if !finite(speed) || speed < 60 || speed > 1000 {
		return fmt.Errorf("experience.controls.moveSpeed must be between 60 and 1000 with %s", CapabilityPlaces)
	}
	return nil
}

func validBox(b []float64) bool {
	if len(b) != 4 {
		return false
	}
	for _, v := range b {
		if !finite(v) || abs(v) > 100000 {
			return false
		}
	}
	return b[2] > 0 && b[3] > 0
}

func insideBox(b, outer []float64) bool {
	for _, v := range b {
		if !finite(v) {
			return false
		}
	}
	return b[0] >= outer[0] && b[1] >= outer[1] && b[0]+b[2] <= outer[0]+outer[2] && b[1]+b[3] <= outer[1]+outer[3]
}
