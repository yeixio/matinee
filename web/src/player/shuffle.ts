// Shuffling a show or season (GET /items/{id}/shuffle, then
// /items/{id}/next?shuffle=): which episodes it played lately, kept for
// this tab, so the server picks others until the rest have played.

const key = (from: number) => `matinee.shuffle.${from}`
const keep = 200

/** The episodes a shuffle of from played lately, oldest first. */
export function shufflePlayed(from: number): number[] {
  try {
    const v = JSON.parse(sessionStorage.getItem(key(from)) ?? '[]')
    return Array.isArray(v) ? v.filter((n) => typeof n === 'number') : []
  } catch {
    return []
  }
}

/** Notes that a shuffle of from is playing episode id. */
export function shufflePlaying(from: number, id: number) {
  const played = shufflePlayed(from).filter((n) => n !== id)
  played.push(id)
  try {
    sessionStorage.setItem(key(from), JSON.stringify(played.slice(-keep)))
  } catch {
    // Storage full or off: the shuffle just repeats sooner.
  }
}

/** Where to watch an episode as part of a shuffle of from. */
export const shuffleLink = (id: number, from: number) => `/watch/${id}?shuffle=${from}&t=0`
