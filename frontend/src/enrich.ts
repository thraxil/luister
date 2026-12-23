import type { AlbumLookupResult, EnrichStatus } from '@/api/types'

/** The batch sizes offered; 0 is all that are left. */
export const batchSizes = [100, 1000, 0] as const

/** The button that starts a batch of size albums. */
export function batchLabel(size: number, remaining: number): string {
  if (size === 0 || size >= remaining) return `Look up all ${remaining.toLocaleString()}`
  return `Look up the next ${size.toLocaleString()}`
}

function plural(n: number, one: string, many = one + 's'): string {
  return `${n.toLocaleString()} ${n === 1 ? one : many}`
}

/** How far a run has got, or how the last one went. */
export function progressLine(s: EnrichStatus): string {
  const parts = [`${plural(s.matched, 'match', 'matches')}`, `${plural(s.changes, 'change')}`]
  if (s.noMatch) parts.push(`${s.noMatch.toLocaleString()} not found`)
  if (s.errors) parts.push(plural(s.errors, 'error'))
  if (s.songs) parts.push(`${s.songsMatched.toLocaleString()} of ${plural(s.songs, 'song')} matched on their own`)
  if (s.fingerprints) parts.push(`${s.fingerprintsMatched.toLocaleString()} of ${plural(s.fingerprints, 'song')} identified by audio`)
  if (s.covers) parts.push(`${s.coversFound.toLocaleString()} of ${plural(s.covers, 'cover')} found`)
  if (s.merged) parts.push(`${plural(s.merged, 'duplicate')} merged`)
  const of = s.total ? `${s.done.toLocaleString()} of ${s.total.toLocaleString()}` : s.done.toLocaleString()
  return `${of} ${s.songs || s.fingerprints ? 'albums and songs' : 'albums'} looked up · ${parts.join(' · ')}`
}

/** What a batch would look up. */
export function remainingLine(s: EnrichStatus): string {
  const duplicates = s.duplicates ? ` ${plural(s.duplicates, 'duplicate artist or album', 'duplicate artists and albums')} can be merged.` : ''
  if (!s.remaining) return `Every album has been looked up on MusicBrainz.${duplicates}`
  const albums = s.remainingAlbums ? plural(s.remainingAlbums, 'album') : ''
  const songs = s.remainingSongs ? plural(s.remainingSongs, 'song') : ''
  const what = [albums, songs].filter(Boolean).join(' and ')
  const covers = s.remainingCovers ? [`${plural(s.remainingCovers, 'album')} can have a cover looked for.`] : []
  const named = s.remainingAlbums + s.remainingSongs
  const lines = []
  if (named) lines.push(`${what} ${named === 1 ? "hasn't" : "haven't"} been looked up on MusicBrainz.`)
  if (s.remainingFingerprints) {
    lines.push(`${plural(s.remainingFingerprints, 'unmatched song')} can be looked up by audio.`)
  }
  return [...lines, ...covers].join(' ') + duplicates
}

/** Says what looking up one album did. */
export function lookupMessage(r: AlbumLookupResult): string {
  return metadataLookupMessage(r) + (r.coverAdded ? '. Added a cover' : '')
}

function metadataLookupMessage(r: AlbumLookupResult): string {
  if (r.songs || r.fingerprints) {
    const changes = r.changes ? plural(r.changes, 'change') : 'nothing needed changing'
    const parts = []
    if (r.songs) parts.push(`${r.songsMatched.toLocaleString()} of ${plural(r.songs, 'song')} matched`)
    if (r.fingerprints) {
      parts.push(`${r.fingerprintsMatched.toLocaleString()} of ${plural(r.fingerprints, 'song')} identified by audio`)
    }
    return `${albumLookupMessage(r)}. Looked its songs up one by one: ${parts.join(', ')}, ${changes}`
  }
  return albumLookupMessage(r)
}

function albumLookupMessage(r: AlbumLookupResult): string {
  switch (r.status) {
    case 'matched':
      return `Matched on MusicBrainz${r.note ? ` (${r.note})` : ''}: ${r.changes ? plural(r.changes, 'change') : 'nothing needed changing'}`
    case 'no_match':
      return `Not found on MusicBrainz${r.note ? `: ${r.note}` : ''}`
    case 'skipped':
      return `Not looked up${r.note ? `: ${r.note}` : ''}`
    case 'error':
      return `The MusicBrainz lookup failed${r.note ? `: ${r.note}` : ''}`
  }
}
