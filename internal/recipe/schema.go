package recipe

import "strings"

// Schema returns the JSON Schema of a recipe, in the subset that model
// structured-output modes accept (object, string, integer, array, enum,
// required, additionalProperties). Numeric ranges are not expressed in the
// schema: Compile clamps them, so an out-of-range number still produces a
// playable game rather than a failed generation.
//
// sprites, when non-empty, restricts every sprite field to the element IDs
// of the creator's drawing (plus "" for procedural art), so the model
// cannot invent an image that does not exist.
func Schema(sprites []string) map[string]any {
	sprite := map[string]any{"type": "string", "description": "image ID from the creator's drawing; empty string for drawn-for-you art"}
	if len(sprites) > 0 {
		sprite["enum"] = append(append([]string{}, sprites...), "")
	}
	actor := func(desc string, points bool) map[string]any {
		props := map[string]any{
			"name":   map[string]any{"type": "string", "description": "short noun shown to players, e.g. \"penguin\""},
			"sprite": sprite,
		}
		required := []string{"name", "sprite"}
		if points {
			props["points"] = map[string]any{"type": "integer", "description": "score per catch, 1 to 5"}
			required = append(required, "points")
		}
		return map[string]any{
			"type": "object", "additionalProperties": false, "description": desc,
			"properties": props, "required": required,
		}
	}
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	var genres, styles []string
	for _, g := range genreList {
		genres = append(genres, g.ID+": "+g.Summary+" Suits styles "+strings.Join(g.Styles, ", ")+".")
	}
	for _, st := range styleList {
		styles = append(styles, st.ID+": "+st.Summary)
	}
	place := func(desc string) map[string]any {
		return map[string]any{
			"type": "object", "additionalProperties": false, "description": desc,
			"properties": map[string]any{
				"scene":  map[string]any{"type": "string", "enum": PlaceIDs},
				"keeper": actor("who the hero meets and helps here; leave out for the place's own", false),
			},
			"required": []string{"scene"},
		}
	}
	stop := place("a place on the way")
	stop["properties"].(map[string]any)["or"] = place("another place the player can choose instead; never for the first or the last")
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"description":          "A short mobile game. The genre decides how it is played, the style how it looks, and the goodies and hazards what happens.",
		"properties": map[string]any{
			"recipe":  map[string]any{"type": "string", "enum": []string{Version}},
			"title":   str("game title, at most 60 characters"),
			"pitch":   str("one sentence that sells the game"),
			"hero":    actor("the character the player moves", false),
			"goodies": map[string]any{"type": "array", "items": actor("something to catch", true), "description": "0 to 4 kinds of things to catch"},
			"hazards": map[string]any{"type": "array", "items": actor("something to avoid", false), "description": "0 to 3 kinds of things to dodge"},
			"goal":    map[string]any{"type": "integer", "description": "with goodies: how many to catch to win (5 to 30); hazards only: seconds to survive (15 to 90)"},
			"lives":   map[string]any{"type": "integer", "description": "hits allowed before losing, 1 to 5; 0 when there are no hazards"},
			"pace":    map[string]any{"type": "string", "enum": Paces},
			"controls": map[string]any{"type": "string", "enum": Controls,
				"description": "falling: drag slides the hero left and right, tap taps where the hero should go; the tap genre is always tap"},
			"genre": map[string]any{"type": "string", "enum": GenreIDs,
				"description": "how the game is played. " + strings.Join(genres, " ")},
			"style": map[string]any{"type": "string", "enum": StyleIDs,
				"description": "how the game looks; pick one the genre suits. " + strings.Join(styles, "; ")},
			"sky":      str("background color as #rrggbb, or empty"),
			"hint":     str("one line telling the player what to do, or empty for a default"),
			"winText":  str("short message when the player wins, or empty"),
			"loseText": str("short message when the player loses, or empty"),
			"risk": map[string]any{"type": "string", "enum": Risks,
				"description": "how hard hazards press. low: falling hazards are slower, fewer and later, with a pause after each hit; for young players or when hazards are only a side risk to catching. normal otherwise"},
			"progress": map[string]any{"type": "string", "enum": Progress,
				"description": "the picture that fills as a catch goal fills. rainbow: an arch colored in band by band. path: the hero runs along a track to an exit, leaving the first hazard behind; suits escapes, chases and journeys"},
			"scene": map[string]any{"type": "string", "enum": Scenes,
				"description": "the painted place behind play; sky suits anything"},
			"bonus": map[string]any{"type": "string", "enum": append([]string{""}, Bonuses...),
				"description": "a surprise that drops in now and then. golden: a star worth 5 points. heart: gives a life back (only with hazards). Empty for none"},
			"trail": map[string]any{"type": "array", "items": stop,
				"description": "adventure only: the 2 to 6 places the journey goes through, in order; leave out for the default journey"},
			"adventure": map[string]any{"type": "string", "enum": append([]string{""}, AdventureIDs...),
				"description": "adventure only: what there is to do in each place. " + adventureGuide() + " Leave out for friends"},
			"photos": map[string]any{"type": "array", "items": str("image ID of the creator's own picture of a place"),
				"description": "0 to 4 pictures that stand in for the painted scene; leave out unless the creator chose them"},
			"photo_names": map[string]any{"type": "array", "items": str("what the place in the photo is called, such as tower"),
				"description": "names for photos, in the same order"},
			"acts": map[string]any{"type": "array",
				"items": map[string]any{
					"type": "object", "additionalProperties": false, "description": "one stretch of the game",
					"properties": map[string]any{
						"speed": map[string]any{"type": "string", "enum": ActSpeeds},
						"rows": map[string]any{"type": "array", "items": str("one row, drawn left to right: o something to get, O a big one that counts three times, x trouble, . nothing"),
							"description": "5 to 10 rows in the order they come down"},
					},
					"required": []string{"speed", "rows"},
				},
				"description": "falling, tap and runner only: the level design, 2 to 4 acts that get faster. A row is 5 wide in falling, 4 in tap and 3 in runner; leave out for the genre's own"},
			"story": map[string]any{"type": "array", "items": str("one short line of the plot, at most 120 characters"),
				"description": "0 to 6 lines of plot shown one at a time while the game plays: the first at the start, the rest as the goal fills; winText ends the story. Keep every creator story beat word for word and in order"},
		},
		"required": []string{"recipe", "title", "pitch", "hero", "goodies", "hazards", "goal", "lives", "pace", "controls", "genre", "style", "sky", "hint", "winText", "loseText", "risk", "progress", "scene", "bonus", "story"},
	}
}

// adventureGuide says what each kind of adventure is, for whoever picks one.
func adventureGuide() string {
	var out []string
	for _, a := range adventureList {
		line := a.ID + ": " + lowerFirst(a.Blurb)
		if a.Hazards {
			line = strings.TrimSuffix(line, ".") + " (needs a hazard)."
		}
		out = append(out, line)
	}
	return strings.Join(out, " ")
}
