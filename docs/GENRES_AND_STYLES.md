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
| `falling` (default) | drag, tap | catch, dodge, survive | drawn, sticker, pixel |
| `tap` | tap | pop (goodies), whack (goodies and hazards) | drawn, sticker, neon |

| Style | Look | Sky | Feedback |
|---|---|---|---|
| `drawn` | the creator's art exactly as drawn | player default | standard |
| `sticker` | flat bright tones, bold lines, white die-cut border | `#fff4d6` | rich |
| `pixel` | big square pixels in the drawing's own colors | `#1d2b53` | standard |
| `neon` | dark fill, glowing tubes on the outline and strokes | `#0d0221` | rich |

## Who picks

1. The creator, in the app: `GET /v1/genres` returns the catalog (genres
   with controls, mechanics and suited styles; styles; the default genre).
   `POST /v1/games` takes optional `genre` and `style`; an unknown genre,
   an unknown style or a style the genre does not list is a 400
   `invalid_genre_or_style`.
2. Otherwise SPEC picks. The model sees both catalogs in its system prompt
   and the recipe schema; the heuristic provider follows the creator's pick.
3. A creator's pick is pinned onto every SPEC revision (`pinGenreAndStyle`),
   so the game always plays and looks the way they chose.

## The tap genre

Goodies (and hazards, for whack) drift down at gentle speeds and recycle
from the top. Tapping a thing is the only way to act on it: each tap rule
names the tapped entity as both source and target, so a tap on empty
canvas or on another entity never scores. The hero glides to each tap but
touches nothing. Tap targets are 68 px. Pop has no way to lose; whack gives
lives and a tapped hazard costs one.

## Restyling art (`internal/restyle`)

ART cuts each sprite from the creator's drawing as before, then draws it in
the recipe's style. `drawn` returns the bytes untouched.

- **Procedural** (real, deterministic, no model): fills paper showing
  through crayon, smooths texture, clusters the sprite into a few flat
  tones, finds its structural lines (strokes and part boundaries) and
  draws the style from those: sticker, pixel or neon.
- **Guard** (real): every restyle is measured against the original:
  outline coverage (at least 0.95, pixel 0.88), paint outside the outline
  (at most 0.02 of its area beyond the style's allowance, such as a
  sticker border) and recall of the inner strokes (at least 0.7, pixel
  0.5). A sprite that fails plays as drawn. Heavily textured crayon can
  fail a style; clean drawings pass every style.
- **Model** (seam only, nothing wired): an `ImageEditor` gets the sprite,
  an outline-and-strokes control map and a prompt naming the style and what
  the sprite is. Its answer is locked to the creator's silhouette and then
  guarded like any other restyle. With no editor it returns `ErrNoModel`
  and `Chain` keeps the procedural result.

## Adding a genre

One `Genre` entry in `internal/recipe/genres.go` (controls, suited styles,
mechanics, speeds), one compile function, a golden recipe in
`internal/recipe/testdata`, a synthetic scene in `cmd/genbench` so CI plays
it, and a probe strategy in `tools/playtest/probe.mjs` if its controls are
new. The shape test compiles every combination of the new genre.
