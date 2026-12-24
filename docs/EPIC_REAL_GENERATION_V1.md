# Epic: Real Generation v1 — drawing/photo → playable game

Status: **active, top priority** (opened 2026-12-13). Phases 0–4 implemented 2026-12-13; the remaining exit criteria need a real drawing benchmark set, an Anthropic credential, and a device run (see "Remaining to close"). Shared by `html5-game-generator` (owner) and `Hephaestus` (Create flow).

> **Superseded in part (2026-12-24):** a model no longer reads drawings or
> writes and revises the design. Rules do both, and a model may fill what a
> creator left open, once per game. See [The guided flow](GUIDED_FLOW.md).

## Why this is next

The product promise is "your drawing becomes a game". As of 2026-12-13 every creative stage is a stub:

| Stage | Today | Evidence |
| --- | --- | --- |
| ingest | `StubVisionAnalyze` — keywords → labels, image pixels ignored | `internal/pipeline/pipeline.go` |
| spec | fixed design-doc template | `buildDesignDoc` |
| art | synthetic PNGs; the creator's drawing is never used | `runRemaining` ART stage |
| codegen | one "catch falling stars" IR template, ≤4 entities | `buildGameIR` |
| cost | `provider: "stub"`, $0 | `StageRecord` |

Meanwhile most recent engineering went to replay attestation, verified leaderboards and native first-scene evidence — hardening for content and users that do not exist yet. The strict Game IR, semantic validator, asset-integrity gate and playtest bot are the platform's real assets; this epic puts them to work as the **oracle of a generation loop**.

## Target architecture

```
photo/drawing + creator text
   │
   ▼
ANALYZE  vision LLM → elements (label, role, bbox on the source image)
   │
   ▼
SPEC     LLM structured output → game recipe{hero, goodies, hazards, goal, lives, pace}
   │     (creator confirms, as today)
   ▼
ART      crop + background-remove sprites from the creator's own image
   │     (procedural fallback for roles with no drawn element)
   ▼
COMPILE  deterministic Go: recipe.Compile → Game IR 1.2
   │
   ▼
VALIDATE gameir.Validate → asset integrity → expression check → playtest bot
   │        │
   │        └─ fail → REPAIR: feed validator/playtest errors back to SPEC (≤ N attempts)
   ▼
PUBLISH  immutable package (unchanged)
```

Key decision: **the LLM never writes raw Game IR in v1.** It writes a small game recipe (`docs/GAME_RECIPE_V1.md`); a deterministic compiler emits IR. The mechanic is derived from what the recipe contains, so there is no kit to choose. This keeps output valid by construction, testable with golden fixtures, and lets raw-IR generation be added later behind the same validator.

## Phases

### Phase 0 — clear the path ✅ (this change)
- [x] Remove GameShim: `internal/shim`, pipeline `game.js` codegen + `staticChecks`, `GET /v1/games/{id}/bundle/game.js`, inventory `game.js` / standalone HTML / `make_standalone.py` / `verify.js`.
- [x] Inventory requires `game-ir.json` and fails closed on `game.js` entries.
- [x] Retire the unlinked standalone `ios/GamePlayerCore` package and its CI workflow (Runtime ADR question 3: **retire**; Hephaestus `PixiPlayer` is the single host lifecycle).
- [x] Freeze policy below; READMEs reconciled with code.

### Phase 1 — real analysis + spec ✅
- [x] `creative.Analyzer` / `creative.Specifier` contract (`internal/creative`); `Stub` stays the no-provider default.
- [x] Claude adapter (`internal/llm`, official Go SDK): structured outputs (`output_config.format`) with element-ID enums built per request, `effort: medium`, server-side refusal fallback, refusal/truncation/invalid-JSON handled as errors.
- [x] `Heuristic` provider: model-free blob detection + role assignment; offline baseline and benchmark control.
- [x] Real tokens/cost/latency recorded on the ingest result and the SPEC stage (summed across revisions).
- [ ] Exit: ≥90% schema-valid recipes on the real benchmark set (needs credential + drawings).

### Phase 2 — the creator's art ✅
- [x] Upload decoded with a pixel bound, downscaled to 1024px, kept privately (`source/drawing.jpg`, never declared in IR, never deliverable).
- [x] `media.Cutout`: crop box → border-connected background flood-fill (enclosed highlights kept) → trim → ≤256px transparent PNG. Assets are recorded as `user_drawing`; any failed cutout falls back to procedural art.
- [x] Server restores analysed boxes onto client-supplied elements by ID.
- [ ] Exit: human "looks like my drawing" rating on the real benchmark set.

