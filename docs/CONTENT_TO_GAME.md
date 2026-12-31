# Games from a creator's own content

Status: the app's "Your own" door sends kits.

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
ANALYZE  each picture on its own, by rule: the drawn shapes in it
   │
   ▼
GIST     model-free: subjects (name, role, from picture or words),
   │     beats, title, mood; each fact marked creator / picture / words
   ▼
SPEC     rules keep the gist and fill every open role
   │     → PinGist, GistProblems and the design oracle
   │     → a model may offer names and words for what is still open, once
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
| `assets` | 1 to 12; each is a picture (`image.data_url`) or a note (`text`), never both; at most 10 pictures. A picture may arrive with its subject already cut out (a PNG with a see-through background) |
| `caption` | up to 80 characters; says what a picture is |
| `text` | up to 280 characters |
| `role` | `hero`, `goodie`, `hazard`, `scenery`, `friend` or `place`; one hero, at most 4 goodies, 2 hazards and 4 places. A `friend` is met on an adventure and looks on in any other game. A `place` is a picture that becomes the scene behind play |
| `figure` | `head`, `chest`, `waist` or `knees`: the picture is of a person whom the photo cuts off, and this is how much of them it shows. `GET /v1/templates` says `limits.figures` when it is understood |
| `at` | `end`, for a `friend` the story is about finding: an adventure ends with them. `GET /v1/templates` says `limits.plots` when this and `story_from` are understood |
| `story` | up to 6 beats of up to 120 characters |
| `story_from` | `suggested` when the client wrote the beats itself, by rule, and the creator let them stand |
| `title` | up to 60 characters |
| `mood` | `adventurous`, `calm`, `spooky` or `playful` |

Pictures are decoded and downscaled in the request (a bad one is 400
`invalid_image`), then kept privately on the game as
`source/asset_<n>.jpg`, at most 1600 pixels on the longer side. A `place` with
more than that is kept as `source/asset_<n>.place.jpg` too, up to 2560: only an
upright strip of a wide photo fills a screen, so send a place as large as
there is room for. Anything else is read at 1024. The whole request is at most
16 MiB; ten pictures at 1600 pixels are about 6 MiB. `GET /v1/templates` tells a client the
limits (`limits`). Like the single source drawing they are never
declared in Game IR, so no game delivery endpoint serves them; only a comic
their creator chose can show them ([COMIC.md](COMIC.md)). Creator words are
shown in the game, so the leaderboard name word list applies to them, word
by word (400 `invalid_content`).

### Room for every picture

Ten pictures is what the least roomy way to play can show: a hero, two
hazards and a row of seven along the ground. Four kinds of thing fall at
once, one for each thing in the pool. What has no role stands in the row, or
one to three in each place of an adventure.
`TestEveryPictureOfAFullKitIsInTheGame` makes a full kit in every way to
play and looks for every picture.

### Nobody is half cut off

A photo often ends in the middle of its subject. The app keeps a margin around
a cut-out wherever the photo has one, so solid pixels on the picture's own edge
mean that the photo ended there. `media.WholeSprite` finishes every such
picture, and the first of these that fits is used:

| What is missing | What the game shows |
| --- | --- |
| a tip: an ear, a paw, the top of somebody's hair | the end rounded off |
| part of something round (a flower, a ball) or the same on both sides (a butterfly) | the missing part, taken from the part that shows |
| a person below the head, chest, waist or knees (`figure`) | a drawn body in the color of their clothes. The photo itself is not changed, and no photo-like body is ever made up |
| anything else cut off below | it sits in something drawn that suits the scene: a basket, a boat, a car or a cloud |
| a side, or several | a round badge whose rim is the photo's edge |

A photo that arrives without a cut-out becomes a badge as well. Telling a
subject from its background takes a model, which the phone has and this server
does not; wiping the background's color away works for a drawing on paper and
tears a photo up. `media.IsPhoto` tells the two apart by how plain the
picture's edge is.

A finished picture is square, since the player draws every picture in a square,
and a photo keeps its shading in every look (`restyle.Input.Photo`). A comic
shows the finished picture too (`source/asset_<n>.whole.png`, as private as the
original). `TestNoGameShowsHalfOfSomebody` makes a game in every way to play
from cut-off pictures and looks for cut edges.

