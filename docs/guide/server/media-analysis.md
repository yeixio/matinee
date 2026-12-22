---
title: Media analysis
description: How Matinee learns each file's resolution, HDR, audio and subtitles in the background, and how to slow it down or pause it.
sidebar:
  order: 5
---

In the background, Matinee reads each file for what's inside: resolution, HDR (HDR10, HDR10+, HLG, Dolby Vision), codecs and bitrates, audio channels, Dolby Atmos and languages, subtitles, and where the credits start.

That's where the badges on titles come from, along with the **Quality** [filters](/docs/watching/browsing/#filters) (4K, HDR, Atmos…), the [File details](/docs/watching/title-pages/#file-details), and the timing of [Up next](/docs/watching/playing/#up-next).

<!-- since: v0.1.10 -->
Once every file is analyzed, Matinee goes on to listen to the start of each season's episodes for the intro they share, for [Skip intro](/docs/watching/skipping-intros/). **Find TV intros** on the same card turns that off, and shows how far it is.
<!-- /since -->

<!-- since: v0.1.14 -->
Then it finds where the end credits of episodes and movies start, by listening for the music a season's episodes share at their end and by looking for the picture going dark, for [Up next and Skip credits](/docs/watching/skipping-credits/). **Find end credits** turns that off, and shows how far it is.

It also listens to where the songs of each album meet, to find the albums that should play without a gap between songs, such as DJ mixes and live albums. See [Albums without gaps](/docs/watching/music/#albums-without-gaps).
<!-- /since -->

<!-- since: v0.2.18 -->
It also measures how loud each video's sound is, so [Volume boost](/docs/watching/playing/#volume-boost)'s Auto can bring quiet titles up. It listens to eight stretches of 45 seconds spread through a film instead of reading the whole file, which keeps it quick on network shares, and measures again only when a file changes.
<!-- /since -->

<!-- since: v0.1.11 -->
After that, it makes the small pictures players show above the seek bar while you scrub, at the same pace. The **Seek bar previews** card shows how far it is, and can make them only when a video is played, or not at all. See [Seek bar previews](/docs/watching/seek-previews/).
<!-- /since -->

![Media analysis: every file analyzed, with the Gentle, Normal and Off speeds](../images/media-analysis.webp)

## Gentle on your server

The analysis reads one file at a time at the lowest priority, waits while someone's watching something <!-- until: v0.2.4 -->being converted<!-- /until --><!-- since: v0.2.4 -->(see below)<!-- /since -->, and rests for a few minutes when files are slow to read.<!-- since: v0.2.4 --> When a network share stops answering altogether, as when the NAS is waking a sleeping drive or its mover is busy, the analysis, intro and credits detection, gapless listening and seek bar pictures all wait for the share instead of queuing more reads behind the stuck one, checking every 30 seconds; Server health shows them as resting until it answers.<!-- /since --> It looks at a file again only when the file changes, so after the first pass it has little to do.<!-- since: v0.2.4 --> Each job looks at a file once, and again only when the file changes. A file that times out while its share is answering is checked once more, by jumping to a few points in it: if those time out too, as they do in a damaged file, it counts as looked at: it's left alone until it changes, and [Server health](/docs/server/server-health/#background-jobs) lists the videos among them, so they don't cost a long read again. A timeout while the share isn't answering, or in a file whose jumps come back quickly, is a slow moment rather than damage, so that file is tried again later. For seek bar pictures of a big file, one slow jump is skipped, and a file whose end alone can't be read keeps its pictures up to there instead of counting as damaged.<!-- /since -->

<!-- since: v0.2.15 -->
### Copies that stop before their end

A download whose end was never written still has its header, so it says it runs the full length of the film, but its picture stops partway: a 1:44:24 film whose file ends at 37:36. Players then stop at that point and can't go on. The analysis finds these ahead of time. For each video it jumps near the end and reads a few frames, which reads only a few kilobytes of a whole file. When there's nothing there, it narrows down where the picture stops. A copy that stops more than a minute before its end is tagged **damaged**, and it's listed under **Videos that couldn't be read** in [Server health](/docs/server/server-health/#background-jobs). With **Replace damaged videos by themselves** on, it's reported to Box Office, which gets another copy (see [Problems Box Office fixes by itself](/docs/server/radarr-and-sonarr/#problems-box-office-fixes-by-itself)). Playing past that point says *this copy of the video stops at 37:36, before its end. Report a problem to get a complete copy*, rather than the player stopping without a reason.

After you update, the analysis looks at every file once more to check for this, at the same gentle pace.
<!-- /since -->


Admins can see its progress under **Settings → Libraries → Media analysis** and pick a speed:

| Speed | |
| --- | --- |
| **Gentle** (default) | One file every few seconds<!-- until: v0.2.4 -->, and none while the server is converting something for playback<!-- /until -->. |
| **Normal** | Files back to back, still at the lowest priority. Good for the first pass over a new library. |
| **Off** | Paused until you turn it back on. |

On a big library the first pass on Gentle takes a while; switch to Normal to hurry it along. Everything works in the meantime, and titles get their badges as they're reached.

<!-- since: v0.2.4 -->
## Pause while something plays

**Pause while something plays**, on by default, has the analysis, intro and credits detection, gapless listening,<!-- since: v0.2.18 --> loudness measuring,<!-- /since --> seek bar pictures and the scheduled [full rescans](/docs/server/new-files/#full-rescans) wait while anyone is watching or listening, whether the server converts the stream or plays the file as it is. Playback then has the disks and the network to itself, which matters most with big files on a network share. Work carries on when nothing is playing; a paused player doesn't count. Scans you start with **Scan**, and new files found by watching library folders, still go ahead.

Turn it off under **Settings → Libraries → Media analysis** to have the background work keep going during playback, at the speed you picked above.
<!-- /since -->