### Phase 3 — deterministic compiler ✅ (game recipe, 3 mechanics)
- [x] 2026-12-13: **catcher** and **dodger** mechanic kits (`internal/pipeline/kits.go`), pacing derived from the target so the balance model passes by construction. Browser playtests (probe.mjs) on 6 kit games: first reward ~4s on all; catcher wins reached.
- [x] 2026-12-14: kits replaced by the **game recipe** (`internal/recipe`, merged to main in #552). SPEC writes a recipe; `recipe.Compile` emits IR. Goodies only = catch (was catcher), goodies and hazards = dodge (was dodger), hazards only = survive (new). Adds up to 3 goodies and 2 hazards, points, 1–5 lives, pace, tap controls and sky color. Every goal in range for all three mechanics passes the design oracle, structural validation and all experience checks (test); the recipe package checks 4,224 shapes.
- [x] Physics pattern unchanged (kinematic hero, recycling dynamic sensor goodies/hazards). Kit behavior kept: up to 2 unused drawn elements (backgrounds excluded) appear as still scenery (`recipe.Options.Scenery`, chosen by the pipeline, not the model); a procedural goodie is drawn as a star.
- [x] Kit behavior dropped: the "Ouch!" text on a hazard hit, the model-written objective label (the compiler writes "Catch 12 hearts" / "Survive 45 seconds"), and the hero's `sourceLabel` property.
- [x] The no-provider stub and the heuristic provider write recipes, so the default path ships games that score and can be won. The legacy template path is removed: a design without a recipe is revised, then fails SPEC (or ART, for an old confirmed job), and a remix reuses its parent's IR and assets.
- [x] Browser playtest of recipe games: CI job `recipe-playtest` generates the heuristic provider's games and plays each in Chromium and WebKit; every catch and dodge game must score during play (first run: 6/6 in both engines).
- [x] 2026-12-18: the Heuristic is the no-model default and the Stub provider is gone (it ignored the picture and wrote one fixed catch template, and it was what a server with no `DQ_LLM_PROVIDER` ran). The creator's words now choose the game: tap words pick the tap genre, escapes and chases get the path progress picture, hazards default to low risk unless the idea asks for a challenge, and calm or fast words set the pace (`creative.FitToWords`). Shapes the Heuristic can only name by colour take their names from an idea typed with the picture.
- [ ] More mechanics as optional recipe fields (tap targets, lane runner) by creator demand.

### Phase 4 — generate → validate → revise loop ✅ (static oracle)
- [x] `DesignProblems` oracle: recipe checks + drawing checks (sprites must name elements, one role per element) + dry-run recipe compile + `gameir.Validate` + `validator.ExperienceProblems`. SPEC revises with the problems up to 2 times, so the creator only confirms a design that compiles; the job fails with the actual reasons otherwise (previously overwritten by "spec stage failed").
- [x] Creator edits are re-checked after confirmation; experience checks also gate VALIDATE for recipe games. The design's display fields (title, plot, mechanics, win/lose) are always restated from the recipe, so the iOS app's design card needs no change.
- [x] iOS contract fix: the app decoded elements as `{name, role}` while the backend sends `{id, label, kind}`, so every real ingest failed to decode. `Element` now mirrors the backend and round-trips boxes.
- [x] `cmd/genbench`: runs drawings through the real pipeline, reports pass rate / latency / cost, exports passing games as inventory folders for the browser bot.
- [ ] Browser playtest gate required in production generation (needs a deployed worker with browsers).
- [ ] iOS Create → Play on a physical device.

## How to run

```sh
# Offline baseline (no model): synthetic drawings built from shipped kid-drawn sprites
go run ./cmd/genbench -synthetic -provider heuristic -export /tmp/geninv
# Real model on real drawings
DQ_LLM_MODEL=claude-opus-5-5 go run ./cmd/genbench -images ./drawings -provider anthropic -report report.json
# Server: DQ_LLM_PROVIDER=anthropic (unset or heuristic = the no-model Heuristic); DQ_LLM_MODEL overrides the model.
```

## Remaining to close
1. Collect ~30 real drawing photos (with consent) and run `genbench -provider anthropic`; record pass rate, median latency and cost here.
2. Human rating of "looks like my drawing" on that set.
3. Enable the browser playtest gate in the generation deployment.
4. Device run of Create → Play (the iOS contract fix above has unit coverage but no device evidence yet).

## Epic exit criteria
- ≥70% of a ~30-drawing benchmark set yields a game that passes the playtest gate without manual edits.
- Median submit → playable ≤ 60 s; cost per game measured and recorded.
- Generated games use the creator's own artwork.
- iOS Create → Play works end-to-end on a physical device.

## Non-goals
New IR capabilities (dialogue, turns), raw-IR LLM output, image generation, replay attestation, CDN, feed ranking.

## Freeze policy (effective 2026-12-13)
No new work in these tracks until the stated trigger, except fixes for security or data-loss bugs:

| Track | Trigger to resume |
| --- | --- |
| Replay attestation, verified-run/leaderboard provenance, semantic replay grammar | real users competing on leaderboards (sustained weekly active players on a board) |
| Native first-scene / prewarm / poster-hold evidence layers | physical-device baselines (Hephaestus #204) show a measured problem |
| Multi-instance recovery, CDN, object-storage selection | measured traffic/latency need (unchanged from backlog #20/#21) |

Scores from games already shipped stay labeled provisional.

## Open decisions (owner: Gavin)
1. **LLM provider/model** for ANALYZE + SPEC. Recommended default: a Claude vision model with structured output (e.g. `claude-sonnet-5-5`), behind a provider-neutral interface.
2. **Art strategy.** Recommended: crop/background-remove from the creator's image first; image generation only later and optional.

## Next after this epic
1. Identity (#10): Sign in with Apple session issuance, expiry/revocation — before outside users create content.
2. Durable content: Postgres for games + object storage for assets; then semantic/media moderation (#16).
3. More recipe mechanics, then the first IR capability (dialogue, `game-ir-growth-path.md`) by creator demand.
4. Feed polish: clips (#55), ranking (#18), runtime telemetry (#61).
