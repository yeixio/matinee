import { describe, expect, it } from 'vitest'
import { clearLocalSettings } from './ResetSettings'

describe('clearLocalSettings', () => {
  it('clears this browser’s choices and keeps what’s playing and per-title fixes', () => {
    localStorage.clear()
    for (const k of ['matinee.language', 'matinee.audioDelay', 'matinee.books.speed.3', 'matinee.audioDelay.42', 'matinee.music.3', 'matinee.subtitleTiming.42'])
      localStorage.setItem(k, '1')
    clearLocalSettings()
    expect(Object.keys(localStorage).sort()).toEqual(['matinee.audioDelay.42', 'matinee.music.3', 'matinee.subtitleTiming.42'])
  })
})
