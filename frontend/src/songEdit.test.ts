import { describe, expect, it } from 'vitest'
import { byFilename, selectTo, sharedName, toEdit } from './songEdit'
import { song, titles } from './test/fixtures'

describe('editing songs', () => {
  it('puts directories together, with numbers in order', () => {
    const songs = [
      song('c', { filename: '/Music/b/1.mp3' }),
      song('b', { filename: '/Music/a/10.mp3' }),
      song('a', { filename: '/Music/a/2.mp3' }),
      song('none'),
    ]
    expect(titles(byFilename(songs))).toEqual(['none', 'a', 'b', 'c'])
    expect(titles(songs)).toEqual(['c', 'b', 'a', 'none'])
  })

  it('selects one song, or a range either way', () => {
    const songs = ['a', 'b', 'c', 'd'].map((t) => song(t))
    const [a, b, c, d] = songs.map((s) => s.id) as [string, string, string, string]
    expect([...selectTo(songs, new Set(), b, true, null)]).toEqual([b])
    expect(selectTo(songs, new Set([a]), d, true, b)).toEqual(new Set([a, b, c, d]))
    expect(selectTo(songs, new Set([a, b, c, d]), b, false, c)).toEqual(new Set([a, d]))
    // the anchor was edited away
    expect(selectTo(songs, new Set(), c, true, 'gone')).toEqual(new Set([c]))
  })

  it('sends only what was filled in', () => {
    expect(toEdit({ artist: ' Verkummert ', album: '', albumArtist: ' ' })).toEqual({ artist: 'Verkummert' })
    expect(toEdit({ artist: '', album: ' ', albumArtist: '' })).toBeNull()
  })

  it('sums up the current names', () => {
    expect(sharedName(['x', 'x'])).toBe('x')
    expect(sharedName(['x', 'y'])).toBe('(various)')
    expect(sharedName([])).toBe('')
  })
})
