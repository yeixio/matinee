---
title: Trakt
description: Connect your own Trakt account, so what you watch, rate and add to your watch list in Matinee shows on Trakt, and what you watch elsewhere comes back.
since: v0.2.18
sidebar:
  order: 6
---

[Trakt](https://trakt.tv) keeps one record of everything you watch, across every app and service. Each person on a Matinee server can connect their own Trakt account, and then:

- **Plays go to Trakt as they happen**, so Trakt shows what you're watching now, and a movie or episode you finish is added to your Trakt history.
- **Titles you mark watched**, and your **star ratings**, go to Trakt too.
- **What you watched elsewhere comes back**: movies and episodes on your Trakt history show as watched in Matinee, and ratings you made on Trakt show here.
- **Your watch list stays the same on both sides**: add or take off a movie or show on either side, and the other does the same.

Your Trakt sign-in is kept on your own Matinee server. Nothing goes through anyone else's servers.

## Before you start: the server's Trakt app

Trakt lets apps in only when they're registered with it, and each Matinee server registers its own, once. An admin does this; it's free and takes a couple of minutes.

1. Sign in to Trakt and open [trakt.tv/oauth/applications/new](https://trakt.tv/oauth/applications/new).
2. Name it **Matinee**. For **Redirect uri** enter `urn:ietf:wg:oauth:2.0:oob`, and tick **/checkin** and **/scrobble** under **Permissions**. Leave the rest empty.
3. Click **Save App**.
4. In Matinee, open **Settings → Add-ons → Trakt**, copy the app's **Client ID** and **Client Secret** into the boxes, and click **Save app**. Matinee checks them with Trakt before saving.

![Settings → Add-ons → Trakt, with an app saved](../images/trakt-app.webp)

You can also set `MATINEE_TRAKT_CLIENT_ID` and `MATINEE_TRAKT_CLIENT_SECRET` before Matinee starts (see [Configuration](/docs/server/configuration/)). An app saved in Settings wins over them; **Remove saved app** goes back to them.

## Connect your account

1. Open **Settings → You → Trakt** and click **Connect Trakt**. Matinee shows a code.
2. On any phone or computer, open [trakt.tv/activate](https://trakt.tv/activate), sign in to Trakt and enter the code.
3. Choose **Yes** to let Matinee use your account. The settings page carries on by itself.

![Settings → You → Trakt, showing the code to enter on trakt.tv](../images/trakt-code.webp)

The first sync starts straight away. After that, Matinee syncs every 20 minutes, and soon after you watch, rate or list something. **Sync now** syncs at once.

![Settings → You → Trakt, connected](../images/trakt-connected.webp)

Each account and each [profile](/docs/household/profiles/) connects its own Trakt account. The shared Home account on your network can't, since it's everyone's.

## What's synced, and what isn't

Titles are matched by their TMDB ids, so movies and shows Matinee couldn't [match online](/docs/getting-started/posters-and-details/), such as home videos, are left out. Music, audiobooks and podcasts aren't synced; Trakt keeps movies and TV only.

**Bring history and ratings from Trakt** (on by default) brings your Trakt history and ratings into Matinee. Turn it off and Matinee only sends to Trakt.

- Nothing in Matinee is ever marked unwatched by Trakt, and nothing is ever taken off your Trakt history. Marking something unwatched in Matinee leaves Trakt as it is.
- A title watched on both sides isn't counted twice.
- A rating changed on one side changes on the other. If it changed on both since the last sync, the newer one wins. Trakt rates out of 10 and Matinee in half stars out of 5, so ratings carry over exactly: 7 on Trakt is 3½ stars here.

**Keep the watch list the same** (on by default) keeps your [watch list](/docs/watching/watch-list/) and your Trakt watchlist in step. Titles on Trakt that aren't in your libraries stay on your Trakt list and don't show in Matinee. A free Trakt account holds a limited number of titles on its watchlist; when it's full, Matinee says so and keeps the rest only here.

## If something goes wrong

- **Trakt no longer accepts this sign-in**: you revoked Matinee on trakt.tv, or Trakt ended the sign-in. Click **Connect again**.
- **Trakt isn't set up on this server yet**: an admin needs to save the server's Trakt app first (above).
- **Trakt didn't accept this server's Trakt app**: the app was deleted on trakt.tv, or its secret changed. An admin saves it again under **Settings → Add-ons → Trakt**.

**Disconnect** signs Matinee out of your Trakt account. Your history, ratings and watch list stay as they are on both sides.
