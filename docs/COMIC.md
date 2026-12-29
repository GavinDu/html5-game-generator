# A posted game's comic

The feed tells each game's story as a short comic: the creator's own
pictures in order, their words, why they made it, then Play. `internal/comic`
lays it out by rule; no model is asked. `internal/api/comic.go` serves it.

## Two comics

| `source` | Made of | Public when |
| --- | --- | --- |
| `author` | the creator's original pictures and words, as they chose | they sent it (a few wait first, see Review) |
| `game` | the poster, the line they published, and the story and art the game already shows its players | the game is |

A `game` comic has at least three panels whenever the game has the art for it.
A game designed before games told a story gets the lines the rules would open
it with (`creative.StoryOf`), marked `ai`; one with no story at all shows its
cast without words. A game shipped in `inventory/` lays its own out in the
`story` of its `manifest.json`, one sprite and one line a panel.

Every feed card has a `comic` (absent only when there is nothing to show):

```json
{"source": "author",
 "why": "For my little brother, who is scared of the dark.",
 "panels": [
   {"kind": "photo", "image_url": "/v1/games/ID/comic/1/asset_1"},
   {"kind": "photo", "image_url": "/v1/games/ID/comic/1/asset_2", "text": "Pip is small, and the hill is big.", "from": "creator"},
   {"kind": "art", "image_url": "/v1/games/ID/assets/el_3", "text": "Then the shadows came.", "from": "ai"}]}
```

The first panel is the cover. `kind` is `photo`, `art`, `poster` or `words`.
A photo also has its `aspect` (width / height).
`from` says who wrote the line: `creator`, `ai`, or absent when it is not
known. The server decides it: a line the generator wrote stays `ai` until its
creator rewords it, whatever a request says. `speech` asks for a speech
bubble. There is never a `why` in a `game` comic, and a game's private
`intent` is in neither.

## Choosing it

- `GET /v1/games/{id}/comic/draft`, for the owner of a finished game, lays out
  everything they gave: the hero's picture as the cover, the other pictures in
  order, the story lines spread over them, their longer captions where there is no
  line, and the game's art for lines left over. Once there is a comic, it
  lays out that one. It also lists every `picture` that can be used, also the
  ones left out, and the `limits` (12 panels, 140 characters a line, 280 for
  `why`). Nothing in a draft is public.
- `POST /v1/games/{id}/publish` takes `"comic": {"why": "...", "panels":
  [{"picture": "asset_2", "text": "...", "speech": false}]}`, or
  `"default_comic": true` for the one laid out from everything they gave, which
  a game made with `post` gets too ([POSTING.md](POSTING.md)). Without either, none
  of the creator's originals go public. A comic that can't be used is refused
  (`invalid_comic`) before anything is posted.
- `PUT /v1/games/{id}/comic` changes it on a posted game, also one posted
  before comics. `DELETE` takes it down. Both hide the old one at once.

A `picture` is `asset_<n>` (a kit picture), `drawing` (a single drawing), or
`art:<asset>` (a picture of the game's hero, goodies or hazards).

## Who can see an original

`GET /v1/games/{id}/comic/{revision}/{picture}` answers the owner, a reviewer
(`X-Moderation-Token`), and, while a public comic names that picture in
that revision, whoever may open the game. Everyone else gets 404. It is
`no-cache`, so a picture its creator takes back is gone on the next look. The
pictures are the downscaled, re-encoded copies the game was made from; they
carry no camera or location data.

## Review

A comic is public as soon as its creator sends it. It waits for a person only
when its words match the screening list, or when the operator took this game's
comic down before (`taken_down`). Deciding on a waiting post
(`POST /v1/games/{id}/moderation`) decides on the comic it was sent with; a
comic that waits on its own gets its own decision. The operator does all of
this, and takes comics down, on the review screen
([MODERATION.md](MODERATION.md)); underneath it:

- `GET /v1/moderation/comics` lists the ones waiting, with their pictures.
- `POST /v1/games/{id}/comic/moderation` with `{"status": "approved",
  "revision": 2}` decides, also on a comic that is public. A revision that is no longer current is 409, so a
  review never covers something the reviewer didn't see.

A configured preview scanner also checks every original first, and
`DQ_PREVIEW_SCAN_REQUIRED=true` with no scanner refuses them. The words go
through the word list and `screenPublication`. Deleting an account takes its
comics down.

## What a viewer's copy leaves out

A game read by anyone but its owner leaves out `intent`, `job_id`,
`playable_expression` and `comic` (the card has the public one), and
`GET /v1/jobs/{id}` leaves out `design_doc`, which holds the creator's
captions, notes and story.
