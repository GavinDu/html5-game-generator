package gameir

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRequiredCapabilitiesComeFromContent(t *testing.T) {
	ptr := func(f float64) *float64 { return &f }
	d := &Document{
		IRVersion: Version12,
		Assets:    []Asset{{ID: "a", Kind: "image"}, {ID: "s", Kind: "audio"}},
		Scenes: []Scene{{
			ID:     "main",
			Layers: []Layer{{ID: "sky"}},
			Joints: []Joint{{ID: "j"}},
			Entities: []Entity{
				{ID: "hero", AssetID: "a", Physics: &Physics{Body: "dynamic"}, Character: &Character{}},
				{ID: "label", Kind: "text"},
				{ID: "box", Render: &Render{Shape: &Shape{Type: "rect"}, Filters: []Filter{{Type: "blur", Value: ptr(1)}}}},
			},
			Templates: []Entity{{ID: "spark", Components: []string{"tween", "animation"}}},
			Emitters:  []ParticleEmitter{{}},
		}},
		InputBindings: []InputBinding{{Action: "go", Input: "tap"}, {Action: "left", Input: "keyboard"}},
		Rules:         []Rule{{ID: "r", Actions: []Action{{Type: "camera_shake"}, {Type: "play_sound"}}}},
		Experience:    &Experience{},
	}
	want := []string{"audio", "fx.camera", "fx.emitters", "fx.tween", "input.keyboard", "input.pointer",
		"physics.bodies", "physics.character_controller", "physics.colliders", "physics.joints",
		"render.animation", "render.filters", "render.parallax", "render.particles", "render.shape",
		"render.sprite", "render.text", "shell.v1"}
	if got := RequiredCapabilities(d); !reflect.DeepEqual(got, want) {
		t.Fatalf("required = %v\nwant       %v", got, want)
	}
	for _, c := range want {
		if !has(capabilityKinds, c) {
			t.Fatalf("required capability %q is not in the declared vocabulary", c)
		}
	}
}

func TestDeclareRequiredCapabilitiesKeepsDeclaredOrderAndAddsTheRest(t *testing.T) {
	d := &Document{
		Capabilities:  []string{"shell.v1", "physics.joints"},
		Scenes:        []Scene{{Entities: []Entity{{ID: "hero", AssetID: "a"}}}},
		InputBindings: []InputBinding{{Input: "drag"}},
		Experience:    &Experience{},
	}
	if got := UndeclaredCapabilities(d); !reflect.DeepEqual(got, []string{"input.pointer", "render.sprite"}) {
		t.Fatalf("undeclared = %v", got)
	}
	DeclareRequiredCapabilities(d)
	if got := d.Capabilities; !reflect.DeepEqual(got, []string{"shell.v1", "physics.joints", "input.pointer", "render.sprite"}) {
		t.Fatalf("declared = %v", got)
	}
	if missing := UndeclaredCapabilities(d); len(missing) != 0 {
		t.Fatalf("still undeclared: %v", missing)
	}
	// Declaring twice changes nothing.
	DeclareRequiredCapabilities(d)
	if len(d.Capabilities) != 4 {
		t.Fatalf("second call changed the list: %v", d.Capabilities)
	}
}

// Every shipped sample stays valid once its missing capabilities are
// declared, and the completed list stays within the declared vocabulary
// and limit.
func TestShippedSamplesValidateWithEveryRequiredCapabilityDeclared(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "inventory", "*", "game-ir.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no inventory IR: %v", err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		d, err := DecodeAndValidate(raw)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		DeclareRequiredCapabilities(d)
		if err := Validate(d); err != nil {
			t.Fatalf("%s with required capabilities declared: %v", f, err)
		}
		if strings.Join(UndeclaredCapabilities(d), ",") != "" {
			t.Fatalf("%s still has undeclared capabilities", f)
		}
	}
}
