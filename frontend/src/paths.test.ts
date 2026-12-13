import { describe, expect, it } from 'vitest'
import { artistsRoute, displayName, displayYear, formatSize, formatTime, tagRoute } from './paths'

describe('paths and formatting', () => {
  it('shows blank names as [missing]', () => {
    expect(displayName('  ')).toBe('[missing]')
    expect(displayName('Amber')).toBe('Amber')
  })

  it('hides missing years', () => {
    expect(displayYear('0')).toBe('')
    expect(displayYear('1994')).toBe('1994')
  })

  it('formats times and sizes', () => {
    expect(formatTime(125.7)).toBe('2:05')
    expect(formatTime(NaN)).toBe('0:00')
    expect(formatSize(3 * 1024 * 1024)).toBe('3.00 MB')
    expect(formatSize(1500)).toBe('2 KB')
  })

  it('builds routes', () => {
    expect(tagRoute('drum & bass')).toBe('/t/drum%20%26%20bass/')
    expect(artistsRoute()).toBe('/ar/')
    expect(artistsRoute(3)).toEqual({ path: '/ar/', query: { page: '3' } })
  })
})
