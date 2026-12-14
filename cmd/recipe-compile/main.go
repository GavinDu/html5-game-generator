// Command recipe-compile lowers a Game Recipe to Game IR 1.2.
//
//	go run ./cmd/recipe-compile -id my-game < game.recipe.json > game-ir.json
//
// Problems are printed one per line on stderr, all at once, and the exit
// code is 1; the output is never partial IR. -schema prints the recipe's
// structured-output JSON Schema instead.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"doodlequest/internal/gameir"
	"doodlequest/internal/recipe"
	"doodlequest/internal/validator"
)

func main() {
	id := flag.String("id", "recipe-game", "game id written into the IR")
	drawn := flag.String("drawn", "", "comma-separated sprite IDs cut out of the creator's drawing")
	schema := flag.Bool("schema", false, "print the recipe JSON Schema and exit")
	flag.Parse()
	if *schema {
		write(recipe.Schema(nil))
		return
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		fail(err.Error())
	}
	r, err := recipe.Decode(data)
	if err != nil {
		fail(err.Error())
	}
	if problems := r.Check(); len(problems) > 0 {
		fail(problems...)
	}
	opts := recipe.Options{GameID: *id, Drawn: map[string]bool{}}
	for _, s := range strings.Split(*drawn, ",") {
		if s = strings.TrimSpace(s); s != "" {
			opts.Drawn[s] = true
		}
	}
	res, err := recipe.Compile(r, opts)
	if err != nil {
		fail(err.Error())
	}
	if err := gameir.Validate(res.IR); err != nil {
		fail("compiled IR is invalid (compiler bug): " + err.Error())
	}
	if problems := validator.ExperienceProblems(res.IR); len(problems) > 0 {
		fail(append([]string{"compiled IR fails experience checks (compiler bug):"}, problems...)...)
	}
	write(res.IR)
}

func write(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fail(err.Error())
	}
}

func fail(lines ...string) {
	for _, l := range lines {
		fmt.Fprintln(os.Stderr, l)
	}
	os.Exit(1)
}
