# The guided flow: how a game gets made

Every game is designed by rules, from answers and from whatever the creator
brings. A model may finish what is still open. No game needs one.

## The questions

Twelve questions on five pages, served by `GET /v1/templates` in this order.
Every one has a default, so a creator can stop at any point and make the
game. A client leaves out a question, or an answer, whose `plays` does not
list the way to play.

| Page | Question | Answers | Default | What the answer changes |
|---|---|---|---|---|
| play | How do you play? (`play`) | adventure, gentle adventure, then under Advanced: catch and dodge, catch, dodge, tap, tap with care, run the lanes, eat and grow, sort it | adventure | the controls, which roles the game has, how it is won and lost |
| play | What kind of adventure? (`adventure`, adventures only) | nine kinds, the most popular first; a gentle adventure has the four that need no trouble | great escape, or whodunit when gentle | what there is to do in each place, the title, the lines and the ending |
| world | Where does it happen? (`pack`) | space, ocean, garden, snacks, spooky night, snow day | space | the painted scene behind play, the music, the story's words, and the cast nobody picked |
| cast | Who is the hero? (`hero`) | 22 characters | the world's own | who you play as, and the game's name |
| cast | What do you collect? (`catch`, up to 4) | 26 things | the world's own two | what is found, falls or drifts, and the story. Every pick is in the game |
| cast | What gets in the way? (`dodge`, up to 3) | 17 troubles | the world's own | what costs a life. Every pick is in the game |
| cast | Where does the adventure go? (`trail`, up to 5, adventures only) | 10 places | the journey that starts in the world | the places, in the order they were picked |
| cast | Who do you meet? (`meet`, up to 3, adventures only) | the same 22 characters | whoever lives there | who needs help on the way |
| feel | How hard is it? (`level`) | easy, just right, tricky | just right | speed (calm, normal, fast), lives (5, 3, 2) and whether hazards hold back |
| feel | How long is a round? (`length`) | quick, regular, long | regular | how many to get (8, 12, 20), seconds to last (20, 30, 45), or things to find in each place (2, 3, 4) |
| feel | Any surprises? (`surprise`) | golden star, extra heart, none | golden star, or the heart when there is nothing to catch | a star worth 5 swoops through, or a heart that gives a life back |
| feel | What shows you're winning? (`progress`) | a rainbow, a run home (falling, lane and growing games) | a rainbow | the picture that fills as the goal does |
| look | How does it look? (`style`) | as drawn, sticker, pixel, neon, cozy | the best for the way to play | how the cast and the scene are drawn; never how it plays |

A name is optional and is asked on the last page.

An answer whose `advanced` is true belongs under Advanced in a client. A
question's `most` is how many answers it takes now; `max` is how many it
took before that (2 to collect, 1 to dodge), kept for apps that read it.
What a creator picks is added to the pictures they put in the same part, up
to `most` together.

`TestEveryAnswerChangesTheGame` makes a game from each answer in every way
to play and fails when two answers give the same one, so a question cannot
be added that changes nothing.

## Three ways in, one way through

- **Quick start:** one tap. Every default, no question.
- **Guided:** the pages above, with the game shown as it comes together.
- **Your own:** an idea, a drawing, or pictures with a story. The same
  questions about play, world, feel and look apply. What the creator brings
  is the cast, and answers only fill what is left
  ([content](CONTENT_TO_GAME.md)).

```
answers, idea, pictures, story
   │
   ▼
RULES    templates.Specifier (answers alone) or creative.Heuristic / DesignFromGist
   │     → way to play, look, level, length, surprise, progress pinned (PinPlay, PinFeel)
   │     → named things get ready-made art, or a character drawn from the name
   │     → checked: this is already the whole, playable game
   ▼
GAPS     only when something is open and a model is configured: one request
   │     → names, words, a tighter cut, the scene, the mood
   │     → checked again; anything wrong or late is thrown away
   ▼
ART → COMPILE → VALIDATE → PUBLISH
```

## What a model may do

`creative.FindGaps` lists what is open; `creative.ApplyGapFill` accepts
answers for those places and nothing else.

| Open | Example | Without a model |
|---|---|---|
| a name the rules guessed | a drawn shape they call "gray friend" | sentences say "our hero" |
| a cut that took nearly the whole picture | a photo with a busy background | the whole picture is the character |
| title, pitch, opening, ending | none was given | written from the cast |
| the scene (not where an adventure starts) and the mood | no world was picked | read from the creator's words |

It never decides who is the hero, what is caught or dodged, the way to
play, the speed, the goal, the lives or the look, and it never changes a
word the creator wrote.

- **At most one request per game**, with no retry, and none at all for a
  game made of answers.
- **20 seconds** at most (`pipeline.DefaultGapTimeout`). After that the game
  is made without it.
- **Never required.** An error, a refusal, an empty reply or one that fails
  the design checks leaves the rules' own game.

That is the default. With an OpenAI-compatible model set, a
[designer](GAME_DESIGNER.md) may do more inside the same rules: draw the
level, tell the story and choose any answer the creator skipped.

## Model calls per game

Counted through the API with stand-in models, on the version before the
guided flow (fb9688f) and on this one. "Bad answers" is a model whose
replies never pass the checks.

| Made from | Before | After | Before, bad answers | After, bad answers |
|---|---|---|---|---|
| answers only | 0 | 0 | 0 | 0 |
| a typed idea | 1 | 1 | 3, then no game | 1, game made |
| one drawing | 2 | 1 | 4, then no game | 1, game made |
| four pictures | 5 | 1 | 7, then no game | 1, game made |

