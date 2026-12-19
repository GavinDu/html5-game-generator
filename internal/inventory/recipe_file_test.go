package inventory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"doodlequest/internal/store"
)

// copyGameFolder copies one shipped inventory folder into a fresh root.
func copyGameFolder(t *testing.T, name string) (root, dir string) {
	t.Helper()
	root = t.TempDir()
	src := filepath.Join("..", "..", "inventory", name)
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		dst := filepath.Join(root, name, rel)
		if info.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return root, filepath.Join(root, name)
}

func TestLoadReadsAnOptionalRecipe(t *testing.T) {
	root, dir := copyGameFolder(t, "13ui1k")
	st := store.NewMemoryStore()
	if err := Load(st, root); err != nil {
		t.Fatal(err)
	}
	for _, g := range st.ListGames() {
		if g.Recipe != nil {
			t.Fatalf("%s has a recipe without a recipe.json", g.ID)
		}
	}

	recipeJSON := `{"recipe":"1","title":"Ribbon Sky","hero":{"name":"ribbon"},"goodies":[{"name":"star","points":1}],"genre":"tap"}`
	if err := os.WriteFile(filepath.Join(dir, RecipeFile), []byte(recipeJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	st = store.NewMemoryStore()
	if err := Load(st, root); err != nil {
		t.Fatal(err)
	}
	games := st.ListGames()
	if len(games) != 1 || games[0].Recipe == nil || games[0].Recipe.Genre != "tap" {
		t.Fatalf("loaded recipe = %+v", games[0].Recipe)
	}
}

func TestLoadRejectsABadRecipe(t *testing.T) {
	root, dir := copyGameFolder(t, "13ui1k")
	for name, body := range map[string]string{
		"unknown field": `{"recipe":"1","title":"X","hero":{"name":"a"},"goodies":[{"name":"b"}],"speed":3}`,
		"fails check":   `{"recipe":"1","title":"X","hero":{"name":"a"}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, RecipeFile), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		err := Load(store.NewMemoryStore(), root)
		if err == nil || !strings.Contains(err.Error(), RecipeFile) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}
