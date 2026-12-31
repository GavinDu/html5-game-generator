# Adventures

An adventure is a short journey. A hero goes from place to place, finds what
someone there needs, and picks the way on. It is made by rules from a few
answers, like every other game, and needs no model.

There are nine kinds (`internal/recipe/adventures.go`). They share the
places, the cast, the choice of two ways and the pictures a creator brings;
what there is to do in each place differs, and so does how it ends.

| Kind | What there is to do | Needs trouble |
|---|---|---|
| `escape` Great escape | gather what opens the gate, out of a guard's moving light | yes |
| `chase` Big chase | grab things while something big comes after you; it wakes at the first one | yes |
| `mystery` Whodunit | find clues; each place clears somebody, and at the end you point at who is left | |
| `course` Obstacle course | cross lanes of moving trouble; a bump sends you back to the start of the place | yes |
| `boss` Monster lair | gather food on the way, then feed the giant, which shrinks and makes friends | yes |
| `night` Until dawn | touch one light after another; each sends the creatures back, and the sun comes up in its own time | yes |
| `treasure` Treasure hunt | a map shows where to dig, and folds away when you walk off | |
| `rescue` Rescue | carry the lost ones home one at a time; trouble makes you drop them | |
| `friends` Helping friends | the first kind, described below | |

**The order is how popular they are**, most popular first, and the first that
suits is the default. It rests on dated claims from sources that may be read
(`internal/ideas/data/observations.json`, traits `adventure:*`; how they are
scored is in [Ideas](IDEAS.md)), and `TestAdventuresAreInOrderOfPopularity`
keeps the list in code in step with them. Poki's own pages are never read.
On December 31, 2026: escape 0.93, chase 0.86, mystery 0.68, course and boss
0.59, night 0.52, treasure 0.24. No source ranks rescue. Friends comes last
because it is the gentle one, not because it was measured.

**Which one a game gets:** what the creator picked; else what their own words
are about ("a treasure map", "run away from a giant"); else the most popular
that suits a cast with or without trouble. Its title, start card, lines and
ending are its own, with the creator's cast in them; a creator's own title and
story lines always win.

**What is checked by rule:** every kind can be finished from every place, at
every length, with none to three kinds of trouble, both ways
(`TestEveryKindOfAdventureCanBeFinished`); everything picked is met
(`TestEveryPickIsInTheGame`); a player who looks out wins and one who stands
still never does (`tools/playtest/adventure-play.test.mjs`).

To add one: a line in `adventureList` with its words, and a function that puts
down what there is to do in one place.

## What helping friends plays like

- **Touch where to go.** The hero walks (or swims) there at a steady speed.
  Holding and dragging leads them.
- **Someone needs something.** A bubble over them shows what and how many,
  filled in as it is found, so nobody has to read. With several kinds of
  thing picked, each place asks for its own kind, or for some of each when
  there are more kinds than places. Every kind is met whichever way is taken. In some places the
  things are hidden, in clams or presents, and one is always empty.
- **A golden ring shows what is next:** first who to go back to, then the
  way on.
- **A choice of two ways** in the middle. Both are worth the same and both
  lead to the last place, so there is a reason to play again.
- **The last place** opens its gate with everyone met on the way cheering.
- **Trouble** swings through every place but the first. With *Just right* or
  *Easy* there is one, and each friend helped gives a heart back; *Tricky*
  has two and gives none. With two or three kinds of trouble picked they
  take turns, and a place has two when there are more kinds than places to
  meet them. After a bump nothing hurts for 2.4 seconds. A gentle adventure (`wander`) has no trouble and
  cannot be lost.

## What shapes it

| Answer | What it sets |
|---|---|
| `play` | `quest` (with trouble) or `wander` |
| `pack` | the first place, the cast, the music, the ending's words |
| `adventure` | the kind of adventure, one of the nine above |
| `trail` | the places, in the order they were picked |
| `meet` | who needs help, in place of whoever lives there |
| `hero`, `catch`, `dodge` | who goes, what is lost, what gets in the way |
| `length` | 2, 3 or 4 things to find in each place |
| `level` | walking speed, lives, one trouble or two |

With no `trail`, the journey starts where the world does and goes through
the places that place lists (`PlaceKind.Next`). One picked place is where
the journey ends up, with another on the way. With four or more, the two before the last are the
choice. A creator's own characters that play no other part are met on the
way, so nobody they drew is left standing around. An idea that says it is
an adventure, or that someone explores, becomes one.

## The places

| Place | There | To do |
|---|---|---|
| `ship` the tall ship | a big wheel | spin it |
| `reef` coral reef | a mermaid | find her things |
| `kelp` seahorse meadow | a seahorse | peek in the clams |
| `grotto` glowing cave | a treasure chest | peek in the clams |
| `castle` shell castle | the mermaid queen | find her things |
| `moon` the moon | a robot | find its things |
| `meadow` sunny meadow | a unicorn | find its things |
| `sweets` candy hills | a bear | open the presents |
| `hollow` pumpkin hollow | a little ghost | open the presents |
| `snowfield` snowfield | a penguin | find its things |

Each is painted in code for every look (`internal/media/places.go`) and has
its own words. A creator's own story lines take their place, in order,
whichever way is taken.

## In the recipe

```json
{"recipe": "1", "genre": "adventure", "title": "The Way to Shell Castle",
 "adventure": "treasure", "hero": {"name": "little explorer"}, "goodies": [{"name": "pearl"}, {"name": "shell"}], "hazards": [{"name": "crab"}],
 "trail": [{"scene": "ship"}, {"scene": "reef"}, {"scene": "kelp", "or": {"scene": "grotto"}}, {"scene": "castle"}]}
```

`trail` holds 2 to 6 stops. Each names a place, optionally a `keeper` (who
is met there) and an `or` (another place to choose instead). `adventure` is
the kind; without it a recipe is `friends`, so older games stay as they were. The compiler is
`internal/recipe/adventure.go`.

## In Game IR: `explore.places.v1`

One scene, one run. `scene.places` divides its world; each place has
`bounds` (what the camera may show), an optional `area` (where the hero may
go), an `entry`, and its `step` on the journey. `enter_place` moves the run
to another place. A `change_scene` would start the run again; this keeps the
score, the lives and the recorded touches, so a run replays exactly.

Everything is counted on one variable. The things of a place are worth one
each, and helping whoever is there is worth one more, so what happens at
each count happens once, and two places a player chooses between end on the
same count.

A host without the capability refuses the game before it starts. The iPhone
app plays games in the server's own web player, so it has it as soon as the
server does.

## How it is tested

- `TestAnAdventureCanBeFinishedEveryWay` follows the rules alone through
  every place, length and way.
- `tools/playtest/adventure-play.test.mjs` plays whole adventures in the
  real player, physics and all, without a browser: both ways, by dragging
  and by tapping.
- CI's `recipe-playtest` job plays generated adventures in Chromium and
  WebKit; the probe follows `journey-policy.mjs`.

## Adding a place

One `PlaceKind` in `internal/recipe/places.go` (a name, a task, who is
there, three lines), its ground in `internal/media/places.go`, and art for
whoever is there. The tests go through it on their own.
