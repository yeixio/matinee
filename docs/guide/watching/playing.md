---
title: Playing
description: The player's controls and shortcuts, subtitles, resuming, the next-episode countdown, the sleep timer, and how Matinee gets any file to play.
sidebar:
  order: 4
---

Press **Play** on any movie or episode. The player fills the window; move the mouse or press a key to bring up the controls.

![The player with its controls showing: seek bar, play, skip, volume, time, subtitles and fullscreen](../images/player.webp)

## Controls and shortcuts

| | Button | Key |
| --- | --- | --- |
| Play or pause | ▶ | <kbd>Space</kbd> or <kbd>K</kbd> |
| Back or forward 10 seconds | ↺ ↻ | <kbd>←</kbd> <kbd>→</kbd> |
| Mute | 🔈 | <kbd>M</kbd> |
| Subtitles on or off | CC | <kbd>C</kbd> |
| Fullscreen | ⛶ | <kbd>F</kbd> |
| Leave the player | ← at the top left | <kbd>Esc</kbd> |

Drag along the bar at the bottom, or click anywhere on it, to jump.

<!-- since: v0.1.11 -->
Hover over the bar, or drag it, to see a picture of that moment above it before you jump. See [Seek bar previews](/docs/watching/seek-previews/).
<!-- /since -->

## Subtitles

