import { describe, expect, it } from 'vitest'
import { boostDb, knownBoost } from './boost'

describe('volume boost', () => {
  it('keeps only boosts the apps know', () => {
    expect(knownBoost(undefined)).toBe('off')
    expect(knownBoost('auto')).toBe('auto')
    expect(knownBoost('6')).toBe('6')
    expect(knownBoost('13')).toBe('off')
    expect(knownBoost('loud')).toBe('off')
  })
  it('adds nothing on Auto for a title loud enough, so it can play as it is', () => {
    expect(boostDb('auto', { autoBoostDb: 0 })).toBe(0)
    expect(boostDb('auto', { autoBoostDb: 7.5 })).toBe(7.5)
    expect(boostDb('auto')).toBe(6)
    expect(boostDb('10')).toBe(10)
    expect(boostDb('off', { autoBoostDb: 9 })).toBe(0)
  })
})
