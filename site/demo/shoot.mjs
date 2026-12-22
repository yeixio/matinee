// Takes the user guide's screenshots (docs/guide/images) from a real Matinee
// server running on the demo library. Run it after a change to the web
// player that the guide shows:
//
//   cd site && pnpm install && pnpm shots            # every screenshot
//   pnpm shots home movie                            # just these
//
// Needs Go, FFmpeg and Playwright's Chromium. The first run makes the demo
// library in demo/.cache, which takes a few minutes.

import { mkdirSync, rmSync, writeFileSync } from 'node:fs'
import http from 'node:http'
import path from 'node:path'
import { chromium } from 'playwright'
import { cover } from './art.mjs'
import { capture, desktop, phone, sleep } from './capture.mjs'
import { onAir, stations } from './catalog.mjs'
import { feedURL, guideURL, stationFound } from './fake-podcasts.mjs'
import { addLibraries, admin, api, cache, origin, overseerrURL, podcastsPort, setUp, startServer } from './server.mjs'

const { media, stop } = await startServer()
const browser = await chromium.launch()
const { open, dress, shot } = capture(browser, { origin, only: new Set(process.argv.slice(2)), paths: media })

/** Opens a Settings group, such as 'libraries' or 'you'. */
const settings = async (page, group) => {
  await page.goto(`${origin}/settings/${group}`)
  await sleep(500)
}
/** A settings section, by its heading. */
const section = (page, heading) => page.locator('section').filter({ has: page.getByRole('heading', { name: heading, exact: true, level: 2 }) }).first()

let token
// Whether a screenshot was asked for (all of them when none were named).
const only = new Set(process.argv.slice(2))
const wanted = (name) => only.size === 0 || only.has(name)

/** Signs in as Home Assistant does, with a code an admin approves, and returns its token. */
async function homeAssistant() {
  const code = await api(null, 'POST', '/auth/device', { deviceName: 'Home Assistant', platform: 'homeassistant' })
  await api(token, 'POST', `/auth/device/${code.userCode}/approve`)
  return (await api(null, 'POST', '/auth/device/token', { deviceCode: code.deviceCode })).token
}
const find = async (title, kinds = ['movie', 'show']) => (await api(token, 'GET', `/search?q=${encodeURIComponent(title)}`)).find((i) => i.title === title && kinds.includes(i.kind))
const children = async (id) => {
  const r = await api(token, 'GET', `/items/${id}/children`)
  return r.items ?? r
}

