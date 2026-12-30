package pipeline

import (
	"encoding/json"
	"hash/fnv"
	"log"

	"doodlequest/internal/creative"
	"doodlequest/internal/gameir"
	"doodlequest/internal/model"
	"doodlequest/internal/rules"
)

// RulesArtifact is where a game's outcome of the rules is kept: what was
// found, and what is left. It is never declared in Game IR, so delivery
// endpoints cannot serve it.
const RulesArtifact = "rules.json"

// ConfigureJudge installs a language model to say how large the things are
// that no list knows (rules.Unknown). There is none unless this is called,
// and nil takes it away again. Call before serving.
func (r *Runner) ConfigureJudge(j rules.Judge) { r.judge = j }

// keepRules holds a finished game to the rules before anybody can play it,
// and keeps what they did. The pictures of a game copied from an older parent
// are left as its author published them; the player fits them.
func (r *Runner) keepRules(gameID string, ir *gameir.Document, compiled bool) {
	if !compiled {
		return
	}
	types := map[string]string{}
	for _, a := range ir.Assets {
		types[a.URI] = a.MIMEType
	}
	out := rules.Keep(ir, func(uri string) ([]byte, bool) {
		data, _, ok := r.store.GetArtifact(gameID, uri)
		return data, ok
	}, func(uri string, data []byte) {
		r.store.PutArtifact(gameID, uri, data, types[uri])
	}, r.judge)
	if len(out.Left) > 0 {
		log.Printf("rules: %s: %s", gameID, out)
		for _, f := range out.Left {
			log.Printf("rules: %s: left: %s", gameID, f)
		}
	}
	if data, err := json.Marshal(out); err == nil {
		r.store.PutArtifact(gameID, RulesArtifact, data, "application/json")
	}
}

// fairLevel draws a design another level when nobody could win the one it
// has, or somebody who does nothing would.
func fairLevel(d *model.DesignDoc, req creative.SpecRequest, gameID string) {
	for try := int64(1); try <= 3 && d != nil && len(rules.Played(d.Recipe)) > 0; try++ {
		seed := fnv.New64a()
		seed.Write([]byte(gameID))
		d.Recipe.Acts = nil
		creative.OwnLevel(d, req, int64(seed.Sum64()>>8)+try*1000)
	}
}
