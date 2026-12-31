# Templates: a game from a few picks

A new creator answers a few guided questions, each with a default, and gets
a playable game with ready-made art. Nothing has to be typed, no picture is
needed and no model is called. [The guided flow](GUIDED_FLOW.md) lists the
questions and what each answer changes; this page covers the catalog behind
them and the request that carries the answers.

`GET /v1/templates` serves the questions and everything behind them;
`internal/templates` is the catalog.

A template is not a second generator. Its design is written by
`templates.Specifier`, which fills the same contract the rules for a
creator's own content do, so a template game meets the same design checks, art stage, compiler and
validator as every other game, keeps its recipe and can be remixed.

- **Way to play** is a recipe mechanic. It names the genre and exactly the
  roles to fill, so `creative.PinPlay` can hold any design to it.
- **World** is an art pack: a hero, two things to catch, one to dodge, one
  piece of scenery, a painted scene, a music mood, words for the story and
  a name for the game each way it is played.
- **Look** is a style the genre lists. Every pack is ready in every look.

## Request

`POST /v1/games` takes an optional `template`. Requests without it are
unchanged.

```json
{"auto_confirm": true, "style": "neon", "template": {"play": "whack", "pack": "spooky", "title": "Boo!"}}
```

| Field | Meaning |
|---|---|
| `play` | `quest`, `wander`, `dodge`, `catch`, `survive`, `pop`, `whack`, `run`, `grow` or `sort`. With a pack and no play, the first one the genre has. |
| `pack` | a ready-made world. Alone, it is the whole cast. With an idea, pictures or a kit, it only fills roles they leave empty. |
| `hero` | a piece of ready-made art as `<folder>/<item>`, such as `more/robot`, in place of the world's own |
| `dodge` | one to three pieces of art to stay clear of: a string for one, a list for several |
| `catch` | one to four pieces of art to collect; the first gives the most lines their words |
| `level` | `easy`, `normal` or `tricky` |
| `length` | `quick`, `regular` or `long` |
| `surprise` | `golden`, `heart` or `none` |
| `progress` | `rainbow` or `path` |
| `hero_kind`, `place_kind` | which subject the hero of a kit is and where a picture was taken (`cat`, `beach`). Only the story follows them; an unknown one is left out |
| `adventure` | what there is to do in an adventure: `escape`, `chase`, `mystery`, `course`, `boss`, `night`, `treasure`, `rescue`, `friends`; left out, the creator's words decide, or else the most popular that suits ([Adventures](ADVENTURE.md)) |
| `trail` | up to five places an adventure goes through, in order: `ship`, `reef`, `kelp`, `grotto`, `castle`, `moon`, `meadow`, `sweets`, `hollow`, `snowfield` |
| `meet` | up to three pieces of character art met on an adventure |
| `title` | the creator's own name, up to 60 characters. A kit's own title wins. |

Refusals are 400: `invalid_template` (an answer that does not exist, a play that
does not belong to `genre`, an overlong title, or a template on a remix),
`invalid_title` (a blocked word) and `invalid_genre_or_style`.

## The creator's own content comes first

A way to play works with an idea, pictures or a kit too. `PinPlay` then:

1. keeps every role the creator chose for a picture, even when the way to
   play has no such role (the game plays the nearest mechanic instead);
2. moves what they drew or named into the roles that are needed;
3. fills a role that is still empty from the pack, or with a star or a rain
   cloud when no pack was picked.

Something they only named gets ready-made art when we have it (`ArtFor`
matches whole words: "my brave cat" is the cat, "Zog" is not), and otherwise
a character drawn from its name (`media.CharacterPNG`).

What is left over is shown as scenery. A game of theirs is never given
ready-made art in place of a picture.

## The art

All eighty-eight drawings are original, made for this project, and show no
known character or brand: five for each world, and fifty-eight more in
`more/`: thirty-five characters and things that go with any world, and
twenty-three drawn for adventures, seventeen of them furniture (a ship's wheel, a
treasure chest, a map, the ways on) that no question offers. Each is an SVG in `internal/templates/art/<pack>/`;
`tools/template-art/render.py` renders the PNG games use (384 pixels, trimmed
to the drawing, so that its size in a game is the size it was given) and its
neon version. Sticker and pixel are drawn from the PNG by `internal/restyle`, on
the server, never by a paid image model.

Behind them is a scene painted in Go for each world and look
(`media.BackdropPNG`), served as `backdrop.png` next to a world's art.

`GET /v1/templates/art/{style}/{pack}/{item}.png` serves the same bytes the
game shows, so a creator sees their real game while picking. In a game the
sprites are recorded as `library` in the manifest and `platform` in Game IR,
never as the creator's drawing.

## What happened to the long questionnaire

Nothing in generation read `GET /v1/spec/questionnaire`. It is still served
for old clients, and each of its 31 factors now carries `use` and `becomes`:

- **Asked (7):** `archetype` (play), `sourceKind` (pack, or the creator's
  own), `style`, `difficulty` (level), `sessionTargetSec` (length),
  `powerups` (surprise), and `title`, which is optional.
- **Set for the creator (19):** `logline`, `audience`, `artPolicy`,
  `coreLoop`, `win.type`, `lose`, `input`, `spriteCount`, `particles`,
  `screenShake`, `musicMood`, `sfx`, `difficultyRamp`, `leaderboard`,
  `targets`, `orientation`, `perfBudget`, `parallaxLayers` (one painted
  scene) and `animation`.
- **Not used (5):** `lighting`, `postFx`, `threeD`, `progression`, `combo`.
  Nothing in the generator or runtime acts on them, so asking would promise
  something a game cannot do.

A gentle first game is the default: normal speed, twelve to catch or thirty
seconds to last, three lives when there is something to dodge, and hazards
that hold back. A remix changes speed, goal, lives and risk.

## Adding to it

- **A world:** draw the five SVGs, run `render.py`, paint its scene in
  `internal/media/backdrop.go`, add one `Pack`. The tests check that it plays every way in every look.
- **A way to play:** add a mechanic to a genre in `internal/recipe` with its
  name, line and roles, list it in `templates.Plays`, and name each pack's
  game for it.
- **A piece of cast:** draw one SVG in `internal/templates/art/more/`, run
  `render.py`, add one line to `internal/templates/cast.go` with its role
  and the words that mean it. It is then offered in the guided flow and
  used for typed ideas.
