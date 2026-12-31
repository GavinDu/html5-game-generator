# Game Recipe v1: what a generator writes

Status: package, compiler, schema and tests on main; wired into the
generation pipeline on `epic/real-generation-v1`, where it replaced the
catcher and dodger mechanic kits.

## Why

Game IR is the runtime contract. The PixiJS runtime, the Go semantic
reducer, replay verification and the iOS player all need its detail, so it
stays the canonical package format. It is a poor thing to ask a model (or a
kit author) to write:

| Problem in IR as a generation target | Evidence |
| --- | --- |
| Size | Shipped games are 10 to 25 KB of JSON (about 2.5k to 6k tokens) with 126 to 159 distinct key paths (`inventory/*/game-ir.json`). |
| Engine detail with silent failure | A falling collectible needs an 11-field Rapier block: dynamic body, sensor, zero gravity scale, initial velocity, `canSleep: false`, `activeEvents: true`, collision memberships and filter. Get one wrong and the pickup can never be collected; no validator can see that. |
| One rule per copy | `p3ngui` has 12 near-identical collect rules, one per heart, each re-teleporting its own heart. Actions cannot name "the entity that was just collected", and `gameir.Validate` rejects kind references in `when.target` although the runtime's `matchesRef` accepts them. |
| Facts stated twice | Objective target and the winning rule's threshold, progress variable and its increments, failure mode and `end_game` values, session length in two places. Each pair is a validator error a model can trigger. |
| Economics the model must compute | `experience.balance` requires the declared session to be 0.7 to 1.3 times what the fall speed, pool size and catch rate produce. |
| Dead vocabulary | 14 component kinds are accepted; the runtime reads `movement` and `collectible` only. Joints, character controller, filters, 26 blend modes and parallax are unused by any generated game. |

## The format

A recipe states only creative decisions. Everything else is derived.

```json
{
  "recipe": "1",
  "title": "Rocket Snack Run",
  "pitch": "Grab the space cookies and steer clear of the asteroids.",
  "hero": {"name": "rocket", "sprite": "el_1"},
  "goodies": [{"name": "cookie", "sprite": "el_2", "points": 1}],
  "hazards": [{"name": "asteroid", "sprite": "el_3"}],
  "goal": 15,
  "lives": 3,
  "pace": "normal",
  "genre": "falling",
  "style": "pixel"
}
```

- `genre` is how the game plays and `style` is how it looks; the two are
  independent (see [Genres and styles](GENRES_AND_STYLES.md)). Both are
  optional: no genre is `falling`, no style is the genre's first suited
  style (`drawn` for every genre today). `GET /v1/genres` serves the
  catalog, and a creator's pick on `POST /v1/games` (`genre`, `style`)
  wins over whatever SPEC writes.
- The mechanic is derived from the genre and the roles, never written.
  **falling**: goodies only is **catch** (catcher, no-fail), goodies and
  hazards is **dodge** (dodger, lives), hazards only is **survive** (win
  after `goal` seconds). **tap**: goodies only is **pop** (tap goodies as
  they drift, no-fail), goodies and hazards is **whack** (tap goodies,
  tapping a hazard costs a life). **adventure**: goodies only is
  **wander** (no-fail), goodies and hazards is **quest** (lives).
- `trail` (optional, adventures only) is the 2 to 6 places the journey goes
  through ([Adventures](ADVENTURE.md)).
- `adventure` (optional, adventures only) is what there is to do in each
  place, such as `escape` or `treasure`. Left out, it is `friends`.
