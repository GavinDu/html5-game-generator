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
  "pace": "normal"
}
```

- The mechanic is derived, never written: goodies only is **catch**
  (catcher, no-fail), goodies and hazards is **dodge** (dodger, lives),
  hazards only is **survive** (win after `goal` seconds).
- Only `title`, `hero` and one goodie or hazard are required.
- Numbers are clamped (goal 5 to 30 catches or 15 to 90 seconds, lives 1
  to 5, points 1 to 5), so a slightly-off generation still plays.
- `Check` reports every structural problem at once, worded for a repair
  prompt. A recipe with no problems always compiles.
- `Schema(elementIDs)` is the structured-output schema; sprite fields are
  restricted to the drawing's element IDs.

## Guarantees (tested)

- Every recipe shape (each role count, pace, control, and in- and
  out-of-range numbers: 4,224 combinations) compiles to IR that passes
  `gameir.DecodeAndValidate` on its published JSON bytes and every
  `validator.ExperienceProblems` check.
- Compilation is deterministic; golden IR for one catch, one dodge and one
  survive example is checked in under `internal/recipe/testdata`.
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
2. Browser evidence: add the golden recipe games to the inventory fixtures
   and run the playtest bot on them in CI.
3. More mechanics as optional recipe fields with defaults (tap targets,
   lane runner, physics toy), one compiler function and tests each.
4. Record the recipe and compiler version in package provenance, so a game
   can be regenerated or remixed by editing its recipe.
5. IR 1.3, behind a capability and only with runtime, Go reducer and
   replay agreement: an action target for "the other entity of this
   event", kind references in `when`, and optional `components`. This
   would turn the recipe profile's per-copy rules into one rule each.
