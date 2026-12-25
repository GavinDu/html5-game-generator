// Package designer reads, from settings, which model designs games and how
// much it does for each (docs/GAME_DESIGNER.md), and installs it. A server
// with none of these settings behaves as it did without this package.
package designer

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"doodlequest/internal/creative"
	"doodlequest/internal/llm/compat"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/playlab"
)

// Defaults: one request of three designs, against six levels the rules draw
// for nothing.
const (
	DefaultDesigns = 3
	DefaultRounds  = 1
	DefaultDrawn   = 6
)

// Handles reports whether a DQ_LLM_PROVIDER is an OpenAI-compatible one.
func Handles(provider string) bool {
	provider = strings.ToLower(strings.TrimSpace(provider))
	for _, n := range compat.ProviderNames {
		if n == provider {
			return true
		}
	}
	return false
}

// Install reads the settings and configures the runner, and says in a line
// what it did.
//
//	DQ_LLM_PROVIDER  openai-compatible (or gateway): the model behind DQ_LLM_BASE_URL
//	DQ_LLM_DESIGNS   designs a request, 0 to 4; 0 asks only for names and words
//	DQ_LLM_ROUNDS    requests a game, 1 to 3; each further one improves on the best
//	DQ_PLAY_LAB      on | off: test players play every design (needs Node); on with a designer
//	DQ_LEVELS        levels the rules draw themselves and have played, 0 to 8
//	DQ_DESIGN_TIMEOUT  longest a game's designing may take, default 8m
func Install(runner *pipeline.Runner, getenv func(string) string) (string, error) {
	env := func(k string) string { return strings.TrimSpace(getenv(k)) }
	count := func(k string, otherwise, least, most int) (int, error) {
		s := env(k)
		if s == "" {
			return otherwise, nil
		}
		n, err := strconv.Atoi(s)
		if err != nil || n < least || n > most {
			return 0, fmt.Errorf("%s %q must be a number from %d to %d", k, s, least, most)
		}
		return n, nil
	}
	designs, err := count("DQ_LLM_DESIGNS", DefaultDesigns, 0, creative.MaxDesigns)
	if err != nil {
		return "", err
	}
	o := pipeline.DesignOptions{Count: designs}
	if o.Rounds, err = count("DQ_LLM_ROUNDS", DefaultRounds, 1, 3); err != nil {
		return "", err
	}
	if o.Drawn, err = count("DQ_LEVELS", DefaultDrawn, 0, 8); err != nil {
		return "", err
	}
	if s := env("DQ_DESIGN_TIMEOUT"); s != "" {
		if o.Timeout, err = time.ParseDuration(s); err != nil || o.Timeout <= 0 {
			return "", fmt.Errorf("DQ_DESIGN_TIMEOUT %q is not a duration such as 8m", s)
		}
	}

	var client *compat.Client
	if Handles(env("DQ_LLM_PROVIDER")) {
		if client, err = compat.FromEnv(getenv); err != nil {
			return "", err
		}
	}
	lab := playlab.Lab{Node: env("DQ_PLAY_LAB_NODE")}
	said := ""
	switch wish := strings.ToLower(env("DQ_PLAY_LAB")); {
	case wish == "on" || wish == "" && client != nil && designs > 0:
		if err := lab.Ready(); err != nil {
			if wish == "on" {
				return "", fmt.Errorf("DQ_PLAY_LAB is on, but %w", err)
			}
			said = "; designs are compared on paper, because " + err.Error()
		} else {
			o.Play = lab.Play
			lab.Seed = 100
			o.Again = lab.Play
			said = fmt.Sprintf("; test players play each one, and %d levels drawn by rule", o.Drawn)
		}
	case wish != "" && wish != "off":
		return "", fmt.Errorf("DQ_PLAY_LAB %q must be on or off", wish)
	}

	if client == nil {
		if o.Play == nil || o.Drawn == 0 {
			return "designer: off", nil
		}
		runner.ConfigureDesigner("", nil, o)
		return "designer: no model" + said, nil
	}
	if designs == 0 {
		runner.ConfigureGapFiller(client.Name(), client, o.Timeout)
		return "designer: names and words only, by " + client.Name(), nil
	}
	runner.ConfigureDesigner(client.Name(), client, o)
	return fmt.Sprintf("designer: %s, %d designs a request, up to %d request(s) a game", client.Name(), designs, o.Rounds) + said, nil
}
