# Epic: Real Generation v1 — drawing/photo → playable game

Status: **active, top priority** (opened 2026-12-13). Shared by `html5-game-generator` (owner) and `Hephaestus` (Create flow).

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
SPEC     LLM structured output → GameSpec{kit, slots, element→role map}
   │     (creator confirms, as today)
   ▼
ART      crop + background-remove sprites from the creator's own image
   │     (procedural fallback for roles with no drawn element)
   ▼
COMPILE  deterministic Go: mechanic kit + GameSpec → Game IR 1.2
   │
   ▼
VALIDATE gameir.Validate → asset integrity → expression check → playtest bot
   │        │
   │        └─ fail → REPAIR: feed validator/playtest errors back to SPEC (≤ N attempts)
   ▼
PUBLISH  immutable package (unchanged)
```

Key decision: **the LLM never writes raw Game IR in v1.** It fills a typed GameSpec for one of a small set of mechanic kits; a deterministic compiler emits IR. This keeps output valid by construction, testable with golden fixtures, and lets raw-IR generation be added later behind the same validator.

## Phases

### Phase 0 — clear the path ✅ (this change)
- [x] Remove GameShim: `internal/shim`, pipeline `game.js` codegen + `staticChecks`, `GET /v1/games/{id}/bundle/game.js`, inventory `game.js` / standalone HTML / `make_standalone.py` / `verify.js`.
- [x] Inventory requires `game-ir.json` and fails closed on `game.js` entries.
- [x] Retire the unlinked standalone `ios/GamePlayerCore` package and its CI workflow (Runtime ADR question 3: **retire**; Hephaestus `PixiPlayer` is the single host lifecycle).
- [x] Freeze policy below; READMEs reconciled with code.

### Phase 1 — real analysis + spec
- `Analyzer` and `Specifier` interfaces in `internal/pipeline`; stub implementations stay as the no-key/test default.
- LLM adapter behind env config (provider key + model); structured output validated against a Go GameSpec schema; unknown fields fail closed.
- Real tokens/cost/latency in `StageRecord`.
- Exit: on the benchmark set, ≥90% of analyses produce a schema-valid GameSpec.

### Phase 2 — the creator's art
- Element bounding boxes from ANALYZE → crop → background removal → bounded PNG (existing decode budgets apply).
- Exit: generated games show sprites cut from the uploaded image; human check "looks like my drawing" on the benchmark set.

### Phase 3 — mechanic-kit compiler
- 3–4 kits covering the shipped inventory mechanics: **catcher** (Bobo, Penguin), **dodger/lane** (Escape), **fly-and-collect** (Ribbon), plus one **tap-puzzle**.
- Each kit: slot schema, compiler, golden IR fixtures, negative fixtures, playtest bot pass.
- `buildGameIR` template becomes the catcher kit.

### Phase 4 — generate → validate → repair loop
- Required playtest gate (`ConfigureBrowserGate(..., required=true)`) in the generation path.
- Bounded repair: validator/playtest errors → SPEC retry, max N, then an actionable creator-facing failure.
- iOS Create → Play verified end-to-end on a device.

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
3. More kits, then the first IR capability (dialogue, `game-ir-growth-path.md`) by creator demand.
4. Feed polish: clips (#55), ranking (#18), runtime telemetry (#61).
