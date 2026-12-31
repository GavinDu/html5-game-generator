# Where the live app keeps its games

A published Replit app gets a fresh disk at every publish, filled with the
workspace's files. Replit's documentation: "The file system in published apps
is not persistent and resets every time you publish." Games made on the live
app were kept in `telemetry/store-state.json` on that disk, so each publish
removed them. On December 29, 2026 that took two public games.

The server now keeps them in the PostgreSQL database that Replit attaches to
the app. It still answers from memory: it loads everything when it starts and
writes each change behind it, usually within a tenth of a second.

| Kept in the database | How |
|---|---|
| Games, jobs, ingests, groups, and every picture and sound | one row each |
| Likes, saves, follows, comments, reports, blocks, profiles, deleted accounts | `social-state`, whole |
| Plays and feed events, leaderboard runs, moderation log | line by line |

`events.jsonl` and `runtime-errors.jsonl` stay files. They measure the runtime,
only their recent hours count, and they are large.

## Which storage a server uses

1. `DQ_STORE_DATABASE_URL`, when it is set.
2. The snapshot file, when `DQ_STORE_FILE` names one. A practice server started
   on a copy of the games therefore never touches the database.
3. `DATABASE_URL`, which Replit sets once the app has a database. Nothing else
   needs setting, and the workspace and the published app each get their own.
4. The snapshot file `telemetry/store-state.json`, as before.

`GET /readyz` says which: `"games_survive_republish": true` means the database.

With a database set, a server that can't reach it for a minute refuses to
start, as it does with a broken snapshot. When the database goes away later,
the server goes on, keeps what it could not save, tries again, and `/readyz`
answers 503 until it worked.

## The first start, and later ones

An empty database is filled from the files on the disk. After that the
database is the truth and the snapshot file that comes with a publish is not
read. Shipped games (`inventory/`) are loaded over it at every start, as before.

The new server starts while the old one still runs. For ten minutes it takes in
games that the old one finished late, and marks a game as failed only once the
old one has not touched it for a minute. A like or comment left on the old server
in those last seconds can be lost.

The tables are in a schema of their own, `live_data`. Replit's publish makes the
live database's `public` schema match the workspace's and can drop tables
there. Don't move them to `public`.

## Putting games back

Put a backup file (`cmd/store-backup`, `-mode backup`) at
`telemetry/restore-games.json` in the workspace, or name one in
`DQ_RESTORE_GAMES_FILE`. At its next start the server adds the games that are
missing, with the same ids, authors and visibility, and leaves every other game
as it is. The file can stay: it never undoes a later change. It can hold
private games and pictures, so it never goes in the repository.

## Publishing

1. `python3 tools/republish-check/check.py before --live <address> --saved telemetry/store-state.json --out feed.json`.
   Stop unless it exits 0.
2. Publish.
3. `python3 tools/republish-check/check.py after --live <address> --was feed.json`.

The database is billed by Replit for the time it is awake and the space it
takes. The server asks it nothing while nothing changes, so it can sleep.