With the model down, the version before made a game only from answers. This
one makes all of them. With no model configured, every row is 0. The
optional image model for looks ([restyling](GENRES_AND_STYLES.md)) is
separate, off by default, and unchanged: one call for each sprite.

`TestAModelIsAskedOnceAndNeverNeeded` keeps the after column true.

## How the games look

- **A painted scene** behind every game: eleven scenes (the ten worlds and an
  open sky) and an adventure's ten places, each painted for each look, by code, with no image file
  (`media.BackdropPNG`). Games made before keep their plain color.
- **Characters that move:** the hero breathes and leans, treasures bob and
  hazards wobble. It is all animation: collisions stay as they were.
- **A face on a photographed thing** that plays the hero: a cup, a flower or
  a motorcycle gets small drawn eyes and a smile (`media.FacePNG`). Only for
  things that are called what they are and have no face of their own
  (`templates.Subject.Faceless`); nothing is ever drawn on a person or an
  animal.
- **Ready-made art for named things,** and a friendly drawn character for a
  name we have no art for, where there used to be a plain star or blob.
- **A start and an end card** with the hero on it, and the creator's story
  lines shown over play.

## Ideas

`GET /v1/ideas` suggests whole sets of answers, from what is popular now and
what the person likes. See [the idea learner](IDEAS.md).

## Recommending a game

`GET /v1/templates` holds what a client needs to recommend a whole game from
what a creator added, before anything is uploaded and before anyone signs
in:

- **`words`** on every world, character, treasure, trouble and place: what
  each goes with. The app reads the pictures on the phone (what is in them,
  whether there is a subject to cut out, how dark they are), matches those
  words, and shows the game it would make. The rules are in the app
  (`CreateRecommendation.swift`); a new piece of art is recommended as soon
  as it has words here.
- **`subjects`**: about fifty things a picture can show, and for each the
  answers that go with it, best first (`internal/templates/subjects.go`). A
  cat goes after fish and yarn, minds the vacuum cleaner, and is at home in
  the garden. See [What goes with a picture](#what-goes-with-a-picture).
- **`pitch`, `titles`** on every way to play, **`place`, `told`** on every
  world, **`told`** on every subject, **`many`** on every character and thing and **`own`** on the
  answers about feel: the words around the creator's own cast.
- **`limits`**: how many pictures, notes and roles a game takes.
- **`leanings`**: nudges from [the idea learner](IDEAS.md): what the person
  liked, then what is popular.

### What goes with a picture

The app looks up what it recognized in a picture (and what the creator
called it) among the `words` of the subjects. What it finds then speaks for
answers to every question: how to play, the world, the hero, what to collect
and avoid, friends, places, the surprise, the progress picture and the look.
From that the app makes, by rule:

- **The recommended game**, and two more ideas that each play another way.
  Their own picture plays the hero first; in the last idea a thing may be
  what the hero is after instead. Nobody is made up to play while a picture
  can. Only a picture of a place has an explorer sent into it.
- **Feel lucky:** another whole set that fits, never the same way to play
  twice in a row. It changes only ready-made answers: pictures, words and
  every answer the creator picked by hand stay.
- **The order of every ready-made answer:** what fits comes first, and the
  rest is a tap away.
- **The words:** a name for the game that has something of theirs in it, a
  line on what happens, and the story. A title with `{Spot}` names the place
  in their photo ("The Way Back to the Tower").

Everything is matched on the device. The readings of a picture are never
sent. The plain name of a thing or a place, the game's name and the answers
are, and the page shows them first, and so is which listed subject the hero
and the place are (`hero_kind`, `place_kind`), so a cat called Mochi gets a
cat's story. Only plain things are listed. Somebody in a picture is a
person and nothing more, and whatever is not listed is left alone, so
nothing sensitive is ever read into a picture.

When the creator writes no story, their pictures tell it
(`templates.Tell`, `internal/templates/told.go`). Who the hero is says how
it begins and ends ("Mochi heard something soft land. Fish! Everywhere!"),
where it was taken says what happens on the way, and the world they picked
says the rest. A client can tell the same lines from `told` before the game
is made.

An adventure through a photo of a place begins there and leads back to it,
and is about it: "Find the way back to the tower." With two photos it goes
from one to the other.

To add a subject, add its words and what goes with it to `subjects`, and its
lines to `told.go`.
`TestWhatGoesWithAPictureCanBePlayed` builds a game from every way to play
and world it names.

### Where outside ideas come in

`LeaningSource` (`internal/api/leanings.go`) is the one place. Give the
server a source with `SetLeaningSource`, and its answers go out with the
questions:

```json
"leanings": [
  {"question": "play", "answer": "quest", "weight": 0.6, "because": "You like adventures"},
  {"question": "pack", "answer": "snow", "weight": 0.3, "because": "Popular this week"}
]
```

A leaning adds its weight (0 to 1) to an answer's score. One thing seen in
one picture is worth 2, so a creator's own pictures always come first and a
leaning decides only what they leave open. Leanings with an unknown answer
are dropped, and with no source, or none for this person, everything works
as before.

## Adding a question

1. Give it answers that change `recipe.Recipe`, and a default.
2. Give a new answer its words, so it can be recommended. Add the question to `templates.Questions` and its field to `model.TemplatePick`;
   check the answer in `templates.Resolve`.
3. Add a row to the table above.
