// Volume boost makes quiet films and shows louder. Off, Auto (the server
// brings a quiet title up by how loud it measured and leaves loud ones
// alone), or a fixed number of dB. The browser can't play louder than full
// volume, so a boost plays through the server, which ends the sound in a
// limiter so it never clips.

export const BOOSTS = ['off', 'auto', '3', '6', '10'] as const

// What Auto adds before the server has measured a title, as the server does.
const AUTO_UNMEASURED_DB = 6

/** known turns anything else into off, so an odd value never sticks. */
export function knownBoost(b: string | undefined): string {
  if (!b || b === 'off') return 'off'
  if (b === 'auto') return 'auto'
  const n = Number(b)
  return Number.isInteger(n) && n >= 1 && n <= 12 ? String(n) : 'off'
}

/** boostDb is how many dB a boost adds to a title, 0 for none. */
export function boostDb(boost: string, loudness?: { autoBoostDb: number }): number {
  const b = knownBoost(boost)
  if (b === 'off') return 0
  if (b === 'auto') return loudness ? loudness.autoBoostDb : AUTO_UNMEASURED_DB
  return Number(b)
}
