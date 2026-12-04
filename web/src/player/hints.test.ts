import { describe, expect, it } from 'vitest'
import { hintsQuery, isPhone, onMobileData } from './hints'

const win = (coarse: boolean, width: number, height: number) =>
  ({ matchMedia: () => ({ matches: coarse }), screen: { width, height } }) as unknown as Pick<Window, 'matchMedia' | 'screen'>

describe('player hints', () => {
  it('knows a phone from a touch screen with a short side under 600', () => {
    expect(isPhone(win(true, 390, 844))).toBe(true)
    expect(isPhone(win(true, 834, 1194))).toBe(false) // a tablet
    expect(isPhone(win(false, 390, 844))).toBe(false) // a narrow desktop window
  })
  it('knows mobile data where the browser says', () => {
    expect(onMobileData({ connection: { type: 'cellular' } } as unknown as Navigator)).toBe(true)
    expect(onMobileData({ connection: { saveData: true } } as unknown as Navigator)).toBe(true)
    expect(onMobileData({ connection: { type: 'wifi' } } as unknown as Navigator)).toBe(false)
    expect(onMobileData({} as Navigator)).toBe(false)
  })
  it('makes the query', () => {
    expect(hintsQuery({ phone: true, mobileData: true })).toBe('&device=phone&network=cellular')
    expect(hintsQuery({ phone: false, mobileData: false })).toBe('')
  })
})
