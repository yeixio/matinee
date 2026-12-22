import { describe, expect, it } from 'vitest'
import { shuffleLink, shufflePlayed, shufflePlaying } from './shuffle'

describe('shuffle', () => {
  it('remembers what a shuffle played lately, newest last, once each', () => {
    expect(shufflePlayed(9)).toEqual([])
    shufflePlaying(9, 1)
    shufflePlaying(9, 2)
    shufflePlaying(9, 1)
    expect(shufflePlayed(9)).toEqual([2, 1])
    expect(shufflePlayed(10)).toEqual([])
    expect(shuffleLink(5, 9)).toBe('/watch/5?shuffle=9&t=0')
  })
})
