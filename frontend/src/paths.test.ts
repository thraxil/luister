import { describe, expect, it } from 'vitest'
import { artistsRoute, displayName, parseArtistLetter, displayYear, formatSize, formatTime, recentRoute, tagRoute } from './paths'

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
    expect(artistsRoute()).toEqual({ path: '/ar/', query: {} })
    expect(artistsRoute('G')).toEqual({ path: '/ar/', query: { letter: 'G' } })
    expect(artistsRoute('#', 3)).toEqual({ path: '/ar/', query: { letter: '#', page: '3' } })
    expect(artistsRoute('', 2)).toEqual({ path: '/ar/', query: { page: '2' } })
    expect(recentRoute()).toEqual({ path: '/recent/', query: {} })
    expect(recentRoute(4)).toEqual({ path: '/recent/', query: { page: '4' } })
  })

  it('reads the artist index letter from a URL', () => {
    expect(parseArtistLetter('g')).toBe('G')
    expect(parseArtistLetter('#')).toBe('#')
    for (const bad of [undefined, '', 'GG', '1', 'É', ['G']]) {
      expect(parseArtistLetter(bad)).toBe('')
    }
  })
})
