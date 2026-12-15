---
title: Music
description: Browse artists, albums, songs and record labels, listen to radio stations, make playlists, line up a queue, read along with lyrics, and keep music playing while you browse.
sidebar:
  order: 7
---

A music library opens on an overview: albums you played lately, albums added lately, and your artists. The tabs along the top list every **Artist**, **Album** or **Song**, and **Shuffle all** plays the whole library in a random order.

![The Music library's overview, with recently added albums and the artists](../images/music.webp)

## Albums and artists

An album's page lists its songs. Click the big **Play** button to play it from the top, **Shuffle** to mix it up, or any song to play from there. The song that's playing has moving bars beside it. Below the songs are the artist's other albums.

![An album page with its songs, and the player along the bottom](../images/album.webp)

An artist's page has their albums, newest first, and plays or shuffles every song they have.

![An artist page with their albums](../images/artist.webp)

<!-- since: v0.1.16 -->
## Record labels

When your albums name the record label they came out on, the **Labels** tab lists every label in the library, each with a few of its covers. A label's page has the artists on it and its albums, newest first. **Play** plays them album by album, and **Shuffle** mixes every song on the label. An album's page names its label under the title; click it to open the label's page.

![The Labels tab, with a tile of album covers for each label](../images/labels.webp)

![A label's page, with its artists and albums](../images/label.webp)

From version 1.0.25 the phone and TV apps have the **Labels** tab and label pages too, and an album's page leads to its label.

The label comes from the songs' tags: `LABEL` or `ORGANIZATION` in FLAC, Ogg and Opus files, and the publisher (`TPUB`) in MP3s. Taggers that look up your albums online, such as MusicBrainz Picard, and most music stores fill it in for you. The same label spelled differently, such as `ANJUNADEEP` and `Anjunadeep`, lands on one page. Albums already in your library get their label on the next scan, and the tab shows up once any album has one.
<!-- /since -->

<!-- since: v0.1.16 -->
## Radio stations

Internet radio stations live in your music library too, on the **Radio** tab. Click a station's logo to play it. It plays live, so there's a **Live** badge where the seek bar would be, and when the station says what song is on, its name shows under the station's. Pause and play again to pick up from what's on now.

![The Radio tab: your stations, then trance stations found in the station directory](../images/radio.webp)

To add stations, search **Find stations** by name or pick a genre, then click **Add** next to one. The station directory is [Radio Browser](https://www.radio-browser.info/), a free list of stations kept by its community. A station that isn't listed can be added under **Add by stream address**: paste the address of its stream (Icecast or SHOUTcast), or of a `.pls` or `.m3u` playlist from the station's website, and give it a name if you like. Matinee checks the stream plays before adding it. Hover over a station to rename or remove it.

![A station playing in the full player, with the song that's on](../images/radio-playing.webp)

From version 1.0.25 the phone apps have the **Radio** tab too: tap a station to play it, find and add stations below yours, and hold a station to remove it. The station and its song show on the lock screen and in the car. On a TV, the **Radio** tab plays the stations you've added, with the song that's on in the player.

Everyone who can see the library can listen; the household's grown-ups add, rename and remove stations. The server plays each station for you, so stations work from anywhere you reach Matinee, and the stream's address stays on the server. Stations that only stream as HLS (`.m3u8`) can't be added yet. A stream on your own network, rather than the internet, needs `MATINEE_PODCASTS_HOME_NETWORK=true` (see [Configuration](/docs/server/configuration/)).
<!-- /since -->

<!-- since: v0.1.1 -->
## Music keeps playing while you browse

The player sits along the bottom of every page, so you can look around Matinee, or pick the next album, without stopping the song. It has shuffle, back, play, next, repeat, the volume, and a bar to move around the song. Repeat goes from off, to the whole queue, to just this song.

On a phone, the player sits above the tabs with the song, play and next. Tap it for the full player.

<!-- since: v0.2.3 -->
To stop the music and put the player away, click **×** at the right end of the player, or at the top left of the full player. On a phone, the **×** sits next to play and next. The player comes back the next time you play something.

![On a phone, the player above the tabs with play, next and × (phone)](../images/phone-music-player.webp)
<!-- /since -->

The media keys on your keyboard, headphones and lock screen work too, and show the song and its cover. Matinee remembers what you were listening to: come back later and it's ready where you stopped.

## The full player and the queue

Click the cover in the player (or the queue button beside the volume) for the full player: the cover large, the controls, and the queue of what's playing next. Drag songs in the queue to change the order, click one to jump to it, or remove it with **×**. **Clear** empties the rest of the queue. Press **Esc** or the arrow at the top to go back.

![The full player, with the queue beside the cover](../images/now-playing.webp)

On a phone, the button at the top right switches between the cover and the queue.

<!-- since: v0.1.14 -->
## Lyrics

The **Lyrics** button at the top of the full player shows the song's words instead of the queue (on a phone, instead of the cover). When the words are timed, they follow the song: the line being sung lights up and stays near the middle, and three dots fill in during a break. Click a line to play from there. Scroll to read ahead; after a few seconds the words catch up with the song again. Words without times just scroll.

![The full player showing a song's words, the line being sung lit up](../images/lyrics.webp)

Matinee looks for a song's words in these places, and uses the first timed ones it finds:

1. A `.lrc` file next to the song with the same name, such as `01 Opening Credits.lrc` beside `01 Opening Credits.flac`. A `.txt` file with the same name works too, for words without times.
2. The song's own tags. Most taggers can save lyrics into the file, timed or not.
3. Online, if an admin turned it on (see below).

If there are only untimed words, those show. A `.lrc` added later shows up within a few minutes, with no scan needed.

### Looking up lyrics online

An admin can turn on **Look up lyrics online** in **Settings → Content → Lyrics**. It's off until then. For songs without timed words of their own, the server then asks [LRCLIB](https://lrclib.net), a free, open lyrics database that needs no account. Your server asks it directly, and sends only each song's artist, title, album and length. What it finds is kept on the server, so each song is looked up once; a song it doesn't have is tried again after a week. Words from LRCLIB say so under them.

![Settings → Content → Lyrics](../images/settings-lyrics.webp)
<!-- /since -->

<!-- since: v0.2.15 -->
## Play on another player

**Play on**, in the bar along the bottom and in the full player, hands what's playing to another player: a TV app, a phone, or an [Air-Mixer](/docs/server/air-mixer/) speaker group. It lists your players that are online (an admin sees everyone's). Pick one and the song carries on there from the same place, and the browser pauses. A radio station starts live, and a book carries on from the same place in the book. The home guest and kids profiles are asked to sign in first.
<!-- /since -->

## Play next and Add to queue

The **⋯** button on any song, album or artist has:

- **Play next**, which puts it right after the song that's playing.
- **Add to queue**, which puts it at the end.
- **Go to album** and **Go to artist**.

Shuffle mixes what's left in the queue and keeps the song that's playing; turning it off puts the queue back in order.

<!-- since: v0.1.14 -->
## Albums without gaps

Some albums are made to play straight through, with no gap between songs: DJ mixes, live albums, and albums where one song runs into the next. Matinee plays the songs of these albums as one continuous stream, so the music never stops between them. The song names, the time and the queue still move along song by song, and next, back and the seek bar work as usual.

Matinee finds these albums by itself. It reads the tags first (a gapless flag from iTunes, a release type of DJ mix or live, or a title or genre like **DJ Mix** or **Mixed by**), and otherwise listens to where songs meet: on a continuous album, one song is still playing when the next one starts. It does this in the background after a scan, an album at a time, alongside the [media analysis](/docs/server/media-analysis/).

To decide for yourself, use the **Play without gaps** button on the album's page. It's lit when the album plays without gaps; hover over it to see when Matinee turned it on for you. Turn it on or off, and Matinee remembers it for that album, for everyone in your household, on every device. Setting it back to what Matinee heard leaves the decision to Matinee again.

![An album page with Play without gaps turned on](../images/album-gapless.webp)

A few things to know:

- Shuffle and repeat one play songs one at a time, as usual.
- The stream is made on the server and sent as high quality AAC, so these albums use a little of the server's processor while they play, like any song your browser can't play by itself.
- Albums you've downloaded to a phone play from the downloads, one song at a time.
- Songs that already end in silence keep it, so turning this on for an ordinary album does no harm.

The phone and TV apps play these albums without gaps too, from app version 1.0.24. On a phone the switch is in an album's **⋯** menu; on a TV it's the **Play without gaps** button on the album's page.
<!-- /since -->

<!-- since: v0.1.7 -->
## Playlists

Playlists are songs you put together in your own order. They're yours alone: everyone who signs in, and each [profile](/docs/household/profiles/), has their own. Devices at home that haven't signed in share one set for the household.

The **Playlists** tab in a music library lists them, and the overview shows them too. Click **New playlist** to make an empty one, then add songs to it.

![The Playlists tab, with a card to make a new one](../images/playlists.webp)

To add to a playlist, pick **Add to playlist** in the **⋯** menu of any song, album or artist, then pick the playlist, or **New playlist** to make one with them on it. An album adds all its songs in order, and an artist adds every song they have. A song can be on a playlist more than once.

![Picking a playlist to add an album to](../images/add-to-playlist.webp)

A playlist's page has **Play** and **Shuffle**, **Rename** and **Delete playlist**. Drag songs by the handle at their left to change the order, or use **Move up** and **Move down** in a song's **⋯** menu. **Remove from playlist** takes a song off; it stays in your library. Deleting a playlist doesn't delete any music either.

![A playlist's page with its songs](../images/playlist.webp)

**Save as playlist** above the queue in the full player keeps what's playing and what's up next as a new playlist.

Songs your profile can't see, such as in a library a kids profile doesn't have, don't show or play from a playlist.

<!-- /since -->

## On the phone apps

The [phone apps](/docs/apps/phone-and-tv/) have the same library, album and artist pages, a player above the tabs, and a full player with the queue. Music keeps playing when you lock the phone or switch apps, with the song on the lock screen, and downloaded albums play offline.

<!-- /since -->

<!-- since: v0.1.7 -->
From version 1.0.19 the phone apps have playlists too: the **Playlists** tab, **Add to playlist** in the menu of any song, album or artist (tap **⋯** or hold a song), and **Save as playlist** above the queue. On a playlist's page, **⋯** renames or deletes it, and each song's menu moves it up or down or removes it.
<!-- /since -->

<!-- since: v0.1.14 -->
From version 1.0.24 the phone apps show lyrics too: tap the microphone at the top of the full player, and the words take the cover's place. Tap a line to play from there; tap the microphone again for the cover.
<!-- /since -->

<!-- since: v0.1.3 -->
## The visualizer

The visualizer fills the screen with the song that's playing: bars that jump with it, a halo round the cover, or rings that pulse with the beat. Open it with the visualizer button at the top of the full player. The left and right arrow keys, or the button at the top right, change the look, and Matinee remembers the one you pick. **Space** pauses, and **Esc** closes it. The buttons and the song's name fade away after a few seconds; move the mouse to bring them back.

![The visualizer's bars](../images/visualizer.webp)

![The halo round the cover](../images/visualizer-halo.webp)

On a phone, tap the visualizer button at the top of the full player. Tap the look's name to change it, and tap anywhere to show or hide the buttons.

The visualizer moves in time with the music on every device, even a TV, because the server listens to each song and works out how loud its bass, middle and treble are, moment by moment. It does that the first time anyone opens the visualizer on a song (and for the next song in the queue while it's open), which takes a moment, then keeps the result. Until it's ready, and for songs a phone plays offline, a slow wave fills in.

## On a TV

Apple TV and Android TV have the same music library as the browser, with **Overview**, **Artists**, **Albums** and **Songs** along the top and **Shuffle all**. An album or artist page has **Play** and **Shuffle**, and selecting a song plays the album from there. Hold select on a song for **Play next**, **Add to queue**, **Go to album** and **Go to artist**.

<!-- since: v0.1.7 -->
From version 1.0.19 a **Playlists** tab lists your playlists, and a playlist's page has **Play**, **Shuffle** and its songs. Make and change playlists on the web or a phone; the TV plays them.

![A playlist on a TV](../images/app-tv-playlist.webp)
<!-- /since -->

The music keeps playing while you browse. What's playing shows at the top of the screen, next to the server's name; select it for the player. The player has the cover, how far along the song is, shuffle, back, play, next and repeat, and the queue in a row below it, where selecting a song plays it now. The play/pause button on the remote plays and pauses the music from any screen.

![The music player on a TV](../images/app-tv-music.webp)

<!-- since: v0.1.7 -->
From version 1.0.19 you can scrub through the song with the remote. Press up from the player's buttons to reach the bar under the song's name; a dot shows on it. Then left and right go back or ahead 10 seconds (hold to go faster), and a swipe on the Siri Remote does the same. Presses in a row add up: the time under the bar shows where you'll land, and the song moves there once you stop pressing. Select on the bar plays or pauses, and down goes back to the buttons. The rewind and fast forward buttons on remotes that have them skip 10 seconds from anywhere in the player. This works on Apple TV, Android TV, and Samsung and LG TVs.

![Scrubbing through a song on a TV](../images/app-tv-music-scrub.webp)
<!-- /since -->

<!-- since: v0.1.14 -->
From version 1.0.24, **Lyrics** in the player shows the song's words across the screen beside its cover, the line being sung lit up. Play/pause or select pauses, left and right go back or ahead 10 seconds, and back returns to the player.

![A song's words on a TV](../images/app-tv-lyrics.webp)
<!-- /since -->

**Visualizer** in the player opens the visualizer; left and right on the remote change its look, and play/pause or select pauses.

![The visualizer on a TV](../images/app-tv-visualizer.webp)

<!-- /since -->

<!-- since: v0.1.5 -->
## When the server restarts

Updating or restarting the server doesn't lose your music. What's already loaded keeps playing, and if the song runs out before the server is back, a card at the top of the screen says **The server is restarting** or **Can't reach the server**. Once it answers, the song carries on from the same moment, with the rest of the queue as it was, and a short note says whether the server was updated or restarted. After three minutes the player offers **Try again**. The phone and TV apps do the same.

<!-- /since -->

## Covers and artist photos

Matinee uses `cover.jpg` or `folder.jpg` in an album's folder, or a cover embedded in the music files, and `artist.jpg` in an artist's folder. Anything missing comes from MusicBrainz, the Cover Art Archive and Wikidata, which need no key. To use only your own files, set `MATINEE_MUSICBRAINZ=false`.

<!-- since: v0.1.3 -->

Cover names can be in any case and can be `.jpg`, `.jpeg`, `.png` or `.webp`: `Folder.JPG`, `front.png`, `AlbumArt_…_Large.jpg` and an image with "cover" or "front" in its name all count, and so does the only image in a folder. Back covers, disc scans and booklet pages don't. For an album split into `CD 1` and `CD 2` folders, put the cover in the album's folder above them.

Albums tagged as a compilation without an album artist are filed under **Various Artists**, so their songs stay on one album with one cover.

### Finding missing covers

When covers are missing, check the album's folder first: a cover added after the album was scanned is picked up on the next scan. To look again for everything that's missing, an admin opens **Settings → Libraries**, finds the music library, and clicks **Find artwork**. Matinee scans the library's folders and looks up every artist and album without a picture of its own on MusicBrainz again, even ones it couldn't match before. Covers show up as they're found; with a big library that takes a while, since MusicBrainz answers about one question a second.

![Find artwork on a music library in Settings](../images/find-artwork.webp)

Online lookups go by the album and artist names in your tags. An edition note like "(Deluxe Edition)" or "[2011 Remaster]" is tried with and without, and an album without a cover of its own in the Cover Art Archive takes the cover of one of its releases. If an album still has none, fix its tags, or add a `cover.jpg`.

<!-- /since -->

<!-- since: v0.1.7 -->
### How albums are matched online

Files tagged with MusicBrainz Picard, Lidarr or beets carry the MusicBrainz id of their album, and Matinee uses it to find the exact album, and the cover of the very release you have. That's the surest way to get every cover: tag your music with one of them, or turn on tag writing in Lidarr.

Without ids, Matinee goes by the names in your tags and copes with messy ones:

- Notes about the copy, like "(CD 2)", "- Disk 1", "(SAMPLE)", "(Promo)" or "[FLAC]", come off the title.
- The artist's name comes off the start or end, so "Perfecto Fluoro- Oakenfold" is found as "Perfecto Fluoro".
- A title a letter or two off, like "Fluro", is matched to the artist's album that's closest to it, and to one with a longer title only when the year agrees.
- A DJ mix or compilation filed under its DJ, like "Cream Anthems 2001", is matched to the Various Artists album of that name and year.

Albums still without a cover are looked up again every month, as the online databases keep growing. Updating to this version looks again for every album without a cover, and reads the ids from the files of albums scanned before, once, on the next scan.

<!-- /since -->

<!-- since: v0.1.7 -->
### Picking a cover yourself

When an album has the wrong cover, or none, an admin can pick one. In the browser, click the cover on the album's page (**Change cover** shows when you point at it). In the phone apps, tap or long-press the cover.

![Picking a cover for an album](../images/cover-picker.webp)

Matinee looks online for covers to pick from, with no key needed:

- **Cover Art Archive:** the front cover of each edition MusicBrainz knows about, with its date, country and format, so you can pick the CD, the vinyl or the deluxe edition.
- **Apple and Deezer:** their store covers for albums with that name by that artist.

Click one to use it. If none is right, paste the address of an image you found online and click **Use**, or, in the browser, **Upload an image** from your computer (JPEG, PNG, WebP or GIF, up to 20 MB).

The server keeps the cover you pick, so it stays through scans, restarts and updates, even when a `cover.jpg` turns up in the album's folder later. To undo it, open the picker again and click **Use the automatic cover**: Matinee looks in the folder, the files and online again, as it does for any album.

TVs show the cover you picked, but picking one happens in the browser or a phone app.

<!-- /since -->

## Tags

Artist, album, track number and title come from the tags in your files, so tag them with your favorite tagger before adding them. Without tags, Matinee uses the [folder and file names](/docs/getting-started/organizing-media/#music).

<!-- since: v0.1.7 -->
### Soundtracks and compilations

An album is filed under its album artist tag. A soundtrack or compilation whose files don't have one still shows as one album: songs in the same folder with the same album name stay together. The album goes under the artist the folder is named for, such as `Some Composer/Some Film (2001)`, when that artist has songs on it, and under **Various Artists** otherwise. Each song keeps its own artist, which the album page shows under the song's title, and the player names while it plays.

Albums split up by an older version join up again on the next scan of the library, with nothing to do on your part.
<!-- /since -->
