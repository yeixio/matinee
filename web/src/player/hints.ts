// What the player says about where it plays, so Auto sends no more than
// this device gains from (see GET /streaming): device=phone on a phone,
// network=cellular on mobile data (or with the browser's data saver on).

type Connection = { type?: string; saveData?: boolean }

export type Hints = { phone: boolean; mobileData: boolean }

/** A phone: a touch screen whose short side is phone-sized. */
export function isPhone(win: Pick<Window, 'matchMedia' | 'screen'> = window): boolean {
  const s = win.screen
  return !!win.matchMedia?.('(pointer: coarse)').matches && Math.min(s.width, s.height) < 600
}

/** Mobile data, where the browser says (Chrome on Android does). */
export function onMobileData(nav: Navigator = navigator): boolean {
  const c = (nav as Navigator & { connection?: Connection }).connection
  return c?.type === 'cellular' || !!c?.saveData
}

export function currentHints(): Hints {
  return { phone: isPhone(), mobileData: onMobileData() }
}

/** The query for GET /streaming and POST /items/{id}/hls, starting with &. */
export function hintsQuery(h: Hints = currentHints()): string {
  return `${h.phone ? '&device=phone' : ''}${h.mobileData ? '&network=cellular' : ''}`
}
