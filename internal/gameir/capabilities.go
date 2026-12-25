package gameir

import "sort"

// RequiredCapabilities lists the runtime capabilities a document actually
// uses, derived from its content rather than from what it declares. A
// host that lacks one of them cannot run the game faithfully and must
// refuse it before the first frame instead of silently skipping a part.
func RequiredCapabilities(d *Document) []string {
	if d == nil {
		return nil
	}
	need := map[string]bool{}
	for _, a := range d.Assets {
		if a.Kind == "audio" {
			need["audio"] = true
		}
	}
	entity := func(e *Entity) {
		for _, c := range e.Components {
			switch c {
			case "animation":
				need["render.animation"] = true
			case "physics_body":
				need["physics.bodies"] = true
			case "character_controller":
				need["physics.character_controller"] = true
			case "particles":
				need["render.particles"] = true
			case "tween":
				need["fx.tween"] = true
			case "filter":
				need["render.filters"] = true
			}
		}
		if e.AssetID != "" {
			need["render.sprite"] = true
		}
		if e.Kind == "text" {
			need["render.text"] = true
		}
		if r := e.Render; r != nil {
			if r.Animation != nil {
				need["render.animation"] = true
			}
			if r.Shape != nil {
				need["render.shape"] = true
			}
			if r.Text != nil {
				need["render.text"] = true
			}
			if len(r.Filters) > 0 {
				need["render.filters"] = true
			}
			if r.Particles != nil {
				need["render.particles"] = true
			}
		}
		if e.Physics != nil {
			need["physics.bodies"] = true
			need["physics.colliders"] = true
		}
		if e.Character != nil {
			need["physics.character_controller"] = true
		}
		if len(e.Tweens) > 0 {
			need["fx.tween"] = true
		}
	}
	for si := range d.Scenes {
		s := &d.Scenes[si]
		if len(s.Layers) > 0 {
			need["render.parallax"] = true
		}
		if len(s.Places) > 0 {
			need[CapabilityPlaces] = true
			need["fx.camera"] = true
		}
		if len(s.Joints) > 0 {
			need["physics.joints"] = true
		}
		if len(s.Emitters) > 0 {
			need["render.particles"] = true
			need["fx.emitters"] = true
		}
		for i := range s.Entities {
			entity(&s.Entities[i])
		}
		for i := range s.Templates {
			entity(&s.Templates[i])
		}
	}
	for _, b := range d.InputBindings {
		switch b.Input {
		case "keyboard":
			need["input.keyboard"] = true
		case "tap", "drag":
			need["input.pointer"] = true
		}
	}
	for _, r := range d.Rules {
		for _, a := range r.Actions {
			switch a.Type {
			case "play_sound":
				need["audio"] = true
			case "camera_shake", "camera_follow":
				need["fx.camera"] = true
			case "emit_particles":
				need["fx.emitters"] = true
			case "scale_entity":
				need[CapabilityScale] = true
			}
		}
	}
	if d.Experience != nil {
		need["shell.v1"] = true
		if d.Experience.Controls.MovementAxes != "" {
			need["input.movement_axes.v1"] = true
		}
	}
	out := make([]string, 0, len(need))
	for c := range need {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// UndeclaredCapabilities lists the required capabilities a document does
// not declare.
func UndeclaredCapabilities(d *Document) []string {
	declared := map[string]bool{}
	for _, c := range d.Capabilities {
		declared[c] = true
	}
	var missing []string
	for _, c := range RequiredCapabilities(d) {
		if !declared[c] {
			missing = append(missing, c)
		}
	}
	return missing
}

// DeclareRequiredCapabilities adds every required capability the document
// does not declare yet, after the ones it declares, in name order, so a
// published package names everything a host must support to run it.
func DeclareRequiredCapabilities(d *Document) {
	if d == nil {
		return
	}
	d.Capabilities = append(d.Capabilities, UndeclaredCapabilities(d)...)
}
