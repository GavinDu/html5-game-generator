# DoodleQuest backend

Go backend for the AI game-generation platform: kids' drawings in,
playable games out. Implements the API and async pipeline from
`architecture-and-execution-plan.md`. Dependencies: `lib/pq` and the
official Anthropic Go SDK; builds anywhere (including Replit) with `go build`.

## Layout

- `cmd/server` — entrypoint (`PORT` env, default 8080)
- `internal/model` — domain types (games, jobs, stages, groups, manifests)
- `internal/store` — `Store` interface + in-memory implementation (swap for Postgres later)
- `internal/pipeline` — async stage machine: spec → (user confirm, skipped with `auto_confirm`) → art → codegen → validate → publish
- `internal/media` — stub asset generators (sprite PNGs, music WAV loops)
- `internal/gameir` — canonical Game IR schema + semantic validator
- `internal/api` — HTTP handlers + routes

## Target architecture

Game IR is the **only** gameplay artifact. GameShim JavaScript generation and the `bundle/game.js` endpoint were removed (2026-12, Real Generation v1 Phase 0); shipped inventory games load from `game-ir.json`. Do not add compatibility layers by default. Current priority: [`docs/EPIC_REAL_GENERATION_V1.md`](docs/EPIC_REAL_GENERATION_V1.md). See [`docs/game-package-ir-v1.md`](docs/game-package-ir-v1.md), [`schemas/game-ir-v1.schema.json`](schemas/game-ir-v1.schema.json), and [`examples/game-ir-v1/bobos-rainbow.json`](examples/game-ir-v1/bobos-rainbow.json).

## Game IR API

The backend exposes `POST /v1/game-ir/validate`, `GET /v1/games/{id}/game-ir`, `GET /v1/games/{id}/package` (package version 2.0), and `GET /v1/games/{id}/assets/{assetId}`.

## Creative provider

Rules and ready-made parts design every game from the creator's answers, idea, pictures and story; see [`docs/GUIDED_FLOW.md`](docs/GUIDED_FLOW.md). `DQ_LLM_PROVIDER` lets a model fill what the creator left open: names, words, and a better cut around a picture nobody named. That is at most one request per game, none for a game made of answers alone, and the game is made without it when it is slow, down or wrong. Unset, or `heuristic`, no model is called. `go run ./cmd/genbench -provider <name>` measures any of them end to end.

- `openai`: any server that speaks the OpenAI Chat Completions protocol (`POST {base}/chat/completions`), with no vendor SDK: a provider proxy such as Chat-Gateway, a local server (Ollama, llama.cpp `llama-server`, LM Studio, vLLM), or OpenAI itself.
  - `DQ_LLM_BASE_URL` (required): the API root, e.g. `http://127.0.0.1:8080/v1`.
  - `DQ_LLM_MODEL` (required).
  - `DQ_LLM_API_KEY` (optional): sent as a bearer token. `OPENAI_API_KEY` is never read.
  - `DQ_LLM_RESPONSE_FORMAT`:
    - `json_schema` (default): strict schema in `response_format`.
    - `json_object`: JSON mode, with the schema in the prompt.
    - `none`: no `response_format`, with the schema in the prompt; the first JSON object in the reply is read.
  - `DQ_LLM_IMAGES=true` sends the creator's pictures as `image_url` data URLs, for servers and models that accept images. It is off by default.
- `anthropic`: Claude via the official Go SDK, with structured outputs. `DQ_LLM_MODEL` defaults to `claude-opus-5-5`; credentials come from `ANTHROPIC_API_KEY` or an `ant auth login` profile. Pictures are always sent.
- `DQ_LLM_TIMEOUT_SECONDS` (1–600): how long one game waits for the model. The default is 20 s; local models and browser-backed proxies usually need more.

Through Chat-Gateway, which rejects `response_format` and images:

```sh
DQ_LLM_PROVIDER=openai DQ_LLM_BASE_URL=http://127.0.0.1:8080/v1 DQ_LLM_MODEL=<gateway model> \
DQ_LLM_RESPONSE_FORMAT=none DQ_LLM_TIMEOUT_SECONDS=180 PORT=9000 go run ./cmd/server
```

## Pipeline

Every stage records latency, tokens, and cost (`StageRecord`) from day one —
with no model asked, SPEC records `provider: "heuristic"` or `"template"` at zero cost. Swap order for production:

| Stage | Stub today | Real implementation |
|---|---|---|
| ingest (sync) | keywords → elements | ✅ drawn shapes found by rule (`internal/media`) |
| spec | template design doc | ✅ game recipe by rule from the guided answers; a model fills only the gaps |
| art | painted PNGs + synth WAV | ✅ sprites cut from the creator's drawing, ready-made art, painted scenes; music still synthesized |
| codegen | template Game IR (catcher) | ✅ game recipe → deterministic recipe compiler (`internal/recipe`) → Game IR |
| validate | static checks | Playwright headless playtest + vision judge |
| publish | in-memory manifest | object storage + CDN |

## API