<!-- since: v0.2.1 -->
The subtitles button opens with **Off** and **On**. **On** picks the best track for you and shows which one: a full track in the first of [your languages](#when-subtitles-come-on) that the file has, plain over SDH, and text over pictures. **More subtitles** lists every track, the ones inside the file and the [files next to it](/docs/getting-started/organizing-media/#subtitles), for when you want a particular one.
<!-- /since -->

![The subtitles menu: Off, On with English, and More subtitles](../images/player-subtitles.webp)

Matinee remembers the language you pick and uses it again for the next episode and the next film. Text subtitles (SRT, WebVTT, ASS) are drawn by the player, so they stay sharp at any size. Picture subtitles from Blu-rays and DVDs can't be drawn that way, so Matinee burns them into the picture while it converts the video.

<!-- since: v0.1.4 -->
In the [phone and TV apps](/docs/apps/phone-and-tv/#watching-on-a-tv), subtitles and the sound track are in the player too: on a TV, press down on the remote while something plays.
<!-- /since -->

<!-- since: v0.1.10 -->
No subtitles in your language? Once an admin sets up subtitle search, **Find subtitles…** under **More subtitles** looks for them online. See [Finding subtitles](/docs/watching/finding-subtitles/).
<!-- /since -->

<!-- since: v0.2.1 -->
### Styled subtitles (ASS/SSA)

Anime and fan-subtitled releases often come with ASS or SSA subtitles: signs placed over the picture, colors, karaoke, and fonts carried inside the MKV. The web player draws these the way they were made, with the file's own fonts, while the video still plays as it is. Your size and color choices below don't change them, since their look is part of the release. A browser that can't draw them shows the words as plain subtitles instead.

In the [phone and TV apps](/docs/apps/phone-and-tv/), **More subtitles** lists a styled copy of these tracks, marked **Converts video**: the server draws the styling into the picture as it streams.
<!-- /since -->

<!-- since: v0.2.1 -->
### When subtitles come on

Under **Settings → You → Subtitles** you choose when subtitles show, and Matinee keeps the choice on your server, so it follows you to every browser and app:

- **Never**: subtitles stay off, even forced lines a file asks to show.
- **Only forced lines** (the starting choice): just the lines meant for everyone, such as signs or a scene in another language.
- **When the sound isn't in my language**: full subtitles when a film plays in a language that isn't one of yours, and only forced lines when it is. Good for watching foreign films without switching subtitles on every time.
- **Always**: full subtitles whenever a file has them in one of your languages.

List your languages in the order you want them: Matinee uses the first one a file has. With none listed, it uses the language the app is in. Picking subtitles in the player changes your choice too: **Off** turns them off for next time, and picking a language puts it first.<!-- since: v0.2.4 --> The title you picked them in also [remembers the exact track](#which-sound-and-subtitles-a-video-starts-with).<!-- /since -->

### How subtitles look

The same page sets the **size**, **color**, **edges** (a shadow or an outline that keeps light lines readable on bright scenes), how solid the **box behind the words** is, and whether they sit at the bottom or **higher up**, clear of a TV's edge. A sample shows how they'll look. This works for text subtitles; picture subtitles keep the look they came with.

### Subtitles out of step

When a file's subtitles come too early or too late, open the subtitles menu while they show and use **Timing** to move them earlier or later in steps of a tenth of a second. The setting is kept for that title in this browser, and **Back to the file's timing** clears it.

Most of the time you won't need to: Matinee lines subtitle files up with the audio on its own, and **Sync to audio** below **Timing** does it for any subtitles in one press. See [Syncing subtitles to the audio](/docs/watching/syncing-subtitles/).

In the [phone and TV apps](/docs/apps/phone-and-tv/) (from version 1.0.27), **Show subtitles** is under Settings, and the player's subtitles menu has **Subtitle style** (each press of a row moves on to the next size, color and so on) and **Timing**. They use the same choices as the web, and timing is kept per title on each device.
<!-- /since -->

<!-- since: v0.2.1 -->
## Audio delay

A soundbar, an AV receiver or Bluetooth headphones can put the sound a little behind the picture, and now and then a file is out of sync itself. The audio delay button (the sound waves next to the moon) moves the sound against the picture in steps of 25 milliseconds, up to two seconds either way. **Sound earlier** fixes sound that comes after the lips move; **Sound later** fixes sound that comes first. On a keyboard, <kbd>[</kbd> makes it earlier and <kbd>]</kbd> later.

The delay belongs to the browser you set it in, since it's usually about that computer's speakers, so every title plays with it. When one file is off instead, tick **Just for this title** to keep the delay for that title only. **No delay** sets it back to none.

While there's a delay, the server sends the sound moved (only the sound is converted; a picture your browser plays as it is stays as it is), so playback starts again from the same spot a moment after you stop pressing.

From version 1.0.27 the phone and TV apps have **Audio delay** in the player too (the timer button on a phone, in the player's menu on a TV). Press **Sound earlier** or **Sound later** until the sound matches; each phone or TV keeps its own, and **Just for this title** works the same way.
<!-- /since -->

<!-- since: v0.2.4 -->
An audio delay is for your speakers or one odd file, not for every film. When an iPhone, iPad or Apple TV plays a 4K or HDR film as it is (HEVC or AV1), the server now lines the sound up with the picture itself. Before, the sound could come up to a second or two early after you resumed or skipped, by a different amount each time, so a delay set to make up for it was wrong the next time. If you set one for that, set it back to **No delay**.
<!-- /since -->

<!-- since: v0.2.2 -->
## Clear voice

When the dialogue is too quiet and the explosions too loud, turn on **Clear voice** in the same menu as the audio delay (the sound waves button). The server then mixes the sound down to stereo with the centre channel, where films put the dialogue, brought forward and the rumble channel left out, and evens out loud and quiet moments. It helps most with 5.1 and 7.1 films on TV speakers, phones and laptops, and late at night.

Clear voice belongs to the browser, phone or TV you turn it on in, so every film and show there plays with it until you turn it off. While it's on, the sound comes through the server (the picture stays as it is when your device plays it), so playback starts again from the same spot when you switch it. The phone and TV apps have it from version 1.0.28, at the top of the audio delay menu.

<!-- /since -->

<!-- since: v0.2.18 -->
## Volume boost

Some films, shows and home videos are mastered much quieter than everything else, so even with the TV or phone turned all the way up you strain to hear them. **Volume boost**, in the same sound menu as Clear voice, makes them louder:

- **Off** plays the sound as it is.
- **Auto** brings a quiet title up to a normal listening level (about -16 LUFS) and leaves titles that are already loud enough alone, so you can leave it on for everything. It adds at most 12 dB, so a nearly silent file doesn't turn into hiss.
- **+3 dB**, **+6 dB** and **+10 dB** add that much, whatever the title.

![The sound menu with Volume boost set to Auto, under Clear voice and above the audio delay](../images/player-volume-boost.webp)

A boost never distorts: the sound ends in a limiter that holds peaks just under full volume instead of letting them clip. It works together with Clear voice and the audio delay.

Auto knows how loud each video is because [media analysis](/docs/server/media-analysis/) measures it in the background, listening to a few minutes spread through each film rather than reading the whole file. Until a video is measured, Auto adds 6 dB.

**What you pick while watching is kept** for that title, for your profile, on every device, and in a show it carries on to the next episodes, so a quiet series stays boosted. Everything else starts with your default, under **Settings → Playback → Volume boost**, which is Off until you change it.

A browser, phone or TV can't play louder than its own full volume, so a boosted title plays through the server, which raises the sound and leaves the picture as it is when your device plays it. When Auto finds a title loud enough, nothing is added and it plays as it is. The phone and TV apps have Volume boost from version 1.0.58, in the audio delay menu.
<!-- /since -->

<!-- since: v0.2.1 -->
## Audio tracks

When a file has more than one audio track, such as another language or a director's commentary, the **Audio** button in the player lists them all. Picking another track plays it through the server from the same spot. A title page's [Extras](/docs/watching/extras/#commentaries) row starts a movie with its commentary straight away.
<!-- /since -->

<!-- since: v0.2.4 -->
### Which sound and subtitles a video starts with

Many files carry several audio tracks, and the one marked as the file's default isn't always the one you want: a film can start with a dub in another language. Matinee picks for you instead, the same way in the browser and in every app:

1. **What you picked last time.** Change the sound or the subtitles while you watch and Matinee remembers it for that title, for your profile. Play it again on any device and it starts the way you left it. In a show, your pick carries on to the next episodes in the same language, so switching an anime to Japanese with English subtitles once is enough. Each person and profile keeps their own picks.
2. **Your language.** Otherwise the sound is in the language Matinee shows you, which is the one under **Settings → You → Language**, or your browser's or device's when that's set to Automatic. When the file has nothing in your language, it plays in the title's original language, and failing that, the file's own default.
3. **The best track in that language.** When a file has several tracks in the language, Matinee takes the best one: Dolby Atmos or DTS:X first, then the most channels (7.1 over 5.1 over stereo), then the better format (lossless over Dolby Digital Plus over Dolby Digital over AAC). Commentaries and audio description only play when you pick them.

Subtitles start as your choices under [When subtitles come on](#when-subtitles-come-on) say, measured against the sound Matinee picked: with **When the sound isn't in my language**, an English film you hear in English starts without them.

Matinee knows a file's tracks once [media analysis](/docs/server/media-analysis/) has looked at it; until then, a new file starts with its own default. A track other than the file's default plays through the server, so a browser may convert the sound for it. The phone and TV apps switch tracks on the device itself when they can.
<!-- /since -->

## Picking up where you left off

Matinee saves your place as you watch, for you alone (or your [profile](/docs/household/profiles/)). Stop on the TV and carry on in the browser, or the other way round. A title counts as watched once you're past the credits, or past 92% if Matinee can't tell where the credits start.

<!-- since: v0.1.10 -->
## Skip intro

While a TV episode's intro plays, **Skip intro** in the bottom corner jumps past it. Matinee finds intros by itself, and can skip them for you too. See [Skipping intros](/docs/watching/skipping-intros/).
<!-- /since -->

## Up next

When an episode's closing credits start, a card offers the next episode with a 10-second countdown. **Play now** starts it straight away and **Cancel** goes back to the episode's page. The countdown waits while the video is paused.

![The Up next card over the end of an episode, counting down to the next one](../images/up-next.webp)

After three episodes in a row with nobody touching anything, Matinee asks **Still watching?** instead of counting down. At the end of a show's last episode, it suggests a related show you haven't finished.

<!-- until: v0.1.14 -->
Matinee finds where the credits start from the file's chapters (a chapter called *Credits*, *End Credits* or *Outro* in the second half of the file). Without one, the card shows 30 seconds before the end.
<!-- /until -->

<!-- since: v0.1.14 -->
Matinee finds where the credits start by itself: from the file's chapters, by listening for the music a season's episodes share at their end, or by looking for the picture going dark. When it can't tell, the card shows 30 seconds before the end. At the end of a movie, or when nothing comes next, **Skip credits** jumps past them instead. See [Skipping credits](/docs/watching/skipping-credits/).
<!-- /since -->

<!-- since: v0.2.18 -->
At the end of a movie, a **You might like** card suggests a few titles from your library instead, with the next film in its series first. See [Picks at the end of a movie](/docs/watching/end-of-movie-picks/).
<!-- /since -->

You choose how this works for you under **Settings → You → Playback**: turn off **Play the next episode**, or turn on **Skip the countdown** to go straight on when the credits start. Your choice follows you to the apps.<!-- since: v0.1.14 --> Podcasts have their own choice there, **Keep playing podcasts**: see [Playing on to the next episode](/docs/watching/podcasts/#playing-on-to-the-next-episode).<!-- /since -->

![The Playback settings](../images/playback.webp)

<!-- since: v0.1.1 -->
## Sleep timer

The moon button in the player's controls sets a sleep timer: **15**, **30**, **45**, **60** or **90 minutes**, or the **end of this episode** (or movie). The button shows the time left while it runs. Pick **Off** to cancel it, or pick a time again to start over from now.

![The sleep timer menu, set to 30 minutes](../images/player-sleep.webp)

Over its last 30 seconds the sound fades out, then the player pauses where you are, so you pick up from there next time. A timer keeps running into the next episode when [Up next](#up-next) plays it. Set to the end of an episode, it plays no next episode: the episode counts as watched and the player closes. Leaving the player turns the timer off.

The [phone and TV apps](/docs/apps/phone-and-tv/#sleep-timer) have the same timer.

<!-- /since -->
<!-- since: v0.1.1 -->
## Controlled from another device

The player can be paused, moved or started from [Home Assistant](/docs/server/home-assistant/). When that happens it says so for a moment, such as **Controlled from Home Assistant**. Each browser counts as one player; the tab with a video open, or with music playing, is the one that listens. [Who signs in, and when](/docs/household/signing-in/#who-can-control-which-player) says who may control it.

<!-- /since -->
<!-- since: v0.1.5 -->
A [Wear OS watch](/docs/apps/wear-os/) or an [Apple Watch](/docs/apps/apple-watch/) can control the player too: it says **Controlled from** with the watch's name.

<!-- /since -->
<!-- since: v0.1.4 -->
## When the server restarts or updates

If the server goes away while you watch, for an update, a restart or a network hiccup, the player doesn't give up. It says what's going on and picks up where you were once the server is back:

- **The server is restarting** when the server said it was shutting down, which usually means an update. Matinee says so the moment it starts, and what's already loaded often carries the picture through.
- **Can't reach the server** when it went quiet without saying why: it crashed, lost power, or this device lost its connection.

Once the server answers again, playback carries on from the same spot. A short note says what happened: **The server was updated to** a new version, or **The server restarted**. A connection that only dropped for a moment just carries on.

After three minutes without the server, the player stops trying and offers **Try again**. The [phone and TV apps](/docs/apps/phone-and-tv/) do the same.

<!-- /since -->
<!-- since: v0.1.5 -->
Music and audiobooks do it too, in the browser and in the apps. A card at the top of the screen says why the song or book stopped, and once the server is back it carries on from the same moment, with the same queue, or the same place in the book. See [Music](/docs/watching/music/#when-the-server-restarts) and [Audiobooks](/docs/watching/audiobooks/#when-the-server-restarts).

<!-- /since -->

## How any file gets to play

Browsers and devices can't play every kind of video file, so Matinee does whatever is cheapest for each one:

1. **Plays it as it is**, when the device can. Seeking is instant and the server does no work.
2. **Repackages it**, when the video is H.264 but the container isn't one the device takes (an MKV in a browser, for example). This costs almost nothing.
3. **Converts it while you watch** with FFmpeg, for everything else, such as HEVC a browser can't decode or picture subtitles to burn in. Matinee uses the server's GPU if it has one. See [Hardware transcoding](/docs/server/transcoding/).

<!-- since: v0.1.5 -->
When an admin turns on [adaptive quality](/docs/server/streaming-quality/), the player also has a **Quality** button. **Auto** plays the file as it is and moves to a lighter stream if the connection can't keep up; you can also pick a fixed quality such as **480p**, or **Original**.

<!-- /since -->
You don't pick any of this; it happens on its own. The [File details](/docs/watching/title-pages/#file-details) show a file's codecs if you want to know which it'll be.
