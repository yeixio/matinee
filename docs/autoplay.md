# Auto-play

When an episode's closing credits start, every Matinee player shows an
**Up next** card for the next episode with a 10-second countdown, then plays
it. This page is the shared behaviour for the web player and the apps.

## When the card shows

1. Where the closing credits start, from `endCredits.startMs` on the item
   (see [credits.md](credits.md)): a chapter, the music a season's episodes
   share at their end, or the picture going dark. Credits with something
   after them (`endCredits.endMs` set) leave the card for the end, so that
   plays. Servers before `endCredits` only had `mediaInfo.creditsMs`, from
   chapters; the server still fills that in from what it found, for older
   apps, when the credits run to the end.
2. Otherwise 30 seconds before the end.
3. Videos under two minutes only get it at the end.

Seeking back to before that point takes the card away again.

## What it offers

`GET /api/v1/items/{id}/next` answers with:

- `next`: the next episode in the season, else the first episode of the
  following season. Specials (season 0) lead only to other specials, and
  regular seasons never lead into specials.
- `similar`: after a show's last episode, a related show the person hasn't
  finished (else any related title). Players offer to open its page; it
  never plays by itself.
- `picks`: after a movie, or a show's last episode, up to six titles from the
  library the person hasn't watched, best first: the next film in its
  collection (else an earlier one not yet watched), then related titles
  (the same scoring as `GET /items/{id}/related`). Only titles the person
  may see count (kids ratings, a friend's libraries). Left out when the
  person turned `suggestPicks` off. Players show them on a **You might
  like** card; nothing plays by itself.

## The card

- **Countdown:** "Up next", the episode's still, show, `S1 · E2 · Title`,
  "Playing in N". **Play now** starts it at once. **Cancel** leaves for the
  episode's details page. The countdown pauses while the video is paused.
  If the episode ends first, the next one starts straight away.
- **Still watching?** After 3 episodes in a row played by the countdown with
  nobody pressing, clicking or tapping anything, the card asks instead of
  counting down: **Keep watching** or **Stop** (back to the details page).
  The video keeps going to the end and then waits.
- **You might like:** the first of `picks` large with **Have a look** and
  **Close**, the rest as a small row of posters that each open their page
  (phones keep to the first). Close hides it for the rest of the credits.
  **Skip credits** stays, under the card. Servers before `picks` send only
  `similar`, shown the same way on its own. A sleep timer set to the end of
  the title shows no card.

Moving on marks the episode watched. Reaching the credits also counts as
watched on the server, like passing 92% does.

When no Up next card shows at the credits (a movie, a show's last episode,
auto-play off, or a closed card), players offer **Skip credits**; see
[credits.md](credits.md). It also shows under a **You might like** card.

## Settings

`GET`/`PUT /api/v1/me/playback` holds each person's choices, on every device:

- `autoPlay` (default on): offer the next episode with the countdown. Off
  means no card; the player ends as it always did.
- `binge` (default off): skip the countdown and go straight into the next
  episode when the credits start. "Still watching?" still applies.
- `suggestPicks` (default on): offer `picks` at the end of a movie or a
  show's last episode.
