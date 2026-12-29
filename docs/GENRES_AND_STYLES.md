# Genres and styles

A generated game is two independent choices on top of the creator's art:

- **Genre**: how it is played. What the player manipulates, the controls,
  what each recipe role (hero, goodies, hazards) does, how a run is won or
  lost, and every rule, body and number the compiler emits.
- **Style**: how it looks. The background, how lively the feedback is, and
  how every sprite is restyled, the creator's own drawing included. A style
  never changes a rule, body or number, so it cannot break play or balance
  (`TestStyleNeverChangesPlay`).

Each genre lists the styles that suit it, best first. The recipe stays
small: two optional words, `"genre"` and `"style"`.

| Genre | Controls | Mechanics (derived from roles) | Suited styles |
|---|---|---|---|
| `falling` (default) | drag, tap | catch, dodge, survive | drawn, sticker, pixel, cozy |
| `tap` | tap | pop (goodies), whack (goodies and hazards) | drawn, sticker, neon, cozy |
| `adventure` | drag (touch where to go) | wander (goodies), quest (goodies and hazards) | drawn, sticker, neon, pixel, cozy |
| `runner` | tap (left or right to change lane) | run (goodies and hazards) | drawn, cozy, sticker, neon, pixel |
| `grow` | drag (touch where to go) | grow (goodies and hazards) | drawn, cozy, sticker, neon, pixel |
| `sort` | tap (the right basket) | sort (goodies and hazards) | drawn, cozy, sticker, neon |

| Style | Look | Sky | Feedback |
|---|---|---|---|
| `drawn` | the creator's art exactly as drawn | player default | standard |
| `sticker` | flat bright tones, bold lines, white die-cut border | `#fff4d6` | rich |
| `pixel` | square pixels in the drawing's own colors, of one size in everything a game shows | `#1d2b53` | standard |
| `neon` | dark fill, glowing tubes on the outline and strokes | `#0d0221` | rich |
| `cozy` | warm, soft colors, as if by lamplight, with a soft shadow under things | `#f6e7d3` | standard |

A creator picks a mechanic, not a genre: catch, dodge, survive, pop, whack,
quest, wander, run, grow and sort each name one genre and the roles to fill. The short questions, the
ready-made art and how a pick is kept are in [Templates](TEMPLATES.md).

## Who picks

1. The creator, in the app: `GET /v1/genres` returns the catalog (genres
   with controls, mechanics and suited styles; styles; the default genre).
   `POST /v1/games` takes optional `genre` and `style`; an unknown genre,
   an unknown style or a style the genre does not list is a 400
   `invalid_genre_or_style`.
2. Otherwise the rules pick, from the creator's own words
   (`creative.FitToWords`). A model never does (see
   [the guided flow](GUIDED_FLOW.md)).
3. A creator's pick is pinned onto the design (`pinGenreAndStyle`), so the
   game always plays and looks the way they chose.

## The tap genre

Goodies (and hazards, for whack) drift down at gentle speeds and recycle
from the top. Tapping a thing is the only way to act on it: each tap rule
names the tapped entity as both source and target, so a tap on empty
canvas or on another entity never scores. The hero glides to each tap but
touches nothing. Tap targets are 68 px. Pop has no way to lose; whack gives
lives and a tapped hazard costs one.

## The adventure genre

A journey through painted places with someone to help in each, and a choice
of two ways in the middle. See [Adventures](ADVENTURE.md).

## Lanes, growing and sorting

These three came from [the idea learner](IDEAS.md).

- **Run the lanes:** three lanes. Tap left or right to change lane, grab
  goodies, stay out of the hazard's way. A hit costs a life, and one lane is
  always free.
- **Eat and grow:** lead the hero with a finger. Goodies make it grow at a
  third and two thirds of the goal; once a hazard is the smaller one, it is
  food too, worth three. Growing is the Game IR action `scale_entity`.
- **Sort it:** one thing at a time comes down, trouble included. Tap the
  basket it belongs in
  before it lands. A wrong basket costs a life; coming late costs one only
  when the game is tricky.

## Restyling art (`internal/restyle`)

ART cuts each sprite from the creator's drawing as before, then draws it in
the recipe's style. `drawn` returns the bytes untouched.

- **Procedural** (real, deterministic, no model): fills paper showing
  through crayon, smooths texture, clusters the sprite into a few flat
  tones, finds its structural lines (strokes and part boundaries) and
  draws the style from those: sticker, pixel or neon. Cozy recolors the
  picture and leaves its lines alone.
- **Guard** (real): every restyle is measured against the original:
  outline coverage (at least 0.95, pixel 0.88), paint outside the outline
  (at most 0.02 of its area beyond the style's allowance, such as a
  sticker border) and recall of the inner strokes (at least 0.7, pixel
  0.5). A sprite that fails plays as drawn. Heavily textured crayon can
  fail a style; clean drawings pass every style.
- **Model** (wired, off by default): set `DQ_RESTYLE_PROVIDER=openai`
  with `DQ_RESTYLE_API_KEY` (or `OPENAI_API_KEY`) to put an image model
  in front of the procedural styles. `DQ_RESTYLE_MODEL` (default
  `gpt-image-1`), `DQ_RESTYLE_BASE_URL` (any OpenAI-compatible
  `images/edits` endpoint) and `DQ_RESTYLE_QUALITY` are optional. The
  model gets the sprite on a square canvas, an outline-and-strokes control
  map and a prompt naming the style and what the sprite is. Its answer is
  cropped back, locked to the creator's silhouette and guarded like any
  other restyle. A model error, a 90 s timeout or a failed guard falls
  back to the procedural style, then to the drawing. Unset, styles are
  drawn procedurally and no model is called. Each restyled sprite is one
  paid model call.

## The app (Hephaestus)

- The review step shows a game type and look picker filled from
  `GET /v1/genres`; looks follow the type. A backend without the catalog
  hides the picker and gets no picks.
- A video can be picked: the sharpest of 12 frames from the middle of the
  clip is chosen on device and only that still is uploaded.
- A photo's subject is lifted with Vision onto white when it covers 3 to
  85% of the picture; the creator can turn this off. Only the still is
  uploaded.

## Adding a genre

One `Genre` entry in `internal/recipe/genres.go` (controls, suited styles,
mechanics, speeds), one compile function, a golden recipe in
`internal/recipe/testdata`, a synthetic scene in `cmd/genbench` so CI plays
it, and a probe strategy in `tools/playtest/probe.mjs` if its controls are
new. The shape test compiles every combination of the new genre.
