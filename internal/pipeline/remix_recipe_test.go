package pipeline

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/store"
)

// publishRecipeParent publishes goodDodger as a ready game and returns it.
func publishRecipeParent(t *testing.T, st store.Store, r *Runner) *model.Game {
	t.Helper()
	parent := &model.Game{ID: "rparent1", OwnerID: "creator", Status: model.GameGenerating, Elements: drawnElements(), Visibility: model.VisibilityPublic}
	st.CreateGame(parent)
	st.PutArtifact(parent.ID, SourceArtifact, paperDrawing(), "image/png")
	job := r.CreateAndStartWith(parent, parent.Elements, "bear game", nil, StartOptions{AutoConfirm: true})
	waitPipelineStatus(t, st, job.ID, model.JobDone)
	got, _ := st.GetGame(parent.ID)
	return got
}

func startRemix(st store.Store, r *Runner, parent *model.Game, id string, opts StartOptions) *model.Job {
	child := &model.Game{ID: id, OwnerID: "remixer", ParentGameID: parent.ID, Status: model.GameGenerating, Elements: parent.Elements}
	st.CreateGame(child)
	opts.AutoConfirm = true
	return r.CreateAndStartWith(child, child.Elements, parent.Intent, nil, opts)
}

func irTags(g *model.Game) []string { return g.GameIR.Metadata.Tags }

// A published recipe game keeps its recipe, so a remix can start from it.
func TestPublishKeepsTheRecipe(t *testing.T) {
	st := store.NewMemoryStore()
	r := NewRunner(st)
	r.ConfigureCreative("fake", nil, &scriptedSpecifier{designs: []*model.DesignDoc{goodDodger()}})
	parent := publishRecipeParent(t, st, r)
	if parent.Recipe == nil || parent.Recipe.Title != "Bear Beats the Rain" || len(parent.Recipe.Hazards) != 1 {
		t.Fatalf("published game recipe = %+v", parent.Recipe)
	}
}

// A remix of a game that kept its recipe can change how it plays: here a
// falling dodge game becomes a fast tap game. It reuses the parent's
// published art (credited as the creator's drawing), records its lineage
// and keeps its own recipe for the next remix.
func TestRecipeRemixChangesGameplay(t *testing.T) {
	st := store.NewMemoryStore()
	r := NewRunner(st)
	r.ConfigureCreative("fake", nil, &scriptedSpecifier{designs: []*model.DesignDoc{goodDodger()}})
	parent := publishRecipeParent(t, st, r)

	was := *parent.Recipe
	job := startRemix(st, r, parent, "rchild1", StartOptions{Genre: "tap", RecipeChanges: &model.RecipeChanges{Pace: "fast", Goal: 20}})
	waitPipelineStatus(t, st, job.ID, model.JobDone)
	child, _ := st.GetGame("rchild1")

	if child.Recipe == nil || child.Recipe.Genre != "tap" || child.Recipe.Pace != "fast" || child.Recipe.Goal != 20 {
		t.Fatalf("remix recipe = %+v", child.Recipe)
	}
	if !strings.HasPrefix(child.Title, "Remix: ") {
		t.Fatalf("remix title = %q", child.Title)
	}
	tags := irTags(child)
	if !slices.Contains(tags, "genre:tap") || !slices.Contains(tags, "mechanic:whack") || !slices.Contains(tags, "remix") {
		t.Fatalf("remix IR tags = %v", tags)
	}
	if child.GameIR.Metadata.ParentGameID != parent.ID || child.GameIR.Metadata.ParentVersion != parent.Manifest.Version {
		t.Fatalf("remix lineage = %+v", child.GameIR.Metadata)
	}
	if exp := child.GameIR.Experience; exp == nil || exp.Objective.Target != 20 {
		t.Fatalf("remix objective = %+v", child.GameIR.Experience)
	}
	parentHero, _, _ := st.GetArtifact(parent.ID, "sprites/el_1.png")
	childHero, _, ok := st.GetArtifact(child.ID, "sprites/el_1.png")
	if !ok || !bytes.Equal(parentHero, childHero) {
		t.Fatal("the remix did not reuse the parent's published hero sprite")
	}
	credited := false
	for _, s := range child.Manifest.Assets.Sprites {
		if s.ID == "el_1" && s.Source == "user_drawing" {
			credited = true
		}
	}
	if !credited {
		t.Fatalf("remix manifest no longer credits the drawn hero: %+v", child.Manifest.Assets.Sprites)
	}
	if _, _, ok := st.GetArtifact(child.ID, SourceArtifact); ok {
		t.Fatal("a remix must not receive the parent's private source drawing")
	}
	if parent.Recipe.Genre != "" || parent.Recipe.Goal != was.Goal {
		t.Fatalf("remixing changed the parent's recipe: %+v", parent.Recipe)
	}
	if p, _ := st.GetGame(parent.ID); p.Recipe.Genre != "" || p.Recipe.Pace != "" {
		t.Fatalf("remixing changed the stored parent recipe: %+v", p.Recipe)
	}
}

