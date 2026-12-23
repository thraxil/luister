import { describe, expect, it } from 'vitest'
import type { Change } from '@/api/types'
import { changeLabel, displayValue, groupChanges, parseField, parseStatus } from './changes'
import { changesRoute } from './paths'

// ids past 2^53, like production's
let nextId = 290215780405444900n
function change(overrides: Partial<Change> = {}): Change {
  return {
    id: String(nextId++),
    createdAt: '2026-12-19T15:00:00Z',
    kind: 'song',
    field: 'title',
    oldValue: 'SNGL-02',
    newValue: 'SGNL>02',
    current: 'SGNL>02',
    source: 'musicbrainz',
    sourceUrl: 'https://musicbrainz.org/release/580f283b',
    coverUrl: '',
    undoneAt: null,
    undoable: true,
    reason: '',
    object: { id: '290215780405444001', name: 'SGNL>02' },
    album: { id: '290215780405444002', name: 'Celestial' },
    artist: { id: '290215780405444003', name: 'Isis' },
    ...overrides,
  }
}

describe('changes', () => {
  it('labels changes', () => {
    expect(changeLabel({ kind: 'song', field: 'track' })).toBe('Song track number')
    expect(changeLabel({ kind: 'album', field: 'year' })).toBe('Album year')
    expect(changeLabel({ kind: 'artist', field: 'merged_into' })).toBe('Artist merged')
  })

  it('shows missing values', () => {
    expect(displayValue('year', '0')).toBe('none')
    expect(displayValue('track', '0')).toBe('none')
    expect(displayValue('year', '2000')).toBe('2000')
    expect(displayValue('title', ' ')).toBe('[blank]')
    expect(displayValue('track', '7')).toBe('7')
  })

  it('reads filters from the URL', () => {
    expect(parseField('year')).toBe('year')
    expect(parseField('colour')).toBe('')
    expect(parseField(undefined)).toBe('')
    expect(parseStatus('undone')).toBe('undone')
    expect(parseStatus('nope')).toBe('active')
  })

  it('keeps defaults out of URLs', () => {
    expect(changesRoute()).toEqual({ path: '/changes/', query: {} })
    expect(changesRoute({ field: '', status: 'active', page: 1 })).toEqual({ path: '/changes/', query: {} })
    expect(changesRoute({ field: 'year', status: 'all', album: '290215780405444002', page: 3 })).toEqual({
      path: '/changes/',
      query: { field: 'year', status: 'all', album: '290215780405444002', page: '3' },
    })
  })

  it('groups neighbouring changes from the same album lookup', () => {
    const other = { id: '290215780405444099', name: 'Panopticon' }
    const changes = [
      change(),
      change({ field: 'track' }),
      change({ album: other, sourceUrl: 'https://musicbrainz.org/release/other' }),
      change(),
      change({ album: null }),
      change({ album: null }),
    ]
    const groups = groupChanges(changes)
    expect(groups.map((g) => [g.album?.name ?? null, g.changes.length])).toEqual([
      ['Celestial', 2],
      ['Panopticon', 1],
      ['Celestial', 1],
      [null, 2],
    ])
    expect(new Set(groups.map((g) => g.key)).size).toBe(groups.length)
  })
})
