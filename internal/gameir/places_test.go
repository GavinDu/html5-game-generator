package gameir

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func journey(t *testing.T) *Document {
	t.Helper()
	data, err := os.ReadFile("../recipe/testdata/shells.ir.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := DecodeAndValidate(data)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// The capability is a whole contract: every part is checked, and none of
// it can be used without declaring it or declared without being used.
func TestPlacesAreCheckedAsOneContract(t *testing.T) {
	for want, breakIt := range map[string]func(*Document){
		"require the explore.places.v1": func(d *Document) {
			kept := d.Capabilities[:0]
			for _, c := range d.Capabilities {
				if c != CapabilityPlaces {
					kept = append(kept, c)
				}
			}
			d.Capabilities = kept
		},
		"no scene has places":         func(d *Document) { d.Scenes[0].Places = nil; dropEnter(d) },
		"duplicate place id":          func(d *Document) { d.Scenes[0].Places[1].ID = "p1a" },
		"box inside the world":        func(d *Document) { d.Scenes[0].Places[1].Bounds[0] = 5000 },
		"at least the 390x844 screen": func(d *Document) { d.Scenes[0].Places[0].Bounds[2] = 200 },
		"box inside its bounds":       func(d *Document) { d.Scenes[0].Places[0].Area[2] = 900 },
		"point inside its area":       func(d *Document) { d.Scenes[0].Places[0].Entry = []float64{1, 1} },
		"and 1 for the first place":   func(d *Document) { d.Scenes[0].Places[0].Step = 2 },
		"must name a place":           func(d *Document) { enter(d).Value = "moon" },
		"cannot be reached":           dropEnter,
		"drag_free control scheme":    func(d *Document) { d.Experience.Controls.Scheme = "drag_x" },
		"moveSpeed must be between":   func(d *Document) { d.Experience.Controls.MoveSpeed = 0 },
	} {
		doc := journey(t)
		breakIt(doc)
		if err := Validate(doc); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
	doc := journey(t)
	if got := strings.Join(RequiredCapabilities(doc), " "); !strings.Contains(got, CapabilityPlaces) || !strings.Contains(got, "fx.camera") {
		t.Errorf("requires %s", got)
	}
}

// The published schema knows a journey's fields.
func TestTheSchemaDescribesPlaces(t *testing.T) {
	data, err := os.ReadFile("../../schemas/game-ir-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema any
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"explore.places.v1"`, `"enter_place"`, `"explorer"`, `"moveSpeed"`, `"places"`} {
		if !strings.Contains(string(data), field) {
			t.Errorf("schema does not list %s", field)
		}
	}
}

func enter(d *Document) *Action {
	for i := range d.Rules {
		for j := range d.Rules[i].Actions {
			if d.Rules[i].Actions[j].Type == "enter_place" {
				return &d.Rules[i].Actions[j]
			}
		}
	}
	return nil
}

func dropEnter(d *Document) {
	for a := enter(d); a != nil; a = enter(d) {
		*a = Action{Type: "camera_shake", Value: 1}
	}
}
