---
title: Movie and show pages
description: Everything on a title's page, from playing and trailers to cast and crew, people's pages, related titles, box sets and seasons.
sidebar:
  order: 3
---

Click any poster to open its page. Everything Matinee knows about the title is here.

![A movie's page: poster, details, badges and buttons](../images/movie.webp)

## At the top

- **The basics:** year, age rating, length, TMDB's rating and genres.
<!-- since: v0.2.17 -->
- **Scores** from IMDb, Rotten Tomatoes and Metacritic, once an admin adds an OMDb key. See [IMDb, Rotten Tomatoes and Metacritic scores](/docs/getting-started/scores/).
<!-- /since -->
- **Badges** for the picture and sound, from [media analysis](/docs/server/media-analysis/): 4K, HDR10, Dolby Vision, Dolby Atmos, 5.1 and so on.
- **Audio and subtitle languages** in the file.
- **Tagline, description, director, writers, music and the main cast.** Click a name to see their [page](#people).

<!-- since: v0.2.15 -->
### Full descriptions

A long description is never lost. On a season's page each episode shows two lines of its description; **Read more** under it opens the rest in place, and **Show less** folds it again.

In the TV apps (from version 1.0.56) a title's page shows four lines of the description beside the buttons. When there's more, **READ MORE** sits under it: press Up from the buttons to reach it and select it to open **More details**, which starts with the whole description. A phone shows the whole description on the title's page already.

![A movie's page in the TV app, with Read more under a long description](../images/app-tv-read-more.webp)
<!-- /since -->

## The buttons

| Button | What it does |
| --- | --- |
| **Play** or **Resume from 47:00** | Starts playing, or picks up where you stopped. The bar next to it shows how far you got. |
| **Trailer** | Plays a trailer: one of your own trailer files, or one from YouTube via TMDB. Shown when there is one. |
| **Add to watch list** | Saves it to your [watch list](/docs/watching/watch-list/). |
| **Collections** | Adds it to (or takes it out of) one of your [collections](/docs/watching/collections/). |
| **Report a problem** | Tells an admin what's wrong: the picture, the sound, the wrong language, the subtitles, or the wrong title. Admins find reports under **Requests** (the inbox icon). With Box Office, problems with the copy itself fix themselves: see [Problems Box Office fixes by itself](/docs/server/radarr-and-sonarr/#problems-box-office-fixes-by-itself). |
| **More details** | Release date, studio, countries, budget and box office, awards, and the full crew. |
| **File details** | Everything about the file itself: see [File details](#file-details). |

![More details: release date, genres, studio, collection, budget and the crew](../images/more-details.webp)

<!-- since: v0.2.1 -->
Under the buttons, an **Extras** row lists the title's commentaries, behind-the-scenes videos, deleted scenes, featurettes and other special features from your files. See [Extras and commentaries](/docs/watching/extras/).
<!-- /since -->

<!-- since: v0.2.1 -->
### Versions

A movie or episode with more than one file, such as a 4K copy and a 1080p one, or the theatrical and the extended cut, has a **Version** menu next to the buttons. Each version shows its picture size, HDR, the cut its file name gives, the file size and the format. **Play** plays the one picked, and the browser remembers it for that title next time.

When you haven't picked one, Matinee plays the biggest picture that fits your screen, so a laptop gets the 1080p copy and a 4K TV the 4K one, and fewer streams need converting. Starting from Continue Watching or the home page picks the same way. Where you stopped, what you've watched and your rating are the same whichever version you play. See [Several versions of a movie](/docs/getting-started/organizing-media/#several-versions-of-a-movie) for naming them.

From version 1.0.27 the phone and TV apps pick the same way, and away from home they also leave out a version bigger than your connection takes. To play another version, use the **Version** button in the player, which carries on from the same place.
<!-- /since -->

<!-- since: v0.2.0 -->
### Mark as watched

**Mark as watched** ticks off a movie or episode you've seen elsewhere without playing it to the end, and takes it off Continue Watching. On a season or a show it marks every episode in it, so you can catch up on a show in one click. Once everything is watched, the button says **Mark as unwatched**, which clears the ticks and starts it again from the beginning.
<!-- /since -->

<!-- since: v0.1.9 -->
## Your ratings

The stars after the buttons are your own rating, from half a star to five. Tap the left half of a star for a half star, and tap your rating again to take it back. Ratings are yours alone: everyone in the household, and each [profile](/docs/household/profiles/), has their own. Albums, songs, audiobooks and podcasts can be rated too.

![A movie's buttons, with a rating of four stars](../images/rating.webp)

Sort a library by **My rating** to see your favourites first. If you moved from another media server, your ratings can [come with you](/docs/getting-started/switching/).

From app version 1.0.21, the [phone and TV apps](/docs/apps/phone-and-tv/) have the stars too, under the buttons on a title's page and on album, artist, audiobook and podcast pages. On a phone, tap the left half of a star for a half star, as in the browser. On a TV, go down to the stars and press select on one; press it again for half a star, and once more to take the rating back.

![Rating a movie in the TV app: four and a half stars](../images/app-tv-rating.webp)

![A movie's page in the phone app, rated four and a half stars](../images/app-phone-rating.webp)
<!-- /since -->

## Cast, box sets and more like this

Further down are the cast, with their photos and the parts they played, then the title's **box set** (a trilogy or a series of films, from TMDB) if it has one, and **More like this**: titles in your library that TMDB links to it, or that share its genres and keywords.

![Further down a movie's page: the cast, its box set, and More like this](../images/movie-more.webp)

Click a box set's name to see all its films, including where you are in the series.

![A box set with every film in the series](../images/box-set.webp)

## People

Every name links to a page with the person's photo, a short biography, and everything in your library they're in, with the part they played.

![A person's page: photo, biography and their titles in the library](../images/person.webp)

## Shows, seasons and episodes

A show's page has the same details plus its **seasons**. **Play** (or **Resume episode 3**) always starts the next episode you haven't finished.

![A show's page with its seasons](../images/show.webp)

A season lists its episodes with a still, the length, a short description, and a tick for each one you've watched.

![A season: episodes with stills and descriptions](../images/season.webp)

<!-- since: v0.2.18 -->
### Shuffle

**Shuffle** on a show's or season's page plays its episodes in random order, one after another, for as long as you like. A whole show's shuffle leaves out specials, and an episode it played lately waits until the rest have had a turn. Shuffling doesn't save your place, so Continue watching and Up next stay as they were.
<!-- /since -->

## File details

**File details** shows what's in the file: where it is on the server, its size and format, and each video, audio and subtitle track, with codecs, resolution, HDR, channels and languages.

![File details for a 4K HDR10 file with two audio tracks and two subtitle files](../images/file-details.webp)

An admin can click **Analyze again** after changing a file in place. Normally Matinee notices changes by itself.

## Trailers from YouTube

Trailers from TMDB play from YouTube. An admin who'd rather not offer them can turn off **Settings → Content → Trailers → Trailers from YouTube**; trailer files next to your media always show.

![The Trailers setting](../images/trailers.webp)
