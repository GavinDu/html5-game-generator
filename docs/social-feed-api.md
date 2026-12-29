# Social feed API MVP

Social state uses a local JSON snapshot plus an append-only JSONL event file. Follow edges, reactions, comments, saves, blocks, reports, topic mutes, not-interested feedback, and comment idempotency records are written to the local snapshot. This is single-instance file persistence only; it is not shared storage, has no schema-migration/transaction guarantees, and does not make multi-replica behavior safe. The `X-User-ID` header remains a development identity, not authentication. This is an intentionally small-user-base implementation, not a production security boundary.

## Feeds and creator profiles

- `GET /v1/feed?scope=for_you`: eligible public games ranked by a transparent baseline combining freshness and observed engagement.
- `GET /v1/feed?scope=following`: eligible public games by followed creators.
- `GET /v1/feed?scope=friends`: eligible public games by mutual follows.
- `GET /v1/users/{creatorID}`: public creator posts, counts, and current viewer follow/mutual state.
- `GET /v1/users/me/following`: `{"creator_ids":[]}`.
- Unknown feed scopes return HTTP 400. Empty feeds return `{"games":[]}`. Feed and comment lists accept `limit` (1–50, default 20) and an ID-based `cursor`; responses include `next_cursor` when another page exists. Cursors are best-effort anchors rather than snapshot isolation while engagement scores change.

## Publish and versioning

- `POST /v1/games/{id}/publish` with `{"caption":"...","idea":"optional one line","topics":["puzzle"],"remix_parent_id":"optional"}`. `idea` is the creator's own idea line (at most 280 characters, folded to one line); it is screened with the caption and shown as `idea` on the game and its feed card. Publishing also renders a free poster from the game's first frame (see Posters below).
- A game must be ready, not quarantined, and owned by the caller's demo identity.
- The first published version captures caption/topics/remix attribution and cannot be overwritten through this endpoint. `PUT /v1/games/{id}/post` changes its words, and `POST /v1/games` with `post` makes and posts in one request ([POSTING.md](POSTING.md)).
- A new post is public at once (`moderation_status: "approved"` in the answer). One whose words match the screening list is `pending` and excluded from feeds until a person approves it ([MODERATION.md](MODERATION.md)).
- Once published, a post's game IR cannot be changed by repair or difficulty-tuning actions. Create a remix or new draft to publish a changed version; existing post links stay attached to the published game ID.
- `GET /v1/games/{id}/post` returns an eligible published post and basic engagement counts.

## Creator discovery

- `GET /v1/creators?q=puzzle&topic=family&limit=20&cursor=creator-id` lists creators with eligible public games.
- Search matches creator IDs or public game titles case-insensitively. `topic` is an optional exact, case-insensitive topic filter; a leading `#` is accepted.
- Private, quarantined, pending, and rejected posts are excluded. Results include creator ID, eligible public post count, and distinct topics.
- Pagination is stable by creator ID; `limit` defaults to 20 and must be 1–50.
- This endpoint exposes creator IDs rather than unverified display names or avatars; private creator activity is not included.

## Interactions

- `POST /v1/games/{id}/reactions` with reaction `like|love|funny|wow`; `DELETE` removes the current demo user's reaction.
- `GET|POST /v1/games/{id}/comments`; body is `{"body":"..."}`. The comment author can delete via `DELETE /v1/games/{id}/comments/{commentID}`.
- `POST|DELETE /v1/games/{id}/save`; `GET /v1/users/me/saved`.
- `POST /v1/games/{id}/report` with `{"reason":"..."}`. Moderators resolve via `POST /v1/moderation/reports/{reportID}/resolve?reason=...`; the report record retains resolution time, actor label, and reason. Repeated resolution does not overwrite the original audit fields. `X-User-ID` is still a development identity, so the actor label is not a production-grade identity assertion.
- `POST|DELETE /v1/users/{creatorID}/block`.
- `POST /v1/games/{id}/feedback` with `{"kind":"not_interested"}`.
- `GET /v1/users/me/preferences` returns muted topics and not-interested game IDs.
- `PUT /v1/users/me/preferences/topics` with `{"muted_topics":["puzzle"]}` replaces the current muted-topic list; matching topics are excluded from the For You feed (case-insensitive).
- `DELETE /v1/users/me/preferences` clears topic mutes and not-interested feedback so recommendations can be reset.
- `POST /v1/games/{id}/comments` accepts an optional `Idempotency-Key` header (up to 128 characters). Reusing the same key with the same user/game/body returns the original comment; reusing it for a different request returns HTTP 409. Idempotency keys are stored in the same local social snapshot, so this is single-instance persistence, not distributed idempotency.

