# The idea learner

It finds what kinds of games are popular, turns the good ones into games the
generator can really make, and orders them for each person by what they
played, liked and made. Everything is rules (`internal/ideas`); no model is
called, and nothing reaches the app without a person's review.

```
sources ──► observations ──► scores ──► ideas ──► review ──► GET /v1/ideas
 (open        (one claim,     (fresh,    (answers    (a person   (ordered for
  figures,     our words,      agreed     to the      approves)   each person)
  articles)    dated)          on)        guided flow)
```

## Where it may look

`internal/ideas/data/sources.json` lists every source, how it may be read,
the page that says so and the day that was checked.

| Access | Meaning | Sources |
|---|---|---|
| `api` | offers its figures to programs; `gather` reads it | Wikipedia readership |
| `person` | public articles, read one at a time and written down in our own words with `add` | AppMagic, GameDev Reports, PocketGamer.biz, PC Gamer, How To Market A Game, GameRefinery, The News International, FastPlayGames, AppBrain Game Stats, ROLearn, Statroblox, Playgama |
| `no` | its terms bar collecting, or do not say it is allowed | Poki, CrazyGames, itch.io |

A program refuses any address that is not on an `api` source, and nothing
can be written down from a `no` source (`TestOnlyOpenSourcesAreReadByMachine`).
What is popular on Poki comes from published lists and interviews instead.

Only general traits are kept: a way to play, a theme, a look. Never a game's
art, code, text, characters or name.

## One round

```sh
go run ./cmd/idea-learner gather    # refresh the open figures
go run ./cmd/idea-learner add -trait play:sort -source pocketgamer \
    -url https://www.pocketgamer.biz/... -published 2026-12-20 -strength 3 \
    -claim "What it says, in your own words."
go run ./cmd/idea-learner propose   # score, propose, print the report
go run ./cmd/idea-learner approve sort-food-sticker   # or: approve all, retire ID
go run ./cmd/idea-learner check
```

Each step edits the JSON in `internal/ideas/data`, so a round is a pull
request to read, and approved ideas reach the app with the next release.
Nothing runs on a schedule. Set `DQ_IDEAS_CONTACT` to tell Wikimedia who runs
the program, which it asks of regular callers.

A trait worth watching that is not in `traits.json` yet is added there by
hand. If the generator cannot make it, `needs` says what is missing: it is
then scored and listed under "needs a new kind of game", and never proposed.

## How a trait is scored

`strength ÷ 3 × trust in the source × freshness`

- **Strength:** 1 mentioned, 2 clearly popular, 3 measured among the fastest
  growing or the biggest. For readership: at least 5%, 20% or 50% more daily
  readers in the last four weeks than in the twelve before.
- **Trust:** the source's weight, 0.4 to 0.9.
- **Freshness:** half as much every 90 days.

Each source counts once, and a study two sites report counts once
(`origin`). Independent sources add up as `1 - (1-a)(1-b)…`, never past 1.

Kinds of adventure are traits too (`adventure:*`). They are not proposed as
ideas: their scores decide the order they are offered in
([Adventures](ADVENTURE.md)).

An idea is a way to play in a theme that suits it and a look:
`0.5 × play + 0.3 × theme + 0.2 × look`. A round proposes at most 12, three
for one way to play and three for one theme, and every one is built and
validated first. An approved idea stays approved until someone retires it,
and its trend fades.

## What a person sees

`GET /v1/ideas?limit=6` (1 to 20). Signing in is optional.

```json
{"personal": true,
 "likes": {"plays": ["sort", "pop"], "packs": ["snack"], "styles": ["cozy"]},
 "ideas": [{
   "id": "sort-food-sticker", "title": "The Tidy Bakery", "pitch": "…",
   "reason": "You like this way to play: sort it",
   "template": {"play": "sort", "pack": "snack"}, "style": "sticker",
   "play": {"id": "sort", "name": "Sort it"}, "world": {"id": "snack", "name": "Snacks"},
   "look": {"id": "sticker", "name": "Sticker"},
   "backdrop": "/v1/templates/art/sticker/snack/backdrop.png",
   "hero": "/v1/templates/art/sticker/snack/hamster.png",
   "sources": [{"name": "AppMagic", "url": "https://…", "published": "2026-07-23", "read": "2026-12-24"}]}]}
```

Send `template` and `style` to `POST /v1/games` to make it, or open the
guided flow with them filled in.

- **Signed out, or nothing known:** what is popular now, varied. With no
  approved ideas, seven starters that shipped with the guided flow.
- **Known:** what they like moves up. The third place goes to a way to play
  they have not tried.
- **For everyone:** at most two of one way to play. Muted topics are left out.
  Ways to play that at least five different people finished here in the last
  30 days get a small lift.

## What a person's list is made of

Only what the server already keeps, worked out for each request and not
stored:

| Signal | Weight |
|---|---|
| made a game, saved, shared | 3 |
| finished, played again, reacted | 2 |
| started | 0.5 |
| left at once | -1.5 |
| "not interested" | -4 |

Repeats count less each time, one game counts at most 5, and a signal halves
every 60 days. The traits come from the game's recipe, so photos, names and
words are never read. "Reset recommendations"
(`DELETE /v1/users/me/preferences`) also starts the taste afresh: the server
keeps the time of the reset, and deleting the account deletes it.

Games a person made now also order suggestions, so the app's
`PrivacyInfo.xcprivacy` lists product personalization for gameplay content.

## Nudging the recommended game

The page that recommends a game from someone's own pictures takes `leanings`
from `GET /v1/templates` ([the guided flow](GUIDED_FLOW.md)).
`(*Server).IdeaLeanings` is the source behind them, plugged in by
`internal/app`:

- **What they liked:** up to 0.8 for a favorite way to play, world or look,
  with "You like this way to play".
- **What is popular:** up to 0.3, with "Popular now".
- **What they turned down:** never sent.

One thing seen in one picture is worth 2, so their own pictures come first
and a leaning settles only what they leave open. With no approved ideas and
no history there are no leanings.

In Go, `ideas.Prefer(taste.Plays, options)` orders any list of plays, worlds
or looks by a taste, leaving out what the person has no history with or
avoids. A client can read the same from `likes` in `GET /v1/ideas`.
