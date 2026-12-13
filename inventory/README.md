# Game inventory

Every shipped game lives in its own folder here, named by a unique
6-character string (lowercase letters + digits):

```
inventory/
  <id>/                     # one folder per game
    manifest.json           # metadata, controls, sprite/music/sfx list; "entry": "game-ir.json"
    game-ir.json            # canonical Game IR (required)
    quality-rules.json      # game quality score and hard-gate policy
    plot.md                 # source interpretation / design doc (dev)
    preview-fixture.json    # deterministic preview capture fixture
    preview-poster.png.b64  # feed poster
    assets/                 # sprites/sfx as base64 text (binary-safe for git)
```

Current games: `13ui1k` Bobo's Rainbow, `u46ex5` 飘带补天 Ribbon Mends the Sky,
`2uowg9` Escape from the Injection, `p3ngui` Penguin's Heartlight Rescue.

At server start `internal/inventory` loads every `<6-char-id>/` folder:
it reads `manifest.json`, validates `game-ir.json` (a missing or invalid IR,
or any entry other than `game-ir.json`, fails the load), decodes the `assets/*.b64` sprites (or renders the
`procedural` ones via `internal/media`), synthesizes the music loop for the
manifest's `music.mood`, and registers the game. Loading is idempotent.

## Adding a game

1. Generate a fresh id, e.g. `python3 -c "import secrets,string;print(''.join(secrets.choice(string.ascii_lowercase+string.digits) for _ in range(6)))"`
2. Create `inventory/<id>/` with `manifest.json`, `game-ir.json`, and `assets/`.
   GameShim `game.js` games are no longer supported.
3. Copy the manifest shape from an existing game. A sprite is either
   `"file": "assets/name.png.b64"` (base64 text) or
   `"procedural": "heart:#RRGGBB"` / `"procedural": "band:0..5"`.
4. Restart the server — the game appears in `/v1/feed` and `/player`.

Folders not matching `^[a-z0-9]{6}$` are ignored. A duplicate `game_id`
across folders is a startup error.
