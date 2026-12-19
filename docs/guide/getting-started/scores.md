---
title: IMDb, Rotten Tomatoes and Metacritic scores
description: Show what movies and shows scored on IMDb, Rotten Tomatoes and Metacritic on their pages, with a free OMDb key.
since: v0.2.17
sidebar:
  order: 4
---

A movie's or show's page can show what it scored on three sites people check before they press Play:

- **IMDb**: the IMDb user rating, out of 10.
- **Rotten Tomatoes**: the Tomatometer, the share of critics' reviews that are positive.
- **Metacritic**: the Metascore, a weighted average of critics' reviews, out of 100.

![A movie's page with its IMDb, Rotten Tomatoes and Metacritic scores under the title](../images/scores.webp)

The scores sit under the year, age rating and length. A green dot means a good score, amber a mixed one and red a poor one, by each site's own bands: Rotten Tomatoes counts 60% and up as fresh, and Metacritic shows 61 and up green and below 40 red. In the web player, the IMDb score opens the title's page on IMDb. A site with no score for a title is left out, and a title with none shows no scores at all.

Matinee looks the scores up through [OMDb](https://www.omdbapi.com/), by each title's IMDb id, which comes with its [details from TMDB](/docs/getting-started/posters-and-details/). Each server uses its own free OMDb key, so you need a TMDB key first.

## Get a key

1. Open [omdbapi.com/apikey.aspx](https://www.omdbapi.com/apikey.aspx), pick **FREE (1,000 daily limit)**, and enter your email address.
2. OMDb emails you the key with a link to turn it on. **Open that link**, or OMDb turns the key down.
3. Copy the key from the email.

## Give it to Matinee

As an admin, open **Settings → Content → Scores**, paste the key and click **Save key**. Matinee checks the key with OMDb and starts looking up scores for every library right away, with no restart.

![Settings → Content → Scores, with a key saved](../images/scores-key.webp)

You can also set `MATINEE_OMDB_KEY` before Matinee starts (see [Configuration](/docs/server/configuration/)). A key saved in Settings wins over it; **Remove saved key** goes back to it.

## How long it takes

A free key looks up 1,000 titles a day. A library bigger than that fills in over a few days: when the day's lookups run out, Matinee stops and carries on with the next scan. If you'd rather it went faster, OMDb's paid keys allow many more.

Scores move while a title is new and hardly at all later, so Matinee checks a title again every two weeks in its first year, and every six months after that. A title matched again to another film is looked up again straight away.

## In the apps

The phone, tablet and TV apps show the same scores under the facts on a title's page, from app version 1.0.57. On a TV they're there to read: they take no focus, so the remote goes from the facts straight to the buttons.

![A movie's page in the TV app, with its scores under the facts](../images/app-tv-scores.webp)
