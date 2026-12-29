# Moderation operations

## A post is public at once

`POST /v1/games/{id}/publish` puts the game and the comic sent with it in the
feed right away (`moderation_status: approved`), for every creator. A game
stays private until its creator publishes it, or asked for that as they made it
([POSTING.md](POSTING.md)). A comic changed later is public
at once too. A person looks first only when:

- the words of a post or a comic match the short screening list
  (`screenPublication`: self-harm, sexual content, weapons, grooming, passwords
  and personal numbers). It is `pending`, and only its creator sees it.
- the operator took this game's comic down before. The next one waits, also
  after its creator removed the old one; once one is approved, the next change
  is public at once again.

Everything else that protects people runs as before: the word blocklist, the
publish play check and the preview scanner where they are on, player reports,
blocking, automatic quarantine after errors, and the operator's own take-down.
Posts that were `pending` or `rejected` before this rule stay as they are until
the operator decides.

## Operator controls

Set `DQ_MODERATION_TOKEN` to a high-entropy secret in the deployment environment. Do not commit the token or place it in client code. The current operator endpoints require the `X-Moderation-Token` header and fail closed when the token is not configured:

- `GET /v1/moderation/reports` — report queue.
- `POST /v1/moderation/reports/{id}/resolve?reason=...` — resolve a report.
- `POST /v1/games/{id}/moderation` — approve, reject, or quarantine a game.
- `GET /v1/moderation/audit` — recent append-only audit actions, newest first; optional `game_id` and `limit` (1–500).

The audit log is stored as JSONL at `DQ_MODERATION_AUDIT_FILE`, or `telemetry/moderation-audit.jsonl` by default. It records report creation, game moderation status changes, and report resolution, including the claimed actor ID, reason, and UTC timestamp. Audit records are appended before a moderation mutation; if the audit write fails, the mutation is rejected with HTTP 503. Files are created with owner-only permissions where supported.

## The review screen

`GET /review` is a phone page for the operator: what waits, every public game,
and what is hidden, each as readers would see it, with Play. A public game can
be taken down, or only its comic; a hidden one can be put back. A game that a
player reported, or whose creator appealed, comes first until it is answered.
It needs only `DQ_MODERATION_TOKEN`, which is the password it asks for
(at least 12 characters; use a long random value). It is not linked from the app.

- `POST /v1/moderation/session` trades the password for a session cookie:
  `HttpOnly`, `Secure`, `SameSite=Strict`, 12 hours. It is an HMAC of its expiry
  keyed by the password, so changing the password signs every browser out. The
  page keeps no password. After 20 wrong ones in 10 minutes sign-in pauses for
  everyone. The header endpoints have no such limit, so the length of the
  password is what protects it.
- `GET /v1/moderation/queue` answers `items` (the posts and comics that wait,
  oldest first), `public` (the newest 100) and `hidden` (the newest 50), with
  `public_count` and `hidden_count`. It leaves out the creator's private idea
  and notes, who reported a game, and games their creator made private again.
  `flags` are the word-list categories that matched; `reports` are open reports
  and appeals.
- The cookie opens the queue, its pictures (`no-store`), `GET`s of a
  posted game so it can be played, the two decisions, and
  `POST /v1/moderation/reports/{id}/resolve`. A decision also
  needs the `X-Review-Page` header, which another site can't send. Every other
  operator endpoint still takes only `X-Moderation-Token`.
- A decision made there is in the audit log as `review-screen`. Rejecting
  or taking down needs a reason. A decision closes the game's open reports.

Both decision endpoints take an optional `"from"`: the status the decision was
made on. If it is another one by now the answer is 409 `already_decided`.

## Important limitations

The actor ID currently comes from `X-User-ID` and is therefore a development claim, not verified identity. This is not sufficient for a public moderation operation until backlog #10 (authenticated identity) is implemented. Keep operator endpoints behind trusted deployment/network controls as well as the token.

The JSONL audit file is append-only in application code but is not tamper-evident. Configure `DQ_TELEMETRY_RETENTION_DAYS` (1–3650) to prune old audit and telemetry records on server startup; it is unset by default and therefore does not delete existing records unless the operator opts in. Restrict filesystem access and back up the audit file with deployment controls. There is one shared operator password and no staffed review; automated semantic review of captions/media and an appeal/contact path remain outstanding before broad public UGC launch.
