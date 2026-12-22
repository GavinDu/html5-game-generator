# Games from a creator's own content

Status: backend on `feat/content-to-game`. No client sends a kit yet (see
"Follow-ups").

## What it does

A creator brings the pieces of a game: photos or drawings of their
characters, a note or two about them, a few story beats, a title. The game
is built around that content. Whatever the creator gave is kept: who each
picture is and what it is called, the role they chose for it, their story
beats word for word and in order, their title and mood. Generation fills
only what they left open (roles nobody pinned, something to catch or
dodge, the lines that connect the beats) and the game tells the story while
it plays.

```
content kit (pictures + captions + notes + story + title + mood)
   │
   ▼
ANALYZE  each picture on its own, caption passed as a hint
   │
   ▼
GIST     model-free: subjects (name, role, from picture or words),
   │     beats, title, mood; each fact marked creator / picture / words
   ▼
SPEC     the specifier keeps the gist and fills the gaps
   │     → PinGist applies what needs no judgment
   │     → GistProblems + the design oracle; revise up to 2 times
   ▼
ART      each sprite cut out of its own picture
   │
   ▼
COMPILE  recipe.Story → show_text at game start and as the goal fills
```

## Request

`POST /v1/games` takes a `content` kit instead of `ingest_id` or
`elements` (combining them is a 400). Everything else works as for any new
game: `intent`, `keywords`, `genre`, `style`, `auto_confirm`.

```json
{
  "auto_confirm": true,
  "content": {
    "title": "Mochi's Breakfast",
    "mood": "playful",
    "assets": [
      {"image": {"data_url": "data:image/jpeg;base64,..."}, "caption": "my cat Mochi", "role": "hero"},
      {"image": {"data_url": "data:image/png;base64,..."}, "caption": "her fish bowl"},
      {"text": "Mochi loves fish but is scared of the vacuum cleaner."}
    ],
    "story": ["Mochi wakes up hungry.", "The vacuum roars to life!", "Breakfast at last."]
  }
}
```

| Field | Limits |
| --- | --- |
| `assets` | 1 to 6; each is a picture (`image.data_url`) or a note (`text`), never both; at most 4 pictures |
| `caption` | up to 80 characters; says what a picture is |
| `text` | up to 280 characters |
| `role` | `hero`, `goodie`, `hazard` or `scenery`; one hero, at most 3 goodies and 2 hazards |
| `story` | up to 6 beats of up to 120 characters |
| `title` | up to 60 characters |
| `mood` | `adventurous`, `calm`, `spooky` or `playful` |

Pictures are decoded and downscaled in the request (a bad one is 400
`invalid_image`), then kept privately on the game as
`source/asset_<n>.jpg`. Like the single source drawing they are never
declared in Game IR, so no delivery endpoint serves them. Creator words are
shown in the game, so the leaderboard name word list applies to them, word
by word (400 `invalid_content`).

## The gist

`GET /v1/jobs/{id}` shows it on the design (`design_doc.gist`), with
`design_doc.story` saying who wrote each line (`creator` or `ai`), so a
client can show the creator what was kept and what was added.

| Fact | Read from | Kept how |
| --- | --- | --- |
| A picture's subject | the first element of the picture that is not background | always in the game: a role, or still scenery (2 slots) |
| Its name | the caption: a name at the end ("my cat Mochi" is Mochi) or before "the" ("Mochi the cat"), else the caption itself; without a caption, the analyzer's label | a creator's name is the actor's name |
| Its role | `role` on the asset | pinned: moved into that role whatever the specifier wrote |
| A role from words | notes, story and idea: "loves / collects / looking for X" is a goodie; "scared of / hates / runs from / watch out for X" is a hazard | a strong hint (`suggest` to the model); the no-model provider follows it |
| Subjects named only in words | the same cues, or a note with a `role` ("the thunderstorm") | drawn procedurally, named in the creator's words |
| Story beats | `story` | word for word, in order; other lines may only connect them |
| Title, mood | `title`, `mood` (or mood words like "cozy" or "spooky") | the creator's title and mood win |

What the gist pins is applied after every SPEC attempt (`creative.PinGist`),
so a model that drops it cannot ship a game without it. `GistProblems`
then reports what pinning cannot settle (a picture left out of the game) to
the revision loop. A design the creator edits at confirm keeps the server's
gist; the edit cannot replace it.

## Filling the gaps

- **Claude** (`DQ_LLM_PROVIDER=anthropic`) gets the gist as
  `creator_content`: subjects with `keep <role>`, `suggest <role>` or
  `open`, the beats, title and mood. It chooses the open roles, adds a
  goodie or hazard that fits the creator's world when one is missing, and
  writes the opening line and bridges between beats (up to 6 lines in all)
  and the ending (`winText`).
- **The no-model Heuristic** (the default) fills the same gaps by rule:
  the pinned hero or the first drawn character is the hero; unpinned
  pictures take open roles in order (catch, then dodge, then more to catch,
  then scenery); a game with nothing to catch gets stars; the story opens
  with a line that sets up the goal ("Help Mochi catch the fish bowls, and
  watch out for the vacuum cleaners!") and then tells the creator's beats.

## Story in the game

`story` is a new optional recipe field: up to 6 lines. The first shows when
play starts (on the `game_start` rule), the rest as the goal fills: line k
of n when the catch count reaches floor(goal × k / n). A catch goal is
raised to at least the number of lines, so every line gets its own catch
and the last comes before the win. A survive game spreads them over the
seconds to survive with a `chapter` counter on a timer. Lines are
`show_text` actions, already in the recipe's IR profile and shown in the
player's status line; story never changes entities, physics or the
objective (tested). Games without a story compile exactly as before.

## Defaults chosen

- One request, async: the kit is checked and pictures decoded at request
  time; reading the pictures runs in the job, so the request returns 202
  at once and the reading cost is recorded on the SPEC stage.
- Up to 4 pictures and 8 elements: each picture's subject first, then
  subjects named in words, then other things found in the pictures.
- A picture the analyzer finds nothing in becomes one whole-picture
  subject rather than failing the game.
- Roles read from words are hints, not pins: the cue parser is simple and
  a wrong guess should not overrule a better design.
- No audio or video in a kit yet: the runtime has no path for creator
  audio, and the app refuses video.

## Try it

```sh
go test ./internal/creative ./internal/pipeline ./internal/api -run 'Content|Gist|Kit'
go run ./cmd/genbench -kits -provider heuristic -export /tmp/kits
```

CI makes the `-kits` games in the `recipe-playtest` job and the playtest
bot plays each in Chromium and WebKit.

## Follow-ups

1. Clients: a kit form in the phone web app's Make tab and in the
   Hephaestus Create flow (several photos with captions, an optional role
   per photo, story beats, title).
2. Real-photo benchmark of `-provider anthropic` on kits: how often the
   model keeps suggested roles and how the bridges read.
3. Creator audio in a kit (a voice line or a sound), once the runtime and
   moderation have a path for it.
