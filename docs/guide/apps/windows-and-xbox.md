---
title: Windows and Xbox
description: The Matinee app for Windows PCs and Xbox from the Microsoft Store, how it finds your server, and how to get around with a keyboard or a controller.
since: v0.2.17
sidebar:
  order: 1
---

Matinee is in the Microsoft Store as **[Matinee: Home Media Player](https://apps.microsoft.com/detail/9PFNM9B6MG34)**, one app for Windows PCs and Xbox consoles. It's a one-time purchase that covers both. The server stays free and open source; buying the app is how the project is funded.

| | What you get |
| --- | --- |
| Windows PCs | The [tablet layout](/docs/apps/phone-and-tv/#on-a-tablet) in a window: the sidebar, and a title's details beside the library. Windows 10 (October 2018 Update) or later, on Intel, AMD and Arm PCs. |
| Xbox | The [TV screens](/docs/apps/phone-and-tv/), driven by the controller. Xbox One and Xbox Series X\|S. |

![Home on a TV, as the Xbox app shows it](../images/app-tv-home.webp)

## Connecting to your server

Open the app on your home network and it looks for Matinee by itself, across the network the way the Samsung and LG TV apps do, so it can take a few seconds. With one server, the app goes straight to it. With several, it lists them.

If it doesn't find yours (for example, the server is on another network, or Docker without host networking), type its address, such as `192.168.1.20:7171` or `https://matinee.example.com`. [Your home network](/docs/server/home-network/) explains how finding the server works.

At home you can watch [without signing in](/docs/server/home-network/#watching-without-signing-in), as the server's Home account. Sign in for your own watch history and watch list, and to watch away from home. On an Xbox, sign-in starts with a code that you approve on your phone or in a browser: see [Signing in a device](/docs/apps/signing-in/).

## On a Windows PC

The app works like the phone and tablet apps, with the mouse or a touch screen. In the player, a keyboard helps too:

| Key | Does |
| --- | --- |
| Space | Play and pause |
| Left and right arrows | Back and ahead |
| F | Fill the screen, and back |
| M | Mute |
| P | Picture in picture |

Use your phone as the remote for Matinee on a TV from here as well: Settings → Remote. See [Your phone as a remote](/docs/apps/phone-remote/).

## On an Xbox

The controller moves around the TV screens:

| Button | Does |
| --- | --- |
| D-pad or left stick | Move |
| A | Pick (OK) |
| B | Back. On the first screen, B closes the app. |
| Menu | Play and pause |
| Left and right bumpers | Back and ahead |

[Games](/docs/server/games/) take the controller over while they play: hold **View** and **Menu** (Select and Start) for 2 seconds to leave one.

The Xbox app plays films and shows in H.264, so the server converts other video for it. Adaptive quality, on by default, keeps that light on a slow server: see [Streaming quality](/docs/server/streaming-quality/).

## What's different from the phone apps

- **No downloads.** The app streams from your server; [downloads](/docs/apps/downloads/) are for phones and tablets.
- **No casting.** The PC or the Xbox is already the screen. To put Matinee on another TV, [cast from your phone](/docs/apps/casting/).
- **No voice assistant.** Windows and Xbox don't let apps answer by voice.

[Features on each app](/docs/apps/features/) has the full list, with Windows and Xbox in their own columns.
