---
title: Streaming quality
description: Adaptive quality steps the picture down on a slow connection instead of stopping to buffer. Pick a quality in the player, keep phones and mobile data light, and cap streams away from home.
since: v0.1.5
sidebar:
  order: 3
---

On a slow or busy connection (a phone on mobile data, a hotel's Wi-Fi, a crowded network at home) a film can play faster than it arrives, and the player stops to buffer. **Adaptive quality** fixes that: the picture steps down to a lighter stream when the connection struggles and back up when it recovers, the way the big streaming services work.

<!-- until: v0.2.14 -->
It's off until an admin turns it on, because it asks more of the server.

<!-- /until -->
<!-- since: v0.2.14 -->
It's on unless an admin turns it off, because it keeps playback going on any connection and any server. A server updated from an older version turns it on too, unless an admin had turned it off by hand.

<!-- /since -->
## Turning it on or off

In **Settings → Streaming → Transcoding**, **Adaptive quality** turns it on or off, and **Quality steps** picks the steps players can use:

| Step | Picture | Video | Sound |
| --- | --- | --- | --- |
| 1080p | up to 1920 wide | 8 Mbps | stereo, 192 kbps |
| 720p | up to 1280 wide | 4 Mbps | stereo, 128 kbps |
| 480p | up to 854 wide | 1.5 Mbps | stereo, 96 kbps |
| 360p | up to 640 wide | 0.7 Mbps | stereo, 96 kbps |

![Settings → Streaming → Transcoding with adaptive quality on, all four quality steps picked and a 720p limit away from home](../images/adaptive-quality.webp)

## Picking a quality

With adaptive quality on, the player has a **Quality** button next to the subtitles. It shows what's playing, such as **Auto · 720p**.

![The player's quality menu: Auto, 1080p, 720p, 480p, 360p and Original](../images/player-quality.webp)

- **Auto** (the default) plays the file as it is when the device can, just as before. If it keeps stopping to buffer, the player moves to an adaptive stream at the same spot and says so. A file the device can't play as it is goes straight to the adaptive stream.
- **A fixed step**, such as **480p**, always plays at that quality. Handy to save mobile data.
- **Original** plays the file as it is, or as close to it as the device allows, and never steps down.

The phone and TV apps have the same **Quality** choice from version 1.0.14: on a phone it's the gauge at the top of the player, on a TV it sits under the progress bar with Audio, Subtitles and Sleep timer.

<!-- since: v0.2.14 -->
## Phones and mobile data

There's no point sending a 4K film's full stream to a phone's small screen, least of all over mobile data. So **Auto** sends no more than a device gains from:

- **On a phone**, Auto goes up to **1080p**. A file that's bigger, or heavier than 1080p's 8 Mbps, plays through an adaptive stream instead of as it is.
- **On mobile data** away from home, Auto goes up to **720p**, about 1.8 GB an hour instead of several.

The quality menu says when one of these applies, such as *On mobile data, Auto goes up to 720p*. Picking a quality in the menu, or **Original**, goes past them. Tablets, computers and TVs aren't limited, and neither is a phone on the home Wi-Fi beyond the phone limit.

Admins change both in **Settings → Streaming → Transcoding**: **Auto on phones, at most** and **Auto on mobile data, at most**. **No limit** turns either one off. They only steer Auto, so they need adaptive quality on.

The web player knows mobile data where the browser says (Chrome on Android does, and so does any browser with its data saver on). The phone and tablet apps always know.

<!-- /since -->
## Limit away from home

**Limit away from home** sets the best quality a device gets when it isn't on your home network, for a slow upload at home or someone's data plan. Anything better is converted down to it, and the player only offers steps up to it. The limit works even with adaptive quality off: a file over it plays as one converted stream at the limit.

Devices on the home network are never limited. See [Home network](/docs/server/home-network/) for how Matinee tells them apart.

## What it costs the server

An adaptive stream converts the picture into every step at once, so each one counts as several encodes:

- **With a GPU** (see [Hardware transcoding](/docs/server/transcoding/)), every step you picked is made, and a modern GPU handles a few viewers at once easily.
- **Without a GPU**, an adaptive stream makes two steps: the best one that fits the film and one from the middle, so the CPU can keep up.
<!-- since: v0.2.14 -->
- **Without a GPU, 4K HDR films start at 720p.** Decoding a 4K picture and making it SDR is the heaviest thing a server does: an ordinary CPU, like an older Mac mini's, only manages it at about real time for 1080p, so the player keeps catching up and stalling. At 720p it runs nearly twice as fast. Servers with 16 or more CPU threads keep 1080p.
- **Matinee learns what your CPU can do.** About 45 seconds into each conversion on the CPU it checks how far ahead of the player it is. Too close, and the next conversions of files like it (as big, and as HDR) start a step lower (two when it was slower than real time); with lots to spare, a step comes back. A player that keeps buffering on Auto starts its stream again on its own, so it gets the lighter one. Picking a quality in the player still gets that quality.
- **Slow servers get a head start.** For 4K HDR on the CPU, or a kind of file your CPU has struggled with before, playback starts once about 12 seconds are ready (waiting at most 20 seconds), so the player starts a little later but doesn't keep stopping to buffer.
<!-- /since -->
- Steps bigger than the file are left out: a 720p episode is never made in 1080p.
- Files that play as they are cost nothing extra. Auto only converts when the connection, the limit or the device needs it.

Each adaptive stream counts as someone watching, so [media analysis](/docs/server/media-analysis/) waits for it as for any other.

<!-- until: v0.2.14 -->
:::tip
On a Raspberry Pi or a small NAS without a GPU, leave adaptive quality off and set a limit away from home instead. Converting to one step is the lightest way to keep remote playback smooth.
:::
<!-- /until -->
<!-- since: v0.2.14 -->
:::tip
On a Raspberry Pi, an older Mac mini or a small NAS without a GPU, keep adaptive quality on: Matinee sizes its streams to what the CPU keeps up with. A limit away from home lightens remote playback further.
:::
<!-- /since -->
