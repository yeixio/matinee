import type { Scores } from './api'

// A title's scores on other sites, as the title page shows them. The sites'
// names are names, so they aren't translated.
export type ScoreBadge = {
  site: 'imdb' | 'rottenTomatoes' | 'metacritic'
  name: string
  value: string
  // good, mixed or bad, by each site's own bands: Rotten Tomatoes calls 60%
  // and up fresh; Metacritic colours 61 and up green and below 40 red.
  tone: 'good' | 'mixed' | 'bad'
}

export function scoreBadges(s: Scores | undefined, locale?: string): ScoreBadge[] {
  if (!s) return []
  const out: ScoreBadge[] = []
  const tenths = new Intl.NumberFormat(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1 })
  if (s.imdb) out.push({ site: 'imdb', name: 'IMDb', value: tenths.format(s.imdb), tone: s.imdb >= 7 ? 'good' : s.imdb >= 5 ? 'mixed' : 'bad' })
  if (s.rottenTomatoes !== undefined) {
    const n = s.rottenTomatoes
    out.push({ site: 'rottenTomatoes', name: 'Rotten Tomatoes', value: `${n}%`, tone: n >= 60 ? 'good' : 'bad' })
  }
  if (s.metacritic !== undefined) {
    const n = s.metacritic
    out.push({ site: 'metacritic', name: 'Metacritic', value: String(n), tone: n >= 61 ? 'good' : n >= 40 ? 'mixed' : 'bad' })
  }
  return out
}

// Where a title's page is on IMDb.
export const imdbURL = (id: string) => `https://www.imdb.com/title/${encodeURIComponent(id)}/`