| Method & path | Description |
|---|---|
| `GET /healthz` | liveness |
| `POST /v1/ingest` | `{images[], keywords[]}` → elements + guessed intent |
| `POST /v1/games` | `{ingest_id\|elements[], intent, auto_confirm?}` → game + job (202); with `auto_confirm: true` the job runs straight to publish |
| `POST /v1/games` with `content` | the creator's pictures, notes, story beats and title become the game; their gist is kept and the rules fill the gaps ([docs](docs/CONTENT_TO_GAME.md)) |
| `GET /v1/games/{id}` | game status |
| `GET /v1/jobs/{id}` | job stages; `design_doc` appears at `awaiting_confirm` |
| `POST /v1/games/{id}/confirm` | `{design_doc?}` → resumes art→codegen→validate→publish |
| `GET /v1/games/{id}/bundle` | published manifest |
| `GET /v1/games/{id}/bundle/game-ir.json` | canonical Game IR |
| `GET /v1/games/{id}/bundle/sprites/{sprite}` | sprite assets (e.g. `/bundle/sprites/bear.png`) |
| `GET /v1/games/{id}/bundle/audio/theme.wav` | music loop |
| `POST /v1/groups` | create invite-based group |
| `POST /v1/groups/{id}/join` | `{invite_code}` |
| `GET /v1/groups/{id}/games` | games shared with the group (members only) |
| `POST /v1/games/{id}/visibility` | `{visibility: private\|groups\|public, group_ids[]}` — author only |
| `GET /v1/feed` | public, ready games |

Auth is currently `X-User-ID` (defaults to `demo-parent`); Sign in with
Apple + proper sessions come with the iPhone app.

## Run

```sh
go build ./...
go test ./...
PORT=8080 go run ./cmd/server
```

## Player & sample games

Shipped games live in `inventory/<6-char-id>/` — one folder per game with
its `manifest.json`, canonical `game-ir.json`, and `assets/` (see
`inventory/README.md`). They load automatically at server start. The browser
player at `GET /player` lists public games from `/v1/feed` and runs their
Game IR on the PixiJS + Rapier runtime.

### Phone web app

`GET /app` (and `GET /`, which redirects there) is the browser version of the
Hephaestus app, built for iPhone Safari and Chrome: a swipe feed that plays
each game in place, a one-screen **Make** tab (typed idea and/or photo, genre,
style; one `auto_confirm` request) with **Post**, and a **Mine** tab with your
own games. It can be added to the Home Screen.

Browsing and playing need no account. Making, posting, likes and remixes need
a session; Sign in with Apple is native-only, so the web app signs in with an
access code instead:

- Set `DQ_WEB_ACCESS_CODE` (6+ characters) together with
  `DQ_AUTH_HMAC_SECRET`. Anyone with the code can make games on this server,
  which spends its model budget for photo games, so share it as you would a
  password. Unset, `POST /v1/auth/web` answers 404 and the app is read-only.
- `POST /v1/auth/web` `{access_code, device_key}` returns the same 30-day
  session as Apple sign-in. Each browser keeps a random device key; the
  subject is `web:` plus an HMAC of it, so a phone keeps its games across
  sessions and the public owner id does not reveal the key. Twenty wrong codes
  in ten minutes pause web sign-in for the rest of that window. Rotating the
  code stops new sign-ins; rotating `DQ_AUTH_HMAC_SECRET` ends every session.
- `tools/playtest/web-app-test.mjs` walks the whole loop at an iPhone-sized
  viewport in Chromium and WebKit; CI runs it in the playtest job.

- **Bobo's Rainbow** (`sample-rainbow-bear`, `inventory/13ui1k/`) — a kid's
  drawing (bear with a crown, floating hearts, a rainbow, a kitten sketch)
  became a real game: tap to slide Bobo left/right, catch falling hearts,
  and every two hearts restores one of the six rainbow bands. Catch 12
  hearts to finish the rainbow so the kitten can cross. No lose condition —
  kid-safe. See `inventory/13ui1k/plot.md` for the story.
- **飘带补天 Ribbon Mends the Sky** (`sample-ribbon-sky`,
  `inventory/u46ex5/`) — built from a photo of a little girl in a fairy
  dress riding a swirl cloud, holding a golden staff with ribbons flowing:
  tap to fly her cloud, dive through the six dark sky-holes so her ribbons
  stitch them shut, tap wind demons to bonk them (+20), catch nine-colored
  deer rainbow shards (+10). Kid-safe, no lose condition. Story in
  `inventory/u46ex5/plot.md`.

## Run on your phone (same Wi-Fi)

```sh
./launch.sh            # builds, prints the LAN URL, starts the server
PORT=9000 ./launch.sh  # custom port
```

Open the printed `http://<your-lan-ip>:8080` URL in your phone's browser —
it lands on the player.

## Run on Replit

Plain Repl, no Agent mode:

1. Create → Import from GitHub → paste this repo URL (or `GavinDu/html5-game-generator`)
2. In the Shell: `go build ./...`
3. Press Run (or `go run .`) — Replit sets `PORT` for you
4. Open the Webview URL and check `/healthz` → `{"status":"ok"}`

## Sample

`sample/test_pipeline.sh` is an end-to-end smoke test against a running
server: ingest → create game → confirm the design doc → verify the Game IR
package, sprite PNG and music WAV → group sharing and public feed checks.
It ingests with keywords `dragon, castle` (matching the sample kid-style
crayon drawing of a dragon and a castle — drop `drawing.jpg` into `sample/`
via the GitHub web UI if you want the picture alongside the script).

The server must accept the script's `X-User-ID` header, so run it locally with
`DQ_ALLOW_INSECURE_USER_ID=true` (development only; see `docs/AUTH.md`).

```sh
./sample/test_pipeline.sh http://localhost:8080
# on Replit: ./sample/test_pipeline.sh https://<repl>.<owner>.replit.dev
```

## Roadmap

- Wire real vision/SPEC/codegen behind `pipeline` stage functions via env keys
- Postgres store implementation
- Playwright validation worker
- APNs on job completion, StoreKit entitlement checks
