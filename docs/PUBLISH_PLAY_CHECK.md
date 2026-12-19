# Publish-time play check

With the play check on, no generated game reaches the feed without being
played. Before PUBLISH, VALIDATE stages the unpublished game on a private
loopback server (`internal/playteststage.Open`), has the browser worker
(`tools/playtest/probe.mjs`) boot it in Chromium or WebKit and play it with
bot input, and judges the report:

- the worker's gate checks pass (the game starts cleanly, the screen is not
  blank, the game keeps responding to input), and
- every game that scores by catching or tapping (all recipe mechanics but
  survive) shows a score change while the bot plays. This is the same rule
  CI's `recipe-playtest` job applies to generated games.

The result is kept on the game as `play_check` in `GET /v1/games/{id}`:

```json
{"status": "passed", "browser": "chromium", "first_reward_ms": 1200, "checked_at": "2026-12-19T13:30:00Z"}
```

A failed game is recorded with `"status": "failed"` and `problems` in
words ("the game showed a blank screen", "the score never changed while
the bot played"); its job fails at VALIDATE with the same words and the
game is not published. A check that cannot run (no browser, a worker crash,
a timeout) also fails the job: the gate never lets an unplayed game
through. New games and remixes are both played.

## Turning it on

The check is off by default because it needs Node, `npm install` in
`tools/playtest` and a Playwright browser on the server.

| Variable | Meaning |
|---|---|
| `DQ_PLAY_CHECK=on` | play every generated game before it publishes |
| `DQ_PLAY_CHECK_BROWSER` | `chromium` (default) or `webkit` |
| `DQ_PLAY_CHECK_WORKER` | worker command; default `node tools/playtest/probe.mjs --play-seconds 10 --win-seconds 10` (relative to the server's working directory) |

The bot plays for 10 seconds by default. With the browser start and the
worker's other checks, each game took 30 to 45 seconds longer to publish in
CI (December 2026), so turn it on knowing creators wait that much more.

## Tests

- `internal/pipeline/play_check_test.go`: a pass is recorded and publishes,
  a failure or a check that cannot run stops publish.
- `internal/playteststage/check_test.go`: judging reports, and the checker
  running a stand-in worker against the staged game.
- `internal/playteststage/e2e_test.go`: CI's `recipe-playtest` job makes
  catch, dodge and tap games from typed ideas with the real check in
  Chromium and WebKit, and every one must pass and publish.