// A remix with no changes still compiles the parent's recipe, and a remix
// of that remix still works.
func TestRecipeRemixOfARemix(t *testing.T) {
	st := store.NewMemoryStore()
	r := NewRunner(st)
	r.ConfigureCreative("fake", nil, &scriptedSpecifier{designs: []*model.DesignDoc{goodDodger()}})
	parent := publishRecipeParent(t, st, r)
	waitPipelineStatus(t, st, startRemix(st, r, parent, "rchild2", StartOptions{}).ID, model.JobDone)
	first, _ := st.GetGame("rchild2")
	waitPipelineStatus(t, st, startRemix(st, r, first, "rchild3", StartOptions{RecipeChanges: &model.RecipeChanges{Lives: 5}}).ID, model.JobDone)
	second, _ := st.GetGame("rchild3")
	if second.Recipe == nil || second.Recipe.Lives != 5 {
		t.Fatalf("second remix recipe = %+v", second.Recipe)
	}
	if strings.Count(second.Title, "Remix: ") != 1 {
		t.Fatalf("second remix title = %q", second.Title)
	}
	if second.GameIR.Metadata.ParentGameID != first.ID {
		t.Fatalf("second remix parent = %q", second.GameIR.Metadata.ParentGameID)
	}
}

// A change that cannot make a playable game fails SPEC; nothing publishes.
func TestRecipeRemixRefusesUnplayableChanges(t *testing.T) {
	st := store.NewMemoryStore()
	r := NewRunner(st)
	survive := withRecipe(goodDodger(), func(rc *recipe.Recipe) { rc.Goodies = nil })
	r.ConfigureCreative("fake", nil, &scriptedSpecifier{designs: []*model.DesignDoc{survive}})
	parent := publishRecipeParent(t, st, r)

	edited := RemixRecipe(parent.Recipe, parent.Title, "tap", "", nil)
	if p := RemixRecipeProblems(edited, parent.Elements, "check"); len(p) == 0 {
		t.Fatal("a tap remix of a game with nothing to tap passed the oracle")
	}
	job := waitPipelineStatus(t, st, startRemix(st, r, parent, "rchild4", StartOptions{Genre: "tap"}).ID, model.JobFailed)
	if !strings.Contains(job.Error, "remix changes do not make a playable game") {
		t.Fatalf("job error = %q", job.Error)
	}
	if g, _ := st.GetGame("rchild4"); g.Status == model.GameReady {
		t.Fatal("an unplayable remix was published")
	}
}

// A parent made before recipes were kept still remixes by copying its IR.
func TestRemixWithoutParentRecipeKeepsParentIR(t *testing.T) {
	st := store.NewMemoryStore()
	r := NewRunner(st)
	r.ConfigureCreative("fake", nil, &scriptedSpecifier{designs: []*model.DesignDoc{goodDodger()}})
	parent := publishRecipeParent(t, st, r)
	parent.Recipe = nil
	st.UpdateGame(parent)

	waitPipelineStatus(t, st, startRemix(st, r, parent, "rchild5", StartOptions{Genre: "tap"}).ID, model.JobDone)
	child, _ := st.GetGame("rchild5")
	if child.Recipe != nil {
		t.Fatalf("a copied-IR remix has a recipe: %+v", child.Recipe)
	}
	if slices.Contains(irTags(child), "genre:tap") {
		t.Fatal("a remix without a parent recipe changed its genre")
	}
}

func TestRemixRecipeTitleAndClone(t *testing.T) {
	parent := goodDodger().Recipe
	got := RemixRecipe(parent, strings.Repeat("Long title ", 10), "", "", &model.RecipeChanges{Risk: "low"})
	if !strings.HasPrefix(got.Title, "Remix: Long title") || len([]rune(got.Title)) > 60 {
		t.Fatalf("title = %q", got.Title)
	}
	if got.Risk != "low" || parent.Risk != "" {
		t.Fatalf("risk child=%q parent=%q", got.Risk, parent.Risk)
	}
	got.Goodies[0].Name = "moon"
	if parent.Goodies[0].Name != "star" {
		t.Fatal("RemixRecipe shares actor slices with the parent")
	}
}
