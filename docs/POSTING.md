# Making and posting in one request

`POST /v1/games` with `post` makes a game and posts it, with its comic, as
soon as it is ready. No second request is needed, so it also happens when the
app is closed by then. `internal/api/posting.go` does it.

```json
{"content": {"...": "..."}, "auto_confirm": true,
 "request_id": "one-per-tap",
 "post": {"idea": "one line", "caption": "", "topics": [], "allow_remixes": true}}
```

- **`post`** is checked before anything is made, with the limits of
  `/publish`. Without it the game stays private. It needs a signed-in creator.
- **`request_id`** (at most 64 characters) names the request. The same creator
  sending it again gets the game it already made, so a double tap or a retry
  after a lost answer makes and posts one game.
- A job reads as `done` only after its game is posted. A game that failed is
  never posted.
- The owner's game carries `post_when_ready` until then, and
  `GET /v1/users/me/projects` has `posts_when_ready`. Making the game private
  (`/visibility`) in the meantime drops the plan.
- A server that stopped between the two posts the waiting games when it
  starts. It looks only for `post_when_ready`, which older and private games
  don't have, so none of them becomes public by itself.
- When posting is refused (the original of a remix is gone, the account was
  deleted, the audit log can't be written), the game stays private and ready.

## The default comic

A post made this way, or with `"default_comic": true` on `/publish`, gets the
comic `comic.Default` lays out: every picture the creator gave, their captions
longer than a name, the story the game tells, and `idea` on the cover.
It never holds their notes, the private `intent` or a `why` they
didn't write, and the pictures are the re-encoded copies without camera or
location data. A game without pictures of theirs gets the comic made from the
game itself, as before ([COMIC.md](COMIC.md)). So does a post with a picture
that the preview scanner refuses. A post without topics gets its kind of game.

## After posting

- `PUT /v1/games/{id}/post` changes `idea`, `caption`, `topics` or
  `allow_remixes` of the caller's own post. What is left out stays. New words
  go through the screening list, and a post that matches it waits for a person.
- `PUT` and `DELETE /v1/games/{id}/comic` change or take down the comic.
- `POST /v1/games/{id}/visibility` with `private` takes the post down, its
  pictures too, and `public` puts it back as it was.
