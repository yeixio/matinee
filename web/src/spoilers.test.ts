import { describe, expect, it } from 'vitest'
import { hiddenOf } from './spoilers'

const ep = { id: 1, kind: 'episode', played: false }

describe('spoilers', () => {
  it('hides only unwatched episodes, as the person chose', () => {
    const none = new Set<number>()
    expect(hiddenOf(ep, 'off', none)).toEqual({ picture: false, text: false })
    expect(hiddenOf(ep, undefined, none)).toEqual({ picture: false, text: false })
    expect(hiddenOf(ep, 'pictures', none)).toEqual({ picture: true, text: false })
    expect(hiddenOf(ep, 'all', none)).toEqual({ picture: true, text: true })
    expect(hiddenOf({ ...ep, played: true }, 'all', none)).toEqual({ picture: false, text: false })
    expect(hiddenOf({ ...ep, kind: 'movie' }, 'all', none)).toEqual({ picture: false, text: false })
    expect(hiddenOf(undefined, 'all', none)).toEqual({ picture: false, text: false })
  })
  it('shows an episode the person revealed', () => {
    expect(hiddenOf(ep, 'all', new Set([1]))).toEqual({ picture: false, text: false })
    expect(hiddenOf({ ...ep, id: 2 }, 'all', new Set([1]))).toEqual({ picture: true, text: true })
  })
})