## Activity inbox

- `GET /v1/users/me/activity?limit=20&cursor=...` is the caller's private inbox, newest first: `like`, `comment` and `remix` rows on their own public games, and `follow` rows for new followers. It needs a signed-in user.
- Each row has `id`, `kind`, `actor` (`id`, `display_name`, `avatar_url`), `created_at` and `unread`, plus `game` (the caller's game, with `game_id`, `title`, `owner_id` and `preview`), `reaction` for a like, `comment` (`id` and up to 280 characters of `body`) and `remix` (the new game). The reply also has `unread_count` and `next_cursor`.
- `POST /v1/users/me/activity/seen` with `{"seen_through":"<created_at of the newest row shown>"}` marks that row and everything older as read and returns the new `unread_count`. The position only moves forward, and a time in the future counts as now.
- Left out: what the caller did themselves, people blocked in either direction, deleted accounts, and games that are private, quarantined, pending or rejected. Taking back a like, follow or comment removes its row. Changing a reaction is not new activity.
- The inbox covers the newest 500 rows, and `unread_count` is counted inside them.
- Follows and likes made before their time was kept (file-backed servers only) have no `created_at`, sort last and are never unread.

## Comment counts and remix credit on feed cards

- `cards[].stats.comments` is the number of comments on the game, absent when there are none.
- `cards[].remix_of` is `{"game_id","title","creator"}` for a post published with a `remix_parent_id`. It is absent once the original is no longer public, or when the viewer and its creator have blocked each other.

## Comics

- `cards[].comic` tells the game's story in panels: the creator's own comic when they chose one, otherwise one made of what the game already shows. `POST /v1/games/{id}/publish` takes their choice as `comic`. See [COMIC.md](COMIC.md).

## Moderation

- `GET /v1/moderation/comics` and `POST /v1/games/{id}/comic/moderation` decide on comics, including the ones that wait.
- `GET /v1/moderation/reports` lists reports; `POST /v1/moderation/reports/{reportID}/resolve` resolves one.
- `POST /v1/games/{id}/moderation` with `{"status":"approved|rejected|quarantined","reason":"..."}`.
- Both moderation endpoints require `DQ_MODERATION_TOKEN` to be configured and the matching `X-Moderation-Token` header. If the secret is not configured, they return 503 rather than allowing an unprotected moderation action.
- Reports are persisted in the local social-state snapshot, while moderation mutations and configured preview scan outcomes are written to the append-only moderation audit sink.
- Preview uploads can install a `PreviewScanner` provider. Passed assets are stored, rejected assets are refused before storage, and provider errors fail closed; each configured scan result is auditable as a `preview_scan` event. With no provider installed, the existing manual moderation workflow remains in effect, and enabling a provider is required before claiming automated media analysis.

## Events and ranking

- `POST /v1/telemetry/social-event` accepts `impression|play_start|completion|replay|share|save|follow|quick_exit`, with optional `duration_ms` and `expected_duration_ms`. An optional `event_id` (maximum 128 characters) makes retries idempotent per viewer within the retained in-memory event window; duplicate IDs return 202 without appending a second record. Legacy requests without IDs retain at-least-once behavior. Existing runtime `session_start` events map to play/replay signals and successful `run_end` events map to completion.
- For You currently uses a small explainable baseline: recency plus bounded engagement from reactions, completions, replays, saves/shares, and a quick-exit penalty. It is not a trained/personalized recommender. Engagement ranking is held behind a simple low-data guardrail: while fewer than 20 indexed social events plus reaction counts exist, the feed stays newest-first. This avoids overreacting to a handful of early events; the threshold should be evaluated against real usage before changing.
- Not-interested and block feedback remove matching content from that viewer's feed.
- Avoid interpreting raw play duration as quality: normalize by expected game length/type when evaluating future ranking.

## Follow relationships and persistence

Follow edges are the one social relation whose shared persistence is no
longer deferred, when PostgreSQL is configured (`DQ_SOCIAL_DATABASE_URL`):

- Storage: `social_follows` rows, created by `Migrate` (`CREATE TABLE IF
  NOT EXISTS`, no separate schema-version table yet). The primary key
  `(viewer_id, creator_id)` enforces uniqueness, and `Follow` inserts with
  `ON CONFLICT DO NOTHING`, so follow and unfollow are both idempotent
  and concurrent follows of the same edge converge to exactly one row
  (covered by `TestPostgresConcurrentFollowCreatesOneEdge` and
  `TestPostgresStoreSharesFollowEdgesAcrossInstances`).
- Survival and sharing: edges survive restarts and deployments and are
  visible across API instances through the shared database. Without
  PostgreSQL, the fallback is the local social-state snapshot file
  (`TestFollowsSurviveRestart`); in-memory-only mode still loses edges
  on restart and is not shared between replicas.
- Migration and recovery: a file snapshot's follow edges import
  idempotently via `ImportFollows`, and the socialgraph backup (format
  v4) includes `social_follows`; a full restore needs the store backup
  plus the socialgraph backup together (see the backup/restore drill).
- Following and Friends feeds read the same stored relationships
  (`ListFollowing` / `ListFollowers` through the shared graph), so a
  feed cannot show a follow the store does not have, or miss one it
  does, when PostgreSQL is configured.
- Account deletion: there is no account-deletion or account-disable
  operation yet, and users are opaque ID strings with no user table.
  Until one lands, follow edges persist until explicitly unfollowed;
  when deletion is implemented it must remove every edge where the
  account is either viewer or creator. That removal is future work,
  not a currently enforced behavior.

## Deferred security and persistence work

Do not treat `X-User-ID` as authentication. Social relations and interactions are persisted in a local JSON snapshot (default `telemetry/social-state.json`, override with `DQ_SOCIAL_STATE_FILE`); social events append to `telemetry/social-events.jsonl` (override with `DQ_SOCIAL_EVENTS_FILE`). This is local single-instance file persistence, not shared durable storage. For relations other than follow edges (see above), full shared persistence, transactional guarantees, migrations, and concurrent multi-instance behavior remain deferred under issue #11 and must be addressed before multiple replicas or relying on this data for production.

## Posters

Publishing draws a poster for the game's feed card from its own Game IR (`internal/poster`): the entry scene about 1.6 seconds in, with the game's sprites, saved as `preview/v1/poster.jpg` and recorded as a poster-only preview (`status: "failed"`, `poster_url`, `aspect`, `dominant_color`). It uses no browser, video encoder or model, so it costs nothing. It goes through the same preview safety scan as an uploaded poster, is skipped when `DQ_PREVIEW_SCAN_REQUIRED=true` and no scanner is configured, and never fails a publish. A creator's own `poster.png` and clip uploads still replace it through the preview endpoints. At startup the server also draws one for every public game that has no poster for its current version: games published before this existed, and shipped sample games whose reviewed poster no longer matches their gameplay. Set `DQ_POSTER_BACKFILL=false` to turn that off.

## Creating from an idea

`POST /v1/games` accepts `{"intent":"a cat who catches fish and dodges crabs","auto_confirm":true}` with no elements, ingest or parent: the idea (at most 280 characters) names the hero and what it catches and dodges, and the game is made without any model call. With a picture, send the ingest as before and the idea as `intent`.
