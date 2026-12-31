# The rules every game is held to

One list, in `internal/rules/book.go`, says what every generated game promises
about how it looks and plays, who checks it and what happens when a game breaks
a promise. This page is the same list; a test keeps the two alike.

Who checks a rule goes by what it takes to check it:

1. **Code** checks nearly everything.
2. **A small model** answers only what code can't tell: what is in a photo.
3. **A language model** is the last resort. It is off by default, and no game
   needs it to come out right.

## When

- **While a game is designed.** Its level is played on paper (`play.*`); a
  level nobody can win, or that wins by itself, is drawn again.
- **When its art is made.** Every picture gets the pixels its size on the
  screen needs (`media.ForScreen`). A photo too small for that is painted
  instead of blurred: it can't be given detail it doesn't have.
- **When the game is built, before anybody can play it.** `rules.Keep` measures
  every picture as it will be shown, evens out the sizes, puts right what else
  it finds and looks again. It changes how large things are drawn, never what
  they touch, so a game plays the same after it. What it found, and what it
  could not put right, is kept with the game as `rules.json`, which is never
  served.
- **In the player.** The game is drawn with as many pixels as the stage has on
  that screen, and a picture of another shape than its place is fitted, not
  stretched (`web/runtime-picture.mjs`). That also helps games made before
  these rules. Covers do the same (`internal/poster`).

Sizes are in the game's own pixels: a screen is 390 by 844 of them. How large
something *looks* is the width of a disc with as much picture in it, so a slim
bottle and a round ball can be compared.

## Checked by code

These run on the finished game: its Game IR and the bytes of its pictures.
Nothing is asked of anybody, and the same game always gets the same answer.

| Rule | What it promises | What happens to a game that breaks it |
|---|---|---|
| `play.winnable` | A good player can win the level (played on paper, in games that catch, dodge, survive, run or tap). | The rules draw another level. |
| `play.idle` | Nobody wins by never touching the screen. | The rules draw another level. |
| `play.balance` | Length, lives, speed and milestones fit each other (the experience checks of internal/validator). | The design is made again without what broke it. |
| `picture.cut` | Nothing ends in a straight cut where its photo ended. | The missing part is completed or drawn, or the picture becomes a round badge. |
| `picture.stretched` | A picture keeps its own shape, to within 2 percent. | It is put on a square of its own; the player also fits it instead of stretching it. |
| `picture.pixels` | A picture has at least 0.93 of its own pixels for each of the screen's, on an iPhone and on the largest iPad. | It is drawn again at the size the screen needs. |
| `picture.soft` | Edges in a picture take at most 3.2 screen pixels (5.5 in a place behind play). | A photo too small for the screen is shown as a painting, whose edges are sharp at any size. |
| `picture.squares` | In the pixel look every picture is made of squares of one size (1.5 of the game's pixels, give or take a third). | It is drawn again in the right squares. |
| `size.fill` | A picture fills at least 90 percent of its own square, so its size on the screen is the size it was given. | Its empty margin is cut away. |
| `size.proportion` | Things stay in proportion to the hero: what is collected looks 0.35 to 0.85 of its size, a prize 0.55 to 1.1, trouble 0.4 to 1, a friend 0.8 to 2.1, a giant that chases or waits 1.05 to 2 (tap and grow games have their own shares). | Its picture is drawn larger or smaller; what it touches stays the same. |
| `size.even` | One thing to collect looks at most 1.6 times as large as another, and so does trouble. | A slim picture is drawn larger and a full one smaller. |
| `size.sense` | What is large in real life never looks smaller than something small that does the same in the game (a castle and a berry). | The large one is drawn larger, the small one smaller. |
| `size.twice` | The same picture is not shown at two sizes in play, unless a golden halo marks the big one as worth more. | The recipe gives the big one its halo. |
| `size.apart` | Two things side by side hide at most 12 percent of each other. | They are drawn smaller. |
| `size.fits` | Nothing in play or along the ground sticks out of the screen. | It is drawn smaller. |
| `load.pixels` | All pictures of a game together have at most 28 million pixels, so it opens on an older iPhone. | Places get fewer pixels. |

## Checked by a small model on the phone

Apple's Vision reads the creator's photos before they are sent (the app's
`SubjectCutout`). The server never waits for it and runs no model of its own.

| Rule | What it promises | What happens to a game that breaks it |
|---|---|---|
| `photo.subject` | Who or what a photo shows, cut out of it (Apple's Vision, on the creator's phone). | Without an answer the photo becomes a round badge. |
| `photo.figure` | How much of a person a photo shows before it ends (Apple's Vision, on the creator's phone). | Without an answer the person sits in something drawn. |

## Asked of a language model

The last resort, and off: a server asks nobody unless it calls
`Runner.ConfigureJudge`. The question is a list of names no list knows, the
answer is small, middle or large for each, and it can move a picture by a tenth
of its size and no more.

| Rule | What it promises | What happens to a game that breaks it |
|---|---|---|
| `size.unknown` | How large a thing is that no list here knows. Off unless a server turns it on. | Without an answer the thing counts as middle-sized. |

## Counting on many games

`go run ./cmd/rule-lab -looks` makes a game of every kind in every look from
the ready-made art, `-photos dir` adds games from sample photos, and both print
how many games break each rule and how many were put right. `-play` has the
play lab play them all as well.
