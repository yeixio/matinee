import { describe, expect, it } from 'vitest'
import { scoreBadges } from './scores'

describe('scoreBadges', () => {
  it('lists the sites that have a score, in order', () => {
    expect(scoreBadges({ imdb: 8.3, imdbVotes: 756123, rottenTomatoes: 88, metacritic: 76 }, 'en')).toEqual([
      { site: 'imdb', name: 'IMDb', value: '8.3', tone: 'good' },
      { site: 'rottenTomatoes', name: 'Rotten Tomatoes', value: '88%', tone: 'good' },
      { site: 'metacritic', name: 'Metacritic', value: '76', tone: 'good' },
    ])
  })
  it('keeps a score of zero and leaves out missing ones', () => {
    expect(scoreBadges({ rottenTomatoes: 0 }, 'en')).toEqual([{ site: 'rottenTomatoes', name: 'Rotten Tomatoes', value: '0%', tone: 'bad' }])
    expect(scoreBadges(undefined)).toEqual([])
    expect(scoreBadges({})).toEqual([])
  })
  it("uses each site's bands", () => {
    expect(scoreBadges({ imdb: 6, metacritic: 50, rottenTomatoes: 59 }, 'en').map((b) => b.tone)).toEqual(['mixed', 'bad', 'mixed'])
    expect(scoreBadges({ imdb: 4.2, metacritic: 39 }, 'en').map((b) => b.tone)).toEqual(['bad', 'bad'])
  })
  it("writes IMDb's rating the reader's way", () => {
    expect(scoreBadges({ imdb: 8 }, 'de')[0].value).toBe('8,0')
  })
})