- `acts` (optional; falling, tap and runner) is the level drawn row by row
  ([Drawing a level](GAME_DESIGNER.md#drawing-a-level)). Without it the
  genre's own endless layout is used.
- Only `title`, `hero` and one goodie or hazard are required.
- `photo_names` (optional) is what the places in `photos` are called, in the
  same order. An adventure's goal and words use them.
- `story` (optional, up to 6 lines of 120 characters) is told while the game
  plays: the first line at the start, the rest as the goal fills (or over
  the seconds to survive), and `winText` ends it. A catch goal is raised to
  at least the number of lines. Story never changes play. Games made from a
  creator's content keep their beats here word for word
  ([Games from a creator's own content](CONTENT_TO_GAME.md)).
- Numbers are clamped (goal 5 to 30 catches or 15 to 90 seconds, lives 1
  to 5, points 1 to 5), so a slightly-off generation still plays.
- `Check` reports every structural problem at once, worded for a repair
  prompt. A recipe with no problems always compiles.
- `Schema(elementIDs)` is the structured-output schema; sprite fields are
  restricted to the drawing's element IDs.

## Guarantees (tested)

- Every recipe shape (each genre, role count, pace, control, and in- and
  out-of-range numbers: 6,528 combinations) compiles to IR that passes
  `gameir.DecodeAndValidate` on its published JSON bytes and every
  `validator.ExperienceProblems` check.
- Compilation is deterministic; golden IR for one catch, dodge, survive,
  pop and whack example is checked in under `internal/recipe/testdata`.
- A style never changes play: the same recipe in every suited style
  compiles to the same entities, physics and rules.
- The compiled IR is about 12 to 24 times the size of its recipe (compact JSON).
- The checked-in `schemas/game-recipe-v1.schema.json` matches the Go types.

## Effect on determinism, replay and conformance

The package and its IR are unchanged, so IR hashing, GamePackage v2, the
iOS player and replay are untouched. Generated games now use one small,
closed IR profile: 5 event types, 8 action types and one physics pattern.
Pixi and Go conformance and server replay can verify that profile first
instead of the whole IR.

## Try it

```sh
go run ./cmd/recipe-compile -id demo -drawn el_1 < internal/recipe/testdata/rocket.recipe.json
go run ./cmd/recipe-compile -schema
```

## Next slices

1. ✅ Generation (`epic/real-generation-v1`): the SPEC stage asks for a
   recipe with `Schema(elementIDs)` (plus a music mood), and the design
   oracle is `Check`, drawing checks, compile, `gameir.Validate`,
   `ExperienceProblems`. `kits.go` is gone. The pipeline passes up to two
   unused drawn elements as `Options.Scenery` (still decorations, no
   physics or rules).
2. ✅ Browser evidence: CI generates recipe games (falling and tap, in
   drawn, sticker, pixel and neon) and the playtest bot plays every one in
   Chromium and WebKit (`recipe-playtest`).
3. More genres, one compiler function and tests each: ✅ tap; next lane
   runner and physics toy.
4. ✅ Remixes edit the recipe: a published game keeps its recipe
   (`Game.Recipe`, and `recipe.json` in an inventory folder), and a remix
   of it changes how it plays. See "Remixing a recipe game" below.
5. IR 1.3, behind a capability and only with runtime, Go reducer and
   replay agreement: an action target for "the other entity of this
   event", kind references in `when`, and optional `components`. This
   would turn the recipe profile's per-copy rules into one rule each.

## Remixing a recipe game

Every game published from a recipe keeps that recipe on the game
(`recipe` in `GET /v1/games/{id}`). An inventory folder may ship it as
`recipe.json` beside `game-ir.json`; `genbench -export` writes one. A
`recipe.json` that is there must decode strictly and pass `Check`, or the
inventory load fails.

A remix (`POST /v1/games` with `parent_game_id`) of a game that kept its
recipe starts from that recipe and may change how the game plays:

```json
{
  "parent_game_id": "gen-abc123",
  "genre": "tap",
  "style": "neon",
  "recipe_changes": {"pace": "fast", "goal": 20, "lives": 5, "risk": "low", "controls": "tap"}
}
```

Every field is optional; an empty one keeps the parent's value. The
edited recipe runs the same path a new game runs (the design oracle, a
compile, the experience checks), so a remix can never publish a game a new
recipe could not. Changes that cannot make a playable game (a tap remix of
a game with nothing to tap, an unknown pace) are refused with 400
`invalid_recipe_changes` before any game or job is created. The remix is
titled "Remix: <parent title>", records its parent and version in the Game
IR metadata, and keeps its own recipe, so it can be remixed again.

Art comes from the parent's published package, never its private source
drawing: each sprite the parent published is copied (and restyled when the
remix picks another style), sprites the parent took from its creator's
drawing stay credited as `user_drawing`, and only a sprite the parent never
had is drawn procedurally.

A parent published before games kept their recipe still remixes by copying
its Game IR (only its look and story change); `recipe_changes` on such a
parent is refused with 409 `remix_gameplay_unsupported`.
