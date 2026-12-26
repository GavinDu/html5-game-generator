# The game designer: any OpenAI-compatible model, inside the rules

Rules make every game ([the guided flow](GUIDED_FLOW.md)). A designer may
then try to make a better one: it draws the level, tells the story and picks
what the creator left open, several times over. Test players play every
design and the rules' own game, and the best is kept.

```
answers ─► rules' own game ──────────────┐
             ├─ levels drawn by rule ────┼─► checks ─► test players ─► the first three
             └─ the model's designs ─────┘   (mend)     play them all    are played again ─► kept
```

The rules stay in charge:

- A design is written in the [recipe](GAME_RECIPE_V1.md)'s own format and has
  to pass every check a game passes. What the creator answered is not open.
- The rules' own game is always a candidate, so a model that is down, slow,
  wrong or refused costs nobody their game.
- Its words are filtered for young children and may hold no address.

## Turning it on

Off unless set. Nothing here changes a server without these settings.

| Setting | Meaning |
|---|---|
| `DQ_LLM_PROVIDER` | `openai-compatible` (or `openai` or `gateway`, the same) |
| `DQ_LLM_BASE_URL` | the API's address up to `/v1`, such as `http://127.0.0.1:8080/v1`. Anything but this computer needs `https` |
| `DQ_LLM_MODEL` | the model to ask for, default `auto` |
| `DQ_LLM_API_KEY` | the key, when the API wants one. Set it where the server runs, never in the repository. `OPENAI_API_KEY` is never read |
| `DQ_LLM_RESPONSE_FORMAT` | `none` (default), `json_object` or `json_schema`. Ollama, LM Studio, llama.cpp, vLLM and OpenAI can hold an answer to a schema; a gateway in front of a chat product refuses the setting |
| `DQ_LLM_DESIGNS` | designs a request, 0 to 4, default 3. 0 asks only for names and words, as [gap filling](GUIDED_FLOW.md#what-a-model-may-do) does |
| `DQ_LLM_ROUNDS` | requests a game, 1 to 3, default 1. Each further one shows the best design and what playing it showed |
| `DQ_LLM_TIMEOUT` | longest one answer may take, default `6m`. `DQ_LLM_TIMEOUT_SECONDS` works too |
| `DQ_LLM_MAX_PROMPT_BYTES` | default 32000 |
| `DQ_LLM_PICTURES` | `on` (or `DQ_LLM_IMAGES=true`) when the model reads pictures; off, a thing known only from its picture keeps the rules' name |
| `DQ_PLAY_LAB` | `on` or `off`. On with a designer. `on` without one has the rules' own drawn levels played, with no model |
| `DQ_LEVELS` | levels the rules draw for each game, 0 to 8, default 6 |
| `DQ_DESIGN_TIMEOUT` | longest a game's designing may take, playing included, default `8m` |

The play lab needs Node and nothing else: no browser, no packages.

### With a model on your own computer

Ollama, LM Studio, llama.cpp and the like serve this API themselves. The
model and the generator have to run on the same computer, or the model behind
`https`.

```
# Ollama's own context is too small for a request and its answer.
OLLAMA_CONTEXT_LENGTH=16384 ollama serve

export DQ_LLM_PROVIDER=openai-compatible
export DQ_LLM_BASE_URL=http://127.0.0.1:11434/v1   # LM Studio: http://127.0.0.1:1234/v1
export DQ_LLM_MODEL=<the model's name there>
export DQ_LLM_RESPONSE_FORMAT=json_schema          # these servers enforce it; leave out for a gateway
export DQ_LLM_TIMEOUT=10m                          # a small computer is slow

go run ./cmd/design-lab -from model -only cat-fish -drawn 0 -out /tmp/first   # one game: does it answer, can it be used
go run ./cmd/design-lab -from model -drawn 6 -out /tmp/dev                    # the practice set, against the rules' levels
go run ./cmd/server                                                           # the server, with the model as its designer
```

A gateway is the same with its own address. `DQ_LLM_MODEL=auto` lets it pick,
and one that shares requests out may answer each from another AI: always name
`provider/model` for a run whose scores are to say something about one. One in
front of a chat product is bound by that product's terms and its daily cap.

A gateway that reaches ChatGPT through OpenAI's own sign-in for apps
(`transport: chatgpt_oauth` in Chat-Gateway) needs
`DQ_LLM_MODEL=chatgpt/chatgpt`; the gateway's `oauth_model` picks the model
behind it. That connection ends any answer after 150 seconds, whatever the
timeouts say, so start with `-designs 1`. Every request counts toward the
plan of whoever signed in, and the setting is for the whole gateway: whatever
else asks it for ChatGPT goes the same way. This way is checked against its code and a
stand-in only, not yet with an account.

A server that asks a gateway on your own computer or through a tunnel should
run with `DQ_LISTEN_HOST=127.0.0.1`. Otherwise it listens on every network
interface, a Replit workspace may put that port on the internet, and strangers
could use up the gateway by making games.

## What the adapter expects of an API

`internal/llm/compat` uses the least an OpenAI-compatible API can offer, so
it works with a gateway in front of a chat product as well as with a model
server.

- It sends `model` and `messages`, never a temperature or another setting that
  some refuse, and a response format only when `DQ_LLM_RESPONSE_FORMAT` says so.
- JSON is asked for in words and read out of whatever comes back: a code
  fence, a sentence or thinking before it, a reference line after it, a
  comma too many. Of an answer cut off, the designs that are whole are used.
- One request at a time. A busy answer (429, 503) is waited for once. A
  refusal is final. An answer that may have been delivered (424), or that
  broke behind the gateway (502), is never asked for again. A blocked
  provider, a used-up plan and a daily cap are left alone for 30 minutes, or
  for as long as the answer says. The design lab stops there and says so.
- When none of the designs can be used the model hears once what was wrong,
  so a game costs at most two requests a round.

Small slips are mended without asking (`Recipe.MendActs`): a row a place
short, too many things, trouble before the player has moved, a last act that
is not faster, a closed way through.

## Drawing a level

`acts` in a recipe is the level, row by row, as it will look:

```json
"acts": [
  {"speed": "gentle", "rows": ["..o..", ".o...", "o..x.", ".x..O", "...o."]},
  {"speed": "quick",  "rows": ["x.O.x", ".o.x.", "o..x.", ".x.o.", "x..o."]}
]
```

`o` is something to get, `O` a big one that counts three times, `x` trouble,
`.` nothing. Rows are 5 wide for falling games, 4 for tapping, 3 for running;
2 to 4 acts of 5 to 10 rows, at most 44 things. There must be a way through,
quiet first rows and a last act faster than the first. The goal follows from
the drawing. The runtime is unchanged: an act compiles to entities and rules
that Game IR 1.2 already has. Eat-and-grow, sorting and adventures have no
acts; an adventure's designer chooses its trail instead.

## Is it any good? The play lab

`tools/playtest/play-lab.mjs` plays a game fifteen times in the shipped
player as people who play differently (good, typical, a beginner, somebody who
grabs everything, somebody who only hides, somebody who never touches the
screen) and scores what happened:

| Part | Weight | Asks |
|---|---:|---|
| `fair` | 20 | can typical players win, does a beginner get far |
| `needs_you` | 15 | how far does it get with nobody playing |
| `skill` | 15 | do good players do better than beginners |
| `choice` | 15 | does grabbing everything cost something, and does only hiding too |
| `build` | 10 | is the end fuller and riskier than the start |
| `variety` | 10 | how much of what comes down is new |
| `length` | 8 | does a round last what the game says |
| `flow` | 7 | how long is there nothing to do |

A game that breaks scores 0; one that good players cannot win at most 40; one
that wins itself at most 55. What is weak comes with a sentence a designer can
use, and that is what a further round sends back.

It sees positions, never pictures. Looks, sound and story are still for the
[quality scorecard](ai-playtest-and-scoring.md), whose gates and judging this
does not touch, and its score is not one of theirs. It is for choosing between
designs of the same game.

### Does it tell good from weak?

`design-lab -spoil` takes five good dodge, tap and run levels and puts one
known fault in each. Every time the part that should notice fell, and the
whole score with it:

| Fault put in | Part that should notice | That part | Whole score |
|---|---|---|---|
| trouble taken out | `choice` | 90 to 0 | 93 to 57 |
| good things in the middle, trouble at the edge | `needs_you` | 78 to 20 | 93 to 52 |
| the same two rows over and over | `variety` | 97 to 18 | 93 to 61 |
| the acts in the wrong order | `build` | 100 to 56 | 93 to 63 |
| much faster, more trouble, one life | `fair` | 100 to 33 | 93 to 48 |
| everything one step away, no hurry | `skill` | 87 to 4 | 93 to 63 |

`length` and `flow` are covered by unit tests only: the checks do not let a
level that is far too short or empty through. Nobody has compared the lab's
order with what people like yet.

## Results

December 25, 2026. **No model was asked for any of these.** They are the
rules' own games against the best of six levels drawn by rule, judged by
players who had no part in the choice.

| Set | Games | Rules' own | Kept |
|---|---:|---:|---:|
| practice (tuned on) | 12 | 61.3 | 79.4 |
| held aside (run once, after tuning) | 12 | 59.8 | 76.8 |

Before, 10 of the 24 games were won by somebody who never touched the
screen. Drawn levels fix that where there are levels; the two eat-and-grow
games still win themselves. Sorting, wandering and quests are unchanged.

A model has to beat the drawn levels, not only the rules' own game. That has
still to be measured with a real one.

Try it:

```
go run ./cmd/design-lab -from rules -drawn 6     # no model
go run ./cmd/design-lab -from sketch             # a stand-in server that draws at random
go run ./cmd/design-lab -from model -designs 3   # the model DQ_LLM_BASE_URL names
```

It prints which of these it was, and the scores again from players who had no
part in the choice. `-set dev` is for tuning; `-set held` is for a final
number only.
