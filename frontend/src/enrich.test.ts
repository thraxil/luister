import { describe, expect, it } from 'vitest'
import type { EnrichStatus } from '@/api/types'
import { batchLabel, lookupMessage, progressLine } from './enrich'

function status(overrides: Partial<EnrichStatus> = {}): EnrichStatus {
  return {
    available: true,
    reason: '',
    running: true,
    stopping: false,
    startedAt: '2026-12-20T11:00:00Z',
    finishedAt: null,
    limit: 0,
    done: 340,
    total: 24000,
    matched: 140,
    noMatch: 198,
    skipped: 0,
    errors: 2,
    changes: 1203,
    error: '',
    remaining: 23660,
    ...overrides,
  }
}

describe('enrich', () => {
  it('labels batches', () => {
    expect(batchLabel(100, 23660)).toBe('Look up the next 100')
    expect(batchLabel(1000, 23660)).toBe('Look up the next 1,000')
    expect(batchLabel(0, 23660)).toBe('Look up all 23,660')
    expect(batchLabel(1000, 400)).toBe('Look up all 400')
  })

  it('says how a run is going', () => {
    expect(progressLine(status())).toBe(
      '340 of 24,000 albums looked up · 140 matches · 1,203 changes · 198 not found · 2 errors',
    )
    expect(progressLine(status({ done: 1, total: 1, matched: 1, noMatch: 0, errors: 0, changes: 1 }))).toBe(
      '1 of 1 albums looked up · 1 match · 1 change',
    )
  })

  it('says what looking an album up did', () => {
    const albumId = '290158444372885505'
    expect(lookupMessage({ status: 'matched', note: '9 of 9 songs matched', changes: 3, albumId })).toBe(
      'Matched on MusicBrainz (9 of 9 songs matched): 3 changes',
    )
    expect(lookupMessage({ status: 'matched', note: '', changes: 0, albumId })).toBe(
      'Matched on MusicBrainz: nothing needed changing',
    )
    expect(lookupMessage({ status: 'no_match', note: '', changes: 0, albumId })).toBe('Not found on MusicBrainz')
    expect(lookupMessage({ status: 'error', note: 'musicbrainz: 503', changes: 0, albumId })).toBe(
      'The MusicBrainz lookup failed: musicbrainz: 503',
    )
  })
})
