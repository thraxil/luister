import { describe, expect, it } from 'vitest'
import { axisTicks, parseStatsDays, periodName, periodTick } from './stats'

describe('stats', () => {
  it('reads the period from the URL, 30 days by default', () => {
    expect(parseStatsDays('365')).toBe(365)
    expect(parseStatsDays('all')).toBeNull()
    for (const other of [undefined, '30', '12', 'x', ['365']]) expect(parseStatsDays(other)).toBe(30)
  })

  it('picks round axis ticks that cover the maximum', () => {
    expect(axisTicks(0)).toEqual([0, 1])
    expect(axisTicks(3)).toEqual([0, 1, 2, 3])
    expect(axisTicks(7)).toEqual([0, 2, 4, 6, 8])
    expect(axisTicks(20)).toEqual([0, 5, 10, 15, 20])
    expect(axisTicks(21)).toEqual([0, 10, 20, 30])
    expect(axisTicks(390)).toEqual([0, 100, 200, 300, 400])
    for (let max = 1; max < 3000; max++) {
      const ticks = axisTicks(max)
      expect(ticks.at(-1)).toBeGreaterThanOrEqual(max)
      expect(ticks.length).toBeLessThanOrEqual(5)
    }
  })

  it('names periods', () => {
    const day = { start: '2026-01-05', end: '2026-01-05', plays: 1 }
    const week = { start: '2026-01-05', end: '2026-01-11', plays: 1 }
    const month = { start: '2026-01-01', end: '2026-01-31', plays: 1 }
    expect(periodName(day, 'day', 'en-GB')).toBe('5 Jan 2026')
    expect(periodName(week, 'week', 'en-GB')).toMatch(/^5\s*–\s*11 Jan 2026$/)
    expect(periodName(month, 'month', 'en-GB')).toBe('January 2026')
    expect(periodTick(week, 'week', 'en-GB')).toBe('5 Jan')
    expect(periodTick(month, 'month', 'en-GB')).toBe('Jan 2026')
  })
})
