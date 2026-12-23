# Templates: a game from a few picks

A new creator answers three short questions, each with a default, and gets
a playable game with ready-made art. Nothing has to be typed, no picture is
needed and no model is called.

| Question | Answers | Default |
|---|---|---|
| How do you play? (`play`) | catch and dodge, catch, dodge, tap, tap with care | catch and dodge |
| Where does it happen? (`pack`) | space, ocean, garden, snacks, spooky night, snow day | space |
| How does it look? (`style`) | the looks that suit the way to play | as drawn |

`GET /v1/templates` serves the questions and everything behind them;
`internal/templates` is the catalog.

## One path for every game

```
short questions ─┐
idea ────────────┤   resolve picks    design (SPEC)      pins              checks      ART, CODEGEN,
pictures ────────┼─► way to play ───► template | model ► genre, style, ───► oracle ───► VALIDATE,
content kit ─────┘   genre, style     | heuristic        kit, way to play              PUBLISH
```

A template is not a second generator. Its design is written by
`templates.Specifier`, which fills the same contract a model does, so a
template game meets the same design checks, art stage, compiler and
validator as every other game, keeps its recipe and can be remixed.

- **Way to play** is a recipe mechanic. It names the genre and exactly the
  roles to fill, so `creative.PinPlay` can hold any design to it.
- **World** is an art pack: a hero, two things to catch, one to dodge, one
  piece of scenery, a background, a music mood and a name for the game each
  way it is played.
- **Look** is a style the genre lists. Every pack is ready in every look.

## Request

`POST /v1/games` takes an optional `template`. Requests without it are
unchanged.

```json
{"auto_confirm": true, "style": "neon", "template": {"play": "whack", "pack": "spooky", "title": "Boo!"}}
```

| Field | Meaning |
|---|---|
| `play` | `dodge`, `catch`, `survive`, `pop` or `whack`. With a pack and no play, the first one the genre has. |
| `pack` | a ready-made world. Alone, it is the whole cast. With an idea, pictures or a kit, it only fills roles they leave empty. |
| `title` | the creator's own name, up to 60 characters. A kit's own title wins. |

Refusals are 400: `invalid_template` (unknown play or pack, a play that does
not belong to `genre`, an overlong title, or a template on a remix),
`invalid_title` (a blocked word) and `invalid_genre_or_style`.

## The creator's own content comes first

A way to play works with an idea, pictures or a kit too. `PinPlay` then:

1. keeps every role the creator chose for a picture, even when the way to
   play has no such role (the game plays the nearest mechanic instead);
2. moves what they drew or named into the roles that are needed;
3. fills a role that is still empty from the pack, or with a star or a rain
   cloud when no pack was picked.

What is left over is shown as scenery. A game of theirs is never given
ready-made art in place of a picture.

## The art

All thirty drawings are original, made for this project, and show no known
character or brand. Each is an SVG in `internal/templates/art/<pack>/`;
`tools/template-art/render.py` renders the PNG games use and its neon
version. Sticker and pixel are drawn from the PNG by `internal/restyle`, on
the server, never by a paid image model.

`GET /v1/templates/art/{style}/{pack}/{item}.png` serves the same bytes the
game shows, so a creator sees their real game while picking. In a game the
sprites are recorded as `library` in the manifest and `platform` in Game IR,
never as the creator's drawing.

## What happened to the long questionnaire

Nothing in generation read `GET /v1/spec/questionnaire`. It is still served
for old clients, and each of its 31 factors now carries `use` and `becomes`:

- **Asked (4):** `archetype` (play), `sourceKind` (pack, or the creator's
  own), `style`, and `title`, which is optional.
- **Set for the creator (19):** `logline`, `audience`, `sessionTargetSec`,
  `artPolicy`, `coreLoop`, `win.type`, `lose`, `input`, `spriteCount`,
  `particles`, `screenShake`, `musicMood`, `sfx`, `difficultyRamp`,
  `leaderboard`, `difficulty`, `targets`, `orientation`, `perfBudget`.
- **Not used (8):** `lighting`, `parallaxLayers`, `postFx`, `threeD`,
  `animation`, `progression`, `powerups`, `combo`. Nothing in the generator
  or runtime acts on them, so asking would promise something a game cannot
  do.

A gentle first game is the default: normal speed, twelve to catch or thirty
seconds to last, three lives when there is something to dodge, and hazards
that hold back. A remix changes speed, goal, lives and risk.

## Adding to it

- **A world:** draw the five SVGs, run `render.py`, add one `Pack`. The
  tests check that it plays every way in every look.
- **A way to play:** add a mechanic to a genre in `internal/recipe` with its
  name, line and roles, list it in `templates.Plays`, and name each pack's
  game for it.
