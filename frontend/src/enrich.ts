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
  const of = s.total ? `${s.done.toLocaleString()} of ${s.total.toLocaleString()}` : s.done.toLocaleString()
  return `${of} ${s.songs ? 'albums and songs' : 'albums'} looked up · ${parts.join(' · ')}`
}

/** What a batch would look up. */
export function remainingLine(s: EnrichStatus): string {
  if (!s.remaining) return 'Every album has been looked up on MusicBrainz.'
  const albums = s.remainingAlbums ? plural(s.remainingAlbums, 'album') : ''
  const songs = s.remainingSongs ? plural(s.remainingSongs, 'song') : ''
  const what = [albums, songs].filter(Boolean).join(' and ')
  return `${what} ${s.remaining === 1 ? "hasn't" : "haven't"} been looked up on MusicBrainz.`
}

/** Says what looking up one album did. */
export function lookupMessage(r: AlbumLookupResult): string {
  if (r.songs) {
    const changes = r.changes ? plural(r.changes, 'change') : 'nothing needed changing'
    return `${albumLookupMessage(r)}. Looked its songs up one by one: ${r.songsMatched.toLocaleString()} of ${plural(r.songs, 'song')} matched, ${changes}`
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