### Pictures of places

A `place` is cut to the screen's shape, softened and made quieter than what
moves in front of it, and tinted by the look (`media.PhotoScene`, a JPEG of
about 60 KB at `sprites/<id>.jpg`). The first is where play starts; the
others follow as the goal fills. An adventure begins in the first and ends
in the last, comes back to it when there is only one, and is called by its
caption ("Find the way back to the tower"). This
scene is part of the game, so whoever can play the game can see it. The
picture it was made from is not served.

### A plot from the phone

The app finds every thing in a photo or video on the phone, cuts each out as
a picture of its own, works out by rule how they belong together, and
suggests plots that link them (Hephaestus, `CreateObjects`, `CreateLinks`,
`CreatePlots`). A plot arrives as an ordinary kit: roles, captions, a title, a
mood and beats, with `story_from: "suggested"`. The beats are told word for
word like a creator's own, but `design_doc.story` and the comic say `ai`, never
`creator`. Such a kit is planned already, so no model is asked anything
(`TestAPlotFromThePhoneAsksNoModel`).

## The gist

`GET /v1/jobs/{id}` shows its creator the design (`design_doc.gist`), with
`design_doc.story` saying who wrote each line (`creator` or `ai`), so a
client can show the creator what was kept and what was added.

| Fact | Read from | Kept how |
| --- | --- | --- |
| A picture's subject | the first element of the picture that is not background | always in the game: a role, or still scenery (2 slots) |
| Its name | the caption: a name at the end ("my cat Mochi" is Mochi) or before "the" ("Mochi the cat"), else the caption itself; without a caption, its color and role ("gray friend"), which a model may replace | a creator's name is the actor's name |
| Its role | `role` on the asset | pinned: moved into that role whatever the way to play |
| A role from words | notes, story and idea: "loves / collects / looking for X" is a goodie; "scared of / hates / runs from / watch out for X" is a hazard | a strong hint, followed unless a role is pinned |
| Subjects named only in words | the same cues, or a note with a `role` ("the thunderstorm") | ready-made art when the words name something we have, else a drawn character; named in the creator's words |
| Story beats | `story` | word for word, in order; other lines may only connect them |
| Title, mood | `title`, `mood` (or mood words like "cozy" or "spooky") | the creator's title and mood win |

What the gist pins is applied to the design (`creative.PinGist`) and again
to what a model offers, so nothing can drop it. An offer that still fails
`GistProblems` is thrown away and the rules' own design is used. A design the creator edits at confirm keeps the server's
gist; the edit cannot replace it.

## Filling the gaps

- **Rules** settle the game: the pinned hero or the first drawn character is
  the hero; unpinned pictures take open roles in order (catch, then dodge,
  then more to catch, then scenery); a game with nothing to catch gets
  stars; the story opens with a line that sets up the goal ("Help Mochi
  catch the fish bowls, and watch out for the vacuum cleaners!") and then
  tells the creator's beats.
- **A model**, when one is configured, is asked once for what is still
  open: names for pictures nobody named (and a tighter cut), a title, the
  opening line, the ending. It cannot move a picture to another role or
  change a word the creator wrote. See [The guided flow](GUIDED_FLOW.md).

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
- Up to 10 pictures; other things found in them join while there are fewer than 8 elements: each picture's subject first, then
  subjects named in words, then other things found in the pictures.
- A picture the analyzer finds nothing in becomes one whole-picture
  subject rather than failing the game.
- Roles read from words are hints, not pins: the cue parser is simple and
  a wrong guess should not overrule a better design.
- No audio in a kit yet: the runtime has no path for creator audio. A
  video comes as a still: the app picks its sharpest frame on the phone.

## Try it

```sh
go test ./internal/creative ./internal/pipeline ./internal/api -run 'Content|Gist|Kit'
go run ./cmd/genbench -kits -provider heuristic -export /tmp/kits
```

CI makes the `-kits` games in the `recipe-playtest` job and the playtest
bot plays each in Chromium and WebKit.

## Follow-ups

1. Real-photo benchmark of `-provider anthropic` on kits: how good the names
   and cuts it offers are.
2. Creator audio in a kit (a voice line or a sound), once the runtime and
   moderation have a path for it.