try {
  // --- First run: create the admin, add a library ---
  {
    const page = await open(desktop)
    await page.goto(origin)
    await page.getByLabel('Username').waitFor()
    await page.getByLabel('Username').fill(admin.username)
    await page.getByLabel('Password').fill(admin.password)
    await shot(page, 'setup')
    await Promise.all([page.waitForResponse((r) => r.url().endsWith('/setup') && r.request().method() === 'POST'), page.getByRole('button', { name: 'Create account' }).click()])
    await page.context().close()
  }
  token = (await api(null, 'POST', '/auth/login', admin)).token
  await api(token, 'PUT', '/analysis', { mode: 'normal' })
  {
    const page = await open(desktop, token)
    await settings(page, 'libraries')
    await page.getByRole('button', { name: 'Add a library' }).click()
    await page.getByRole('button', { name: 'Movies', exact: true }).click()
    await page.locator('form button', { hasText: 'Movies' }).last().click() // the folder
    await sleep(500)
    await page.getByRole('button', { name: 'Use this folder' }).click()
    await shot(page, 'add-library', { target: section(page, 'Libraries') })
    await page.locator('form').getByRole('button', { name: 'Add a library' }).click()
    await sleep(1000)
    await page.context().close()
  }
  const libs = await addLibraries(token, media)
  if (wanted('edit-library')) {
    // A second disk of TV shows, added to the same library.
    const disk2 = path.join(media, 'TV (disk 2)')
    mkdirSync(path.join(disk2, 'Lantern Row'), { recursive: true })
    const page = await open(desktop, token)
    await settings(page, 'libraries')
    await page.getByRole('button', { name: 'Edit TV Shows' }).click()
    await page.locator('form button', { hasText: 'TV (disk 2)' }).last().click()
    await sleep(500)
    await page.getByRole('button', { name: 'Use this folder' }).click()
    await shot(page, 'edit-library', { target: section(page, 'Libraries') })
    await page.getByRole('button', { name: 'Cancel' }).click()
    await page.context().close()
    rmSync(disk2, { recursive: true, force: true })
  }

  // What the screenshots show: something half-watched, a few watched, a
  // watch list, a second person and a kids profile.
  const lm = await find('The Long Matinee')
  const crumb = await find('Crumb Street')
  const [s1] = await children(crumb.id)
  const eps = await children(s1.id)
  await api(token, 'PUT', `/items/${eps[0].id}/progress`, { positionMs: 0, played: true })
  await api(token, 'PUT', `/items/${eps[1].id}/progress`, { positionMs: 0, played: true })
  await api(token, 'PUT', `/items/${eps[2].id}/progress`, { positionMs: 14 * 60000, played: false })
  await api(token, 'PUT', `/items/${lm.id}/progress`, { positionMs: 47 * 60000, played: false })
  const velvet = await find('Velvet Static')
  await api(token, 'PUT', `/items/${velvet.id}/progress`, { positionMs: 71 * 60000, played: false })
  for (const t of ['Northbound', 'Harbor Lights', 'Last Reel']) await api(token, 'PUT', `/items/${(await find(t)).id}/progress`, { positionMs: 0, played: true })
  for (const t of ['A Quiet Orbit', 'Signal Fires', 'Salt & Cedar', 'The Projectionist']) await api(token, 'PUT', `/watchlist/${(await find(t)).id}`)
  await api(token, 'POST', '/users', { username: 'alex', password: 'alex-password', isAdmin: false })
  await api(token, 'POST', '/users', { username: 'jo', password: 'jo-password', isAdmin: false })

  // --- Watching ---
  {
    let page = await open(desktop, token)
    await page.goto(origin)
    await shot(page, 'home')
    await page.mouse.wheel(0, 700)
    await shot(page, 'home-rows')

    await page.goto(`${origin}/library/${libs.movies.id}`)
    await shot(page, 'library')
    await page.getByRole('button', { name: 'Filters', exact: true }).click()
    await sleep(400)
    await page.getByRole('dialog').getByRole('button', { name: 'Science Fiction' }).click().catch(() => {})
    await shot(page, 'filters')
    await page.keyboard.press('Escape')

    await page.goto(`${origin}/search`)
    await page.getByRole('searchbox').or(page.getByRole('textbox')).first().fill('harbor')
    await shot(page, 'search')

    // Scores come after the details; wait for them to be looked up.
    for (let i = 0; i < 40 && !(await api(token, 'GET', `/items/${lm.id}`)).scores; i++) await sleep(250)
    await page.goto(`${origin}/item/${lm.id}`)
    await shot(page, 'movie')
    await shot(page, 'scores', { target: page.locator('h1').locator('..') })
    await page.getByRole('heading', { name: 'Cast' }).scrollIntoViewIfNeeded()
    await page.mouse.wheel(0, 500)
    await shot(page, 'movie-more')
    await page.getByRole('button', { name: 'More details' }).click()
    await shot(page, 'more-details', { target: page.getByRole('dialog') })
    await page.keyboard.press('Escape')
    await page.getByRole('button', { name: 'File details' }).click()
    // The demo files are stills at one frame every ten seconds; show what a real film would.
    await dress(page, { '0.1 fps': '23.976 fps', '96.2 MB': '58.4 GB', '103 kb/s': '62.8 Mb/s' })
    await shot(page, 'file-details', { target: page.getByRole('dialog') })
    await page.keyboard.press('Escape')
    if (wanted('rating')) {
      await page.evaluate(() => window.scrollTo(0, 0))
      await page.getByRole('button', { name: '4 out of 5', exact: true }).click()
      const stars = page.getByRole('group', { name: /Your rating/ })
      await stars.waitFor()
      await page.mouse.move(0, 0)
      await shot(page, 'rating', { target: stars.locator('..') })
      await api(token, 'DELETE', `/items/${lm.id}/rating`)
    }

    await page.goto(`${origin}/person/1`)
    await shot(page, 'person')

    await page.goto(`${origin}/item/${crumb.id}`)
    await shot(page, 'show')
    await page.goto(`${origin}/item/${s1.id}`)
    await shot(page, 'season')
    if (wanted('spoilers')) {
      // Hide spoilers: episodes not watched yet, blurred and named by number.
      await api(token, 'PUT', '/me/playback', { spoilers: 'all' })
      await page.goto(`${origin}/item/${s1.id}`)
      await shot(page, 'spoilers', { target: section(page, 'Episodes') })
      await api(token, 'PUT', '/me/playback', { spoilers: 'off' })
    }

    await page.goto(`${origin}/watchlist`)
    await shot(page, 'watch-list')

    await page.goto(`${origin}/collections`)
    await shot(page, 'collections')
    await page.getByRole('button', { name: 'New smart collection' }).click()
    await sleep(500)
    await shot(page, 'smart-collection')
    await page.keyboard.press('Escape')
    await page.goto(`${origin}/box-set/901`)
    await shot(page, 'box-set')

    const album = await find('Signal Fires', ['album'])
    await page.goto(`${origin}/library/${libs.music.id}`)
    await shot(page, 'music')
    if (album) {
      await page.goto(`${origin}/item/${album.id}`)
      await page.getByRole('button', { name: 'Play' }).first().click()
      await page.evaluate(() => window.scrollTo(0, 0))
      await sleep(1500)
      await shot(page, 'album')
      if (wanted('album-gapless')) {
        // Play without gaps, turned on: the row of buttons under the title.
        await api(token, 'PUT', `/items/${album.id}/gapless`, { gapless: true })
        const page = await open(desktop, token)
        await page.goto(`${origin}/item/${album.id}`)
        const toggle = page.getByRole('switch', { name: 'Play without gaps' })
        await toggle.waitFor()
        await shot(page, 'album-gapless', { target: toggle.locator('..') })
        await page.context().close()
        await api(token, 'PUT', `/items/${album.id}/gapless`, { gapless: null })
      }
      if (wanted('cover-picker')) {
        // Covers found online, as the picker lists them; the demo server is offline.
        const svg = (hue, name) => 'data:image/svg+xml,' + encodeURIComponent(cover(202, 'Signal Fires', name, hue))
        const options = [
          ['Cover Art Archive', 'Signal Fires', '2021-04-16 · US · CD', 0],
          ['Cover Art Archive', 'Signal Fires', '2021 · GB · 12" Vinyl', 40],
          ['Cover Art Archive', 'Signal Fires (Deluxe)', '2022-11-18 · XW · Digital Media', 300],
          ['Apple', 'Signal Fires · Aurora Static', '2021', 200],
          ['Apple', 'Signal Fires (Live) · Aurora Static', '2023', 120],
          ['Deezer', 'Signal Fires · Aurora Static', '', 260],
        ].map(([source, title, detail, hue], i) => ({ url: `https://covers.example/${i}.jpg`, thumb: svg(hue, 'Aurora Static'), source, title, detail }))
        // Its own page, so the album's player below starts as it always has.
        const page = await open(desktop, token)
        await page.goto(`${origin}/item/${album.id}`)
        await page.route('**/api/v1/items/*/covers', (route) => route.fulfill({ json: { options, chosen: false } }))
        await page.getByRole('button', { name: 'Change cover' }).click()
        await page.getByRole('dialog').getByText('Deezer').waitFor()
        await shot(page, 'cover-picker', { target: page.getByRole('dialog') })
        await page.context().close()
      }
      await page.getByRole('button', { name: 'Open the player' }).click()
      await sleep(1200)
      await shot(page, 'now-playing')
      // The visualizer, a few seconds in, when the song has got going.
      await page.getByRole('button', { name: 'Visualizer' }).click()
      await sleep(3000)
      await shot(page, 'visualizer')
      await page.keyboard.press('ArrowRight')
      await sleep(1500)
      await shot(page, 'visualizer-halo')
      await page.keyboard.press('ArrowLeft')
      await page.keyboard.press('Escape')
      // The song's words, from the .lrc next to it, a few lines in.
      await page.getByRole('button', { name: 'Lyrics' }).click()
      await page.locator('[aria-current="true"]').waitFor()
      await sleep(1500)
      await shot(page, 'lyrics')
      await page.getByRole('button', { name: 'Lyrics' }).click()
      await page.keyboard.press('Escape')
      await page.goto(`${origin}/item/${album.artistId}`)
      await sleep(1000)
      await shot(page, 'artist')
    }

    // Record labels, from the songs' tags: every label, then one label's page.
    if (wanted('labels') || wanted('label')) {
      await page.goto(`${origin}/library/${libs.music.id}?view=labels`)
      await sleep(1000)
      await shot(page, 'labels')
      await page.goto(`${origin}/library/${libs.music.id}?${new URLSearchParams({ view: 'labels', label: 'Lantern Records' })}`)
      await sleep(1000)
      await shot(page, 'label')
    }

    // Radio: a few stations added, the directory's trance stations, then
    // one playing, saying its song. Its own page, so the album above keeps
    // playing for the shots after.
    if (wanted('radio') || wanted('radio-playing')) {
      for (const [i, st] of stations.entries()) {
        if (!st.added) continue
        const f = stationFound(podcastsPort, i)
        await api(token, 'POST', '/stations', { libraryId: libs.music.id, url: f.url, name: f.name, image: f.favicon, homepage: f.homepage, tags: st.tags })
      }
      const radio = await open(desktop, token)
      await radio.goto(`${origin}/library/${libs.music.id}?view=radio`)
      await radio.getByRole('button', { name: 'Trance', exact: true }).click()
      await radio.getByText('Northern Pulse').waitFor()
      await sleep(1000)
      await shot(radio, 'radio')
      await radio.getByRole('button', { name: 'Play Harbor Lights FM' }).click()
      // The first song title comes a few seconds into the stream.
      await radio.getByText(new RegExp(onAir.join('|'))).first().waitFor({ timeout: 20_000 })
      await radio.getByRole('button', { name: 'Open the player' }).click()
      await sleep(1200)
      await shot(radio, 'radio-playing')
      await radio.context().close()
    }

    // Live TV: the made-up public channels from three countries with a
    // guide, one playing, the guide, and adding channels in Settings.
    if (wanted('live-tv') || wanted('live-guide') || wanted('live-settings')) {
      const src = await api(token, 'POST', '/live/sources', { name: 'Public channels', iptvOrg: { countries: ['US', 'GB', 'CA'] }, guideUrl: guideURL(podcastsPort) })
      for (let i = 0; i < 100; i++) {
        const [s] = (await api(token, 'GET', '/live/sources')).filter((x) => x.id === src.id)
        if (s.programs > 0) break
        await sleep(200)
      }
      const { channels: list } = await api(token, 'GET', '/live/channels')
      const page = await open(desktop, token)
      await page.goto(`${origin}/live?channel=${list[0].id}`)
      await page.locator('video').waitFor()
      await page.waitForFunction(() => (document.querySelector('video')?.currentTime ?? 0) > 1, null, { timeout: 30_000 })
      await sleep(800)
      await shot(page, 'live-tv')
      await page.goto(`${origin}/live?view=guide`)
      await page.getByText('Morning Desk').first().waitFor().catch(() => {})
      await sleep(1000)
      await shot(page, 'live-guide')
      await settings(page, 'live-tv')
      await page.getByRole('button', { name: 'Add channels' }).click()
      for (const [label, q, pick] of [['Countries', 'united', 'United Kingdom'], ['Countries', 'can', 'Canada'], ['Categories', 'new', 'News']]) {
        await page.getByLabel(label, { exact: true }).fill(q)
        await page.getByRole('button', { name: pick }).click()
      }
      await sleep(400)
      await shot(page, 'live-settings', { target: section(page, 'Live TV') })
      await page.context().close()
    }

    // Playlists: two made from songs across albums, then adding to one.
    {
      const songs = await api(token, 'GET', `/libraries/${libs.music.id}/items?kind=track&sort=title`)
      const pick = (n, step) => songs.filter((_, i) => i % step === 0).slice(0, n).map((s) => s.id)
      const drive = await api(token, 'POST', '/playlists', { name: 'Night drive', items: pick(9, 2) })
      await api(token, 'POST', '/playlists', { name: 'Sunday morning', items: pick(6, 3).reverse() })
      await api(token, 'POST', '/playlists', { name: 'Focus', items: [] })
      await page.goto(`${origin}/library/${libs.music.id}?view=playlists`)
      await sleep(1000)
      await shot(page, 'playlists')
      await page.goto(`${origin}/playlist/${drive.id}`)
      await sleep(1000)
      await page.evaluate(() => window.scrollTo(0, 0))
      await shot(page, 'playlist')
      if (album) {
        await page.goto(`${origin}/item/${album.id}`)
        await sleep(800)
        await page.getByRole('button', { name: 'More options' }).first().click()
        await page.getByRole('menuitem', { name: 'Add to playlist' }).click()
        await sleep(600)
        await shot(page, 'add-to-playlist', { target: page.getByRole('dialog') })
        await page.keyboard.press('Escape')
      }
    }

    // Audiobooks: an hour into the first book of a series.
    const tide = await find('The Tide Keeper', ['book'])
    if (tide && libs.audiobooks) {
      await api(token, 'PUT', `/items/${tide.id}/progress`, { positionMs: 63 * 60000 })
      // The album above is still playing; close its player first.
      const close = page.getByRole('button', { name: 'Close player' })
      if (await close.count()) await close.first().click()
      await page.goto(`${origin}/library/${libs.audiobooks.id}`)
      await sleep(1000)
      await shot(page, 'audiobooks')
      await page.goto(`${origin}/item/${tide.id}`)
      await page.getByRole('button', { name: 'Resume' }).click()
      await page.evaluate(() => window.scrollTo(0, 0))
      await sleep(1500)
      await shot(page, 'book')
      await page.getByRole('button', { name: 'Open the player' }).click()
      await sleep(1200)
      await shot(page, 'book-player')
      await page.keyboard.press('Escape')
    }

    // Podcasts: three shows from the stand-in host, two followed, one
    // episode part-way through and one played (see docs/guide/watching/podcasts.md).
    if (['podcasts', 'podcast', 'podcast-player', 'podcasts-add', 'podcast-browse', 'podcast-search'].some(wanted)) {
      // A fresh page, so the book above isn't in the player.
      await page.context().close()
      page = await open(desktop, token)
      const lib = await api(token, 'POST', '/libraries', { name: 'Podcasts', kind: 'podcasts', paths: [] })
      await api(token, 'PUT', '/integrations/podcastindex', { key: 'DEMOKEY0000000000000', secret: 'demo-secret-0000000000000000000000000000' })
      const shows = []
      for (const i of [0, 1, 2]) shows.push(await api(token, 'POST', '/podcasts', { libraryId: lib.id, feedUrl: feedURL(podcastsPort, i) }))
      await api(token, 'DELETE', `/podcasts/${shows[2].id}/follow`)
      const booth = await children(shows[0].id)
      await api(token, 'PUT', `/items/${booth[1].id}/progress`, { positionMs: 18 * 60000 })
      await api(token, 'PUT', `/items/${booth[2].id}/progress`, { positionMs: 0, played: true })

      await page.goto(`${origin}/library/${lib.id}?view=shows`)
      await sleep(1000)
      await shot(page, 'podcasts')
      await page.goto(`${origin}/item/${shows[0].id}`)
      await page.getByRole('button', { name: 'Resume' }).or(page.getByRole('button', { name: 'Play latest' })).first().click()
      await page.evaluate(() => window.scrollTo(0, 0))
      await sleep(1500)
      await shot(page, 'podcast')
      await page.getByRole('button', { name: 'Open the player' }).click()
      await page.getByRole('button', { name: 'Show notes' }).click().catch(() => {})
      await sleep(1200)
      await shot(page, 'podcast-player')
      await page.keyboard.press('Escape')
      await page.getByRole('button', { name: 'Close player' }).first().click()
      // The library opens on Search.
      await page.goto(`${origin}/library/${lib.id}`)
      await sleep(1000)
      await shot(page, 'podcasts-add')
      await page.getByRole('button', { name: 'TV & film' }).click()
      await sleep(1200)
      await shot(page, 'podcast-browse')
      await page.getByRole('searchbox').or(page.getByPlaceholder('Search podcasts')).first().fill('film')
      await page.keyboard.press('Enter')
      await sleep(1200)
      await shot(page, 'podcast-search')
    }
    await page.context().close()
  }

  // --- The player ---
  {
    const page = await open(desktop, token)
    const harbor = await find('Harbor Lights')
    await api(token, 'PUT', `/items/${harbor.id}/progress`, { positionMs: 23 * 60000, played: false })
    await page.goto(`${origin}/watch/${harbor.id}`)
    await sleep(2500)
    await page.mouse.move(700, 500)
    await page.mouse.move(720, 520)
    await shot(page, 'player')
    await page.getByRole('button', { name: 'Subtitles' }).click()
    await shot(page, 'player-subtitles')
    await page.mouse.click(700, 300) // closes the menu, and pauses
    await page.getByRole('button', { name: 'Sleep timer' }).click()
    await page.getByRole('menuitemradio', { name: '30 minutes' }).click()
    await page.getByRole('button', { name: /^Sleep timer/ }).click()
    await shot(page, 'player-sleep')
    await page.getByRole('menuitemradio', { name: 'Off' }).click()
    // Volume boost, in the sound menu with Clear voice and the audio delay.
    if (wanted('player-volume-boost')) {
      await page.mouse.move(700, 500)
      await page.getByRole('button', { name: /^Audio delay/ }).click()
      await page.getByRole('radio', { name: 'Auto' }).click()
      await sleep(2500)
      await page.mouse.move(720, 520)
      if (!(await page.getByRole('radio', { name: 'Auto' }).isVisible())) await page.getByRole('button', { name: /^Audio delay/ }).click()
      await shot(page, 'player-volume-boost')
      await page.getByRole('radio', { name: 'Off' }).click()
      await page.mouse.click(700, 300)
    }

    // Adaptive quality: an admin turns it on, and the player offers Auto,
    // the quality steps and Original (see docs/guide/server/streaming-quality.md).
    if (wanted('player-quality')) {
      await api(token, 'PUT', '/settings', { adaptiveQuality: true })
      await page.reload()
      await sleep(2500)
      await page.mouse.move(700, 500)
      await page.getByRole('button', { name: /^Quality/ }).click()
      await page.getByRole('menuitemradio', { name: /720p/ }).click()
      await sleep(4000)
      await page.mouse.move(720, 520)
      await page.getByRole('button', { name: /^Quality/ }).click()
      await shot(page, 'player-quality')
      await page.mouse.click(700, 300) // closes the menu, and pauses
      // Adaptive quality stays on, as on a new server.
    }

    // Subtitle search: an admin enters an OpenSubtitles key, and the
    // subtitles menu finds more online (see docs/guide/watching/finding-subtitles.md).
    if (['player-find-subtitles', 'settings-subtitles'].some(wanted)) {
      await api(token, 'PUT', '/integrations/opensubtitles', { apiKey: 'DEMOKEY000000000000000000000a1b2' })
      await page.reload()
      await sleep(2500)
      await page.mouse.move(700, 500)
      await page.getByRole('button', { name: 'Subtitles' }).click()
      await page.getByRole('menuitem', { name: 'Find subtitles…' }).click()
      await page.getByText('Harbor.Lights.2019.1080p.BluRay').waitFor()
      await page.mouse.move(720, 520)
      await shot(page, 'player-find-subtitles')
      await page.mouse.click(700, 300) // closes the menu, and pauses
      if (wanted('settings-subtitles')) {
        const settingsPage = await open(desktop, token)
        await settings(settingsPage, 'content')
        await shot(settingsPage, 'settings-subtitles', { target: section(settingsPage, 'Subtitle search') })
        await settingsPage.context().close()
      }
      await api(token, 'DELETE', '/integrations/opensubtitles')
      await page.reload()
      await sleep(2000)
    }

    // Sync to audio in the subtitles menu (see docs/guide/watching/syncing-subtitles.md).
    // The demo films are silent, so the menu is shown as it is after a sync
    // that moved the subtitles 2.4 s earlier.
    if (['player-subtitle-sync', 'settings-subtitle-sync'].some(wanted)) {
      const synced = { state: 'synced', offsetMs: -2400, auto: true, reference: 'audio' }
      await page.route(`**/api/v1/items/${harbor.id}`, async (route) => {
        const res = await route.fetch()
        const item = await res.json()
        item.subtitles = item.subtitles?.map((t) => (t.language === 'en' ? { ...t, sync: synced } : t))
        await route.fulfill({ response: res, json: item })
      })
      await page.reload()
      await sleep(2500)
      await page.mouse.move(700, 500)
      await page.getByRole('button', { name: 'Subtitles' }).click()
      await page.getByRole('menuitemradio', { name: /^English/ }).first().click()
      await sleep(500)
      await page.mouse.move(720, 520)
      await page.getByRole('button', { name: 'Subtitles' }).click()
      await page.getByText('Moved 2.4 s earlier').waitFor()
      await shot(page, 'player-subtitle-sync')
      await page.mouse.click(700, 300) // closes the menu, and pauses
      await page.unroute(`**/api/v1/items/${harbor.id}`)
      if (wanted('settings-subtitle-sync')) {
        const settingsPage = await open(desktop, token)
        await settings(settingsPage, 'content')
        await shot(settingsPage, 'settings-subtitle-sync', { target: section(settingsPage, 'Subtitle sync') })
        await settingsPage.context().close()
      }
      await page.reload()
      await sleep(2000)
    }

    // Home Assistant pauses the film (see docs/guide/server/home-assistant.md).
    if (wanted('player-remote')) {
      const ha = await homeAssistant()
      await page.mouse.click(700, 300) // plays again
      await sleep(1500)
      const [client] = (await api(ha, 'GET', '/clients')).filter((c) => c.playing)
      await api(ha, 'POST', `/clients/${client.id}/commands`, { type: 'pause' })
      const notice = page.getByText('Controlled from Home Assistant')
      await notice.waitFor()
      // The notice leaves after 3 seconds, before the shot settles: keep a copy.
      await notice.evaluate((el) => {
        const box = el.parentElement
        const copy = box.cloneNode(true)
        copy.dataset.pinned = ''
        box.parentElement.append(copy)
      })
      await shot(page, 'player-remote')
      await page.evaluate(() => document.querySelector('[data-pinned]')?.remove())
    }

    // Up next: an episode just before its end.
    await page.goto(`${origin}/watch/${eps[3].id}`)
    await sleep(2500)
    // Click the seek bar 20 seconds from the end, inside the last 30 seconds where the card shows.
    const seek = page.getByRole('slider', { name: 'Seek' })
    const box = await seek.boundingBox()
    const total = eps[3].durationMs / 1000
    await page.mouse.click(box.x + box.width * (1 - 20 / total), box.y + box.height / 2)
    await page.getByText('Up next').waitFor({ timeout: 20000 })
    await sleep(1500)
    await shot(page, 'up-next')

    // Skip intro: an episode partway into its intro, which a chapter marks
    // in the demo library (see docs/guide/watching/skipping-intros.md).
    if (wanted('skip-intro')) {
      const ep = await api(token, 'GET', `/items/${eps[0].id}`)
      await api(token, 'PUT', `/items/${ep.id}/progress`, { positionMs: ep.intro.startMs + 3000, played: false })
      await page.goto(`${origin}/watch/${ep.id}`)
      await page.getByRole('button', { name: 'Skip intro' }).waitFor({ timeout: 20000 })
      await sleep(3500) // the controls fade away; the button stays
      await shot(page, 'skip-intro')
    }

    // Skip credits: a film a little way into its end credits, which a
    // chapter marks in the demo library (see docs/guide/watching/skipping-credits.md).
    if (wanted('skip-credits')) {
      const film = await api(token, 'GET', `/items/${(await find('Harbor Lights')).id}`)
      await page.goto(`${origin}/watch/${film.id}`)
      await sleep(2500)
      const bar = page.getByRole('slider', { name: 'Seek' })
      const box = await bar.boundingBox()
      const total = film.durationMs / 1000
      await page.mouse.click(box.x + box.width * ((film.endCredits.startMs / 1000 + 20) / total), box.y + box.height / 2)
      await page.getByRole('button', { name: 'Skip credits' }).waitFor({ timeout: 20000 })
      // Just the button: the picks card (see end-picks below) is closed.
      const picks = page.getByTestId('picks')
      if (await picks.isVisible()) await picks.getByRole('button', { name: 'Close' }).click()
      await page.mouse.move(700, 300) // off the seek bar, so its preview goes
      await sleep(3500) // the controls fade away; the button stays
      await shot(page, 'skip-credits')
    }

    // Picks at a movie's end credits: Last Reel's collection moves on to The
    // Long Matinee, then films by the same director not yet watched
    // (docs/guide/watching/end-of-movie-picks.md).
    if (wanted('end-picks')) {
      const film = await api(token, 'GET', `/items/${(await find('Last Reel')).id}`)
      await page.goto(`${origin}/watch/${film.id}`)
      await sleep(2500)
      const bar = page.getByRole('slider', { name: 'Seek' })
      const box = await bar.boundingBox()
      const total = film.durationMs / 1000
      await page.mouse.click(box.x + box.width * ((film.endCredits.startMs / 1000 + 20) / total), box.y + box.height / 2)
      await page.getByTestId('picks').waitFor({ timeout: 20000 })
      await page.mouse.move(700, 300)
      await sleep(3500) // the controls fade away; the card stays
      await shot(page, 'end-picks')
    }
    await page.context().close()
  }

  // --- On a phone ---
  {
    const page = await open(phone, token)
    await page.goto(origin)
    await shot(page, 'phone-home', { maxWidth: 1170 })
    await page.goto(`${origin}/item/${lm.id}`)
    await shot(page, 'phone-movie', { maxWidth: 1170 })
    await page.goto(`${origin}/libraries`)
    await shot(page, 'phone-libraries', { maxWidth: 1170 })
    await page.goto(`${origin}/settings`)
    await shot(page, 'phone-settings', { maxWidth: 1170 })
    // The music player above the tabs, with play, next and close.
    const album = await find('Signal Fires', ['album'])
    if (album && wanted('phone-music-player')) {
      await page.goto(`${origin}/item/${album.id}`)
      await page.getByRole('button', { name: 'Play' }).first().click()
      await sleep(1500)
      await page.evaluate(() => window.scrollTo(0, 0))
      await shot(page, 'phone-music-player', { maxWidth: 1170 })
    }
    await page.context().close()
  }

  // --- Server health (docs/guide/server/server-health.md) ---
  if (['server-health', 'server-health-playing', 'server-health-jobs', 'server-health-log'].some(wanted)) {
    // Someone watching, with a transcode, while the dashboard collects a
    // minute of readings.
    const viewer = await open(desktop, token)
    const harbor = await find('Harbor Lights')
    await viewer.goto(`${origin}/watch/${harbor.id}`)
    await sleep(3000)
    await viewer.evaluate(() => document.querySelector('video')?.play())
    await api(token, 'POST', `/items/${harbor.id}/hls?start=600`).catch(() => {})
    await sleep(60_000)
    const page = await open(desktop, token)
    await settings(page, 'health')
    await page.getByRole('heading', { name: 'Playing now', level: 3 }).waitFor()
    await sleep(1500)
    const part = (n) => page.locator(`#server-health > section > div:nth-child(${n})`)
    await shot(page, 'server-health', { target: part(1) })
    await shot(page, 'server-health-playing', { target: part(2) })
    await shot(page, 'server-health-jobs', { target: part(3) })
    await page.getByRole('heading', { name: 'Log', level: 3 }).scrollIntoViewIfNeeded()
    await page.getByPlaceholder('Search the log').fill('transcode')
    await sleep(1200)
    await shot(page, 'server-health-log', { target: part(5) })
    await page.context().close()
    await viewer.context().close()
  }

  // --- An earlier run that crashed (server-health.md#earlier-runs-and-crashes) ---
  if (wanted('server-health-crash')) {
    // A run from last night that ran out of memory partway through a scan,
    // as the server saves it (internal/health/runs.go).
    const logs = path.join(cache, 'data', 'logs')
    const started = Date.now() - 9 * 3600_000
    const at = (min) => started + min * 60_000
    let seq = 0
    const line = (min, level, message, attrs) => JSON.stringify({ seq: ++seq, time: at(min), level, message, ...(attrs ? { attrs: Object.entries(attrs).map(([key, value]) => ({ key, value })) } : {}) })
    writeFileSync(
      path.join(logs, `${started}.log`),
      [
        JSON.stringify({ run: started, version: 'v0.2.3', host: 'matinee-7d9c5b6f4-x2k8q' }),
        line(0, 'info', 'matinee started', { version: 'v0.2.3', addr: ':7171' }),
        line(42, 'info', 'scan started', { library: 'Movies', reason: 'schedule' }),
        line(44, 'warn', 'slow read', { path: '/media/movies/Harbor Lights (1951)/Harbor Lights.mkv', took: '12.4s' }),
        line(45, 'error', 'probe failed', { path: '/media/movies/Night Ferry (1948)/Night Ferry.mkv', err: 'ffprobe: signal: killed' }),
        line(46, 'info', 'scan progress', { library: 'Movies', done: '812', total: '1630' }),
      ].join('\n') + '\n',
    )
    writeFileSync(
      path.join(logs, `${started}.crash`),
      'fatal error: runtime: out of memory\n\nruntime stack:\nruntime.throw({0x1a2b3c4, 0x16})\n\t/usr/local/go/src/runtime/panic.go:1101 +0x48\nruntime.sysMap(0xc0a0000000, 0x4000000, 0x2f8c1d0)\n\t/usr/local/go/src/runtime/mem_linux.go:167 +0x84\n\ngoroutine 2187 [running]:\ngithub.com/yeixio/matinee/internal/scan.(*Scanner).probe(...)\n\t/src/internal/scan/probe.go:88 +0x1f4\n',
    )
    const page = await open(desktop, token)
    await settings(page, 'health')
    await page.getByRole('heading', { name: 'Log', level: 3 }).scrollIntoViewIfNeeded()
    await page.locator('select:has(option:text-is("This run"))').selectOption(String(started))
    await page.getByText('The server crashed').waitFor()
    await sleep(800)
    await shot(page, 'server-health-crash', { target: page.locator('#server-health > section > div:nth-child(5)') })
    await page.context().close()
  }

  // --- Restart server (docs/guide/server/server-health.md) ---
  if (wanted('server-restart')) {
    const page = await open(desktop, token)
    await settings(page, 'health')
    page.once('dialog', (d) => d.accept())
    await page.getByRole('button', { name: 'Restart server' }).click()
    await page.getByText('Matinee restarted and is back.').waitFor({ timeout: 60_000 })
    await shot(page, 'server-restart', { target: page.locator('#server-health > section > div:nth-child(1) > div:first-child') })
    await page.context().close()
  }

  // --- Alerts (docs/guide/server/alerts.md) ---
  if (['alerts', 'alerts-sent', 'alerts-metrics'].some(wanted)) {
    // A webhook that takes alerts here, standing in for Home Assistant.
    const received = http.createServer((req, res) => req.resume().on('end', () => res.end()))
    await new Promise((resolve) => received.listen(0, '127.0.0.1', resolve))
    const hook = `http://127.0.0.1:${received.address().port}/api/webhook/matinee-alerts`
    await api(token, 'PUT', '/admin/alerts', {
      email: { on: true, host: 'smtp.example.com', port: 587, security: 'starttls', username: 'matinee@example.com', from: 'matinee@example.com', to: 'me@example.com' },
      webhooks: [{ kind: 'homeassistant', name: 'Home Assistant', url: hook }],
      rules: { disk: { on: true, percent: 90 }, folder: { on: true }, errors: { on: true, count: 10, minutes: 15 }, transcodes: { on: true, count: 3, minutes: 15 }, restart: { on: true } },
    })
    await api(token, 'POST', '/admin/alerts/test', {
      email: { on: false }, webhooks: [{ kind: 'homeassistant', name: 'Home Assistant', url: hook }],
      rules: { disk: { on: true, percent: 90 }, folder: { on: true }, errors: { on: true, count: 10, minutes: 15 }, transcodes: { on: true, count: 3, minutes: 15 }, restart: { on: true } },
    })
    await api(token, 'POST', '/admin/metrics/token')
    const page = await open(desktop, token)
    await page.goto(`${origin}/settings/health#alerts`)
    await page.getByRole('heading', { name: 'What to alert on', level: 3 }).waitFor()
    await sleep(1500)
    const alerts = page.locator('#alerts > section')
    await shot(page, 'alerts', { target: alerts.locator('form') })
    await shot(page, 'alerts-sent', { target: alerts.locator(':scope > div').filter({ has: page.getByRole('heading', { name: 'Recent alerts' }) }) })
    await shot(page, 'alerts-metrics', { target: alerts.locator(':scope > div').filter({ has: page.getByRole('heading', { name: 'Prometheus metrics' }) }) })
    await page.context().close()
    await api(token, 'DELETE', '/admin/metrics/token')
    received.close()
  }

  // --- People, profiles, themes ---
  {
    const page = await open(desktop, token)
    await settings(page, 'people')
    await shot(page, 'people', { target: section(page, 'People') })

    // Friends: an invite link that shares movies and TV, the page it opens,
    // and Watch together with the friend who joined (see
    // docs/guide/household/friends.md and docs/guide/watching/watch-together.md).
    if (['friends', 'invite', 'together-player', 'together-join'].some(wanted)) {
      const friends = section(page, 'Friends')
      await friends.getByLabel("Who's it for").fill('Morgan')
      await friends.getByRole('button', { name: 'Make invite link' }).click()
      await friends.getByText('Send this link to your friend:').waitFor()
      await shot(page, 'friends', { target: friends })
      const { invites } = await api(token, 'GET', '/invites')
      const invite = invites.find((i) => i.name === 'Morgan')
      const guest = await open(desktop)
      await guest.goto(`${origin}/join/${invite.code}`)
      await guest.getByLabel('Pick a username').fill('morgan')
      await guest.getByLabel('Password').fill('morgan-password')
      await shot(guest, 'invite')
      await guest.context().close()
      const morgan = (await api(null, 'POST', `/join/${invite.code}`, { username: 'morgan', password: 'morgan-password' })).token

      const player = await open(desktop, token)
      const harbor = await find('Harbor Lights')
      await api(token, 'PUT', `/items/${harbor.id}/progress`, { positionMs: 31 * 60000, played: false })
      await player.goto(`${origin}/watch/${harbor.id}`)
      await sleep(2500)
      await player.mouse.move(700, 500)
      await player.getByRole('button', { name: 'Watch together' }).click()
      await player.getByRole('button', { name: 'Start Watch together' }).click()
      const code = (await player.locator('[role=dialog] .font-mono').textContent()).replace('-', '')
      if (wanted('together-join')) {
        const other = await open(desktop, morgan)
        await other.goto(`${origin}/together/${code}`)
        await other.getByRole('button', { name: 'Join' }).waitFor()
        await sleep(1000)
        await shot(other, 'together-join')
        await other.context().close()
      }
      await api(morgan, 'POST', `/together/${code}/join`, { clientId: 'morgan-living-room', device: 'Living room TV', platform: 'tvos' })
      await sleep(1500)
      await player.mouse.move(720, 520)
      await shot(player, 'together-player')
      await player.getByRole('button', { name: 'End for everyone' }).click()
      await player.context().close()
    }
    if (wanted('find-artwork')) {
      await settings(page, 'libraries')
      const libraries = section(page, 'Libraries')
      const music = libraries.locator('div.flex.items-center.gap-4').filter({ hasText: 'Music' }).first()
      await music.getByRole('button', { name: 'Find artwork' }).click()
      await libraries.getByText('Looking for missing covers').waitFor()
      await shot(page, 'find-artwork', { target: libraries })
    }
    if (wanted('import')) {
      // The other server's data, as the import reads it; the demo has none.
      const viewers = await api(token, 'GET', '/users')
      const me = viewers[0]
      const imp = await open(desktop, token)
      const folder = '/var/lib/mediaserver/Library/Application Support/Media Server'
      await imp.route('**/api/v1/import/find', (route) => route.fulfill({ json: { found: [folder], uploaded: false } }))
      await imp.route('**/api/v1/import/preview', (route) => {
        const changed = (route.request().postDataJSON().changes ?? []).length > 0
        route.fulfill({
          json: {
            database: folder + '/Plug-in Support/Databases/library.db',
            canPosters: true,
            accounts: [
              { id: 1, name: me.username, watched: 412, inProgress: 6, rated: 96, found: changed ? 409 : 0, suggested: me.id },
              { id: 5001, name: 'Sam', watched: 118, inProgress: 3, rated: 0, found: changed ? 117 : 0, suggested: 0 },
            ],
            viewers: viewers.map((v) => ({ id: v.id, name: v.username })),
            files: 2140,
            matched: changed ? 2131 : 0,
            unmatched: changed ? ['/data/movies/Old Rip (2003)/Old Rip.avi'] : ['/data/movies/Night Harbor (2019)/Night Harbor.mkv'],
            suggested: changed ? [] : [{ from: '/data', to: '/media', files: 2131 }],
            collections: 7,
            posters: 23,
          },
        })
      })
      await settings(imp, 'libraries')
      const importing = section(imp, 'Import from another media server')
      await importing.getByRole('button', { name: 'Start' }).click()
      await importing.getByRole('button', { name: /Found on this computer/ }).click()
      await importing.getByRole('button', { name: 'Use it' }).click()
      await importing.getByText(/Found in your libraries: 2,131/).waitFor()
      await shot(imp, 'import', { target: importing })
      await imp.context().close()
    }
    await settings(page, 'people')
    const profiles = section(page, 'Profiles')
    await profiles.getByRole('button', { name: 'Add profile' }).last().click()
    await profiles.getByLabel('Name').fill('Riley')
    await profiles.getByRole('combobox').first().selectOption({ index: 2 })
    await shot(page, 'profile-form', { target: profiles })
    await profiles.getByRole('button', { name: /save|add/i }).last().click()
    await sleep(800)
    await shot(page, 'profiles', { target: section(page, 'Profiles') })
    await settings(page, 'you')
    await shot(page, 'themes', { target: section(page, 'Appearance') })
    await shot(page, 'playback', { target: section(page, 'Playback') })
    await settings(page, 'libraries')
    await shot(page, 'new-files', { target: section(page, 'New files') })
    // Done, intros too, so the card shows it all finished.
    for (let i = 0; i < 600; i++) {
      const a = await api(token, 'GET', '/analysis')
      if (a.state === 'idle' && (!a.intros || a.intros.done === a.intros.total)) break
      await sleep(500)
    }
    await page.reload()
    await sleep(800)
    await shot(page, 'media-analysis', { target: section(page, 'Media analysis') })
    await settings(page, 'health')
    await shot(page, 'time-zone', { target: section(page, 'Time zone') })
    await settings(page, 'content')
    await shot(page, 'tmdb-key', { target: section(page, 'Posters and details') })
    await shot(page, 'scores-key', { target: section(page, 'Scores') })
    await shot(page, 'settings-lyrics', { target: section(page, 'Lyrics') })
    await shot(page, 'trailers', { target: section(page, 'Trailers') })
    await shot(page, 'holiday-rows', { target: section(page, 'Home') })
    await settings(page, 'network')
    await shot(page, 'home-network', { target: section(page, 'Home network') })
    await settings(page, 'streaming')
    await shot(page, 'transcoding', { target: section(page, 'Transcoding') })
    if (wanted('adaptive-quality')) {
      await api(token, 'PUT', '/settings', { adaptiveQuality: true, remoteQualityCap: '720p' })
      await page.reload()
      await sleep(1000)
      await shot(page, 'adaptive-quality', { target: section(page, 'Transcoding') })
      await api(token, 'PUT', '/settings', { remoteQualityCap: '' })
      await page.reload()
      await sleep(1000)
    }
    await shot(page, 'settings-reset', { target: section(page, 'Reset to default') })
    await settings(page, 'you')
    await shot(page, 'devices', { target: section(page, 'Your devices') })
    await shot(page, 'account', { target: section(page, 'Your account') })
    await settings(page, 'libraries')
    await shot(page, 'settings-groups')
    await settings(page, 'add-ons')
    const plugins = section(page, 'Plugins')
    await plugins.getByRole('button', { name: 'Add plugin' }).click()
    await shot(page, 'plugins-add', { target: plugins })
    await plugins.getByRole('button', { name: 'Close' }).click()
    const arr = section(page, 'Radarr and Sonarr')
    await arr.getByRole('button', { name: 'Connect' }).first().click()
    await sleep(400)
    await shot(page, 'radarr-connect', { target: section(page, 'Radarr and Sonarr') })

    await page.goto(`${origin}/profiles`)
    await shot(page, 'who-is-watching')

    for (const theme of ['light', 'sci-fi', 'drive-in']) {
      await api(token, 'PUT', '/me/theme', { theme })
      await page.goto(origin)
      await shot(page, `theme-${theme}`)
    }
    await api(token, 'PUT', '/me/theme', { theme: '' })

    await page.goto(`${origin}/link`)
    await shot(page, 'link')

    // Home Assistant asking to sign in, as its setup shows the code.
    const code = await api(null, 'POST', '/auth/device', { deviceName: 'Home Assistant', platform: 'homeassistant' })
    await page.goto(`${origin}/link?code=${code.userCode}`)
    await page.getByText('Home Assistant', { exact: true }).waitFor()
    await shot(page, 'link-home-assistant')
    await page.context().close()
  }

  // --- Discover, last so the other screenshots don't show its tab ---
  {
    const page = await open(desktop, token)
    // With profiles set up, a new browser asks who's watching first.
    await page.goto(origin + '/profiles')
    await page.getByRole('button', { name: admin.username }).first().click()
    await sleep(500)
    await settings(page, 'add-ons')
    const card = page.getByText('Not connected · for Discover').locator('xpath=ancestor::div[contains(@class, "rounded-xl")][1]')
    await card.getByRole('button', { name: 'Connect' }).click()
    await card.getByLabel('Address').fill(overseerrURL)
    await card.getByLabel('API key').fill('demo-overseerr-key')
    await card.getByRole('button', { name: 'Test' }).click()
    await card.getByText('answers at').waitFor()
    await dress(page, { [overseerrURL]: 'http://overseerr:5055' })
    await card.locator('input').first().evaluate((i) => (i.value = 'http://overseerr:5055'))
    await shot(page, 'overseerr-connect', { target: card })
    await card.getByRole('button', { name: 'Save' }).click()
    await page.getByText('Connected · ').first().waitFor()

    await page.goto(origin + '/discover')
    await page.getByRole('heading', { name: 'Trending' }).waitFor()
    await shot(page, 'discover')
    await page.getByText('Night Shift at the Planetarium').first().click()
    await page.getByRole('button', { name: 'Request the show' }).waitFor()
    await shot(page, 'discover-title')
    await page.getByRole('button', { name: 'Close' }).click()
    await page.getByPlaceholder('Find any movie or show…').fill('ferry')
    await page.getByText('The Ferry Years').first().waitFor()
    await shot(page, 'discover-search')
    await page.context().close()
  }
} finally {
  await browser.close()
  stop()
}
