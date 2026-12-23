import type { Change, ChangeField, ChangeStatus, Ref } from '@/api/types'

// How metadata changes are shown on the changes page.

export const fieldChoices: { value: ChangeField | ''; label: string }[] = [
  { value: '', label: 'All changes' },
  { value: 'name', label: 'Album and artist names' },
  { value: 'title', label: 'Song titles' },
  { value: 'year', label: 'Years' },
  { value: 'track', label: 'Track numbers' },
  { value: 'artist', label: 'Song artists' },
  { value: 'cover', label: 'Covers' },
  { value: 'merged_into', label: 'Merges' },
]

export const statusChoices: { value: ChangeStatus; label: string }[] = [
  { value: 'active', label: 'Not undone' },
  { value: 'undone', label: 'Undone' },
  { value: 'all', label: 'All' },
]

export function parseField(value: unknown): ChangeField | '' {
  return fieldChoices.some((c) => c.value === value) ? (value as ChangeField) : ''
}

export function parseStatus(value: unknown): ChangeStatus {
  return statusChoices.some((c) => c.value === value) ? (value as ChangeStatus) : 'active'
}

/** What a change did, in a few words: "Song title", "Album year". */
export function changeLabel(c: Pick<Change, 'kind' | 'field'>): string {
  const kind = c.kind[0]!.toUpperCase() + c.kind.slice(1)
  const field = {
    name: 'name',
    title: 'title',
    year: 'year',
    track: 'track number',
    artist: 'artist',
    cover: 'cover',
    merged_into: 'merged',
  }[c.field]
  return c.field === 'merged_into' ? `${kind} merged` : `${kind} ${field}`
}

/** A field's value as shown: missing years and track numbers read "none". */
export function displayValue(field: ChangeField, value: string): string {
  if ((field === 'year' || field === 'track') && (value === '' || value === '0')) return 'none'
  if (value.trim() === '') return '[blank]'
  return value
}

export interface ChangeGroup {
  /** Tells groups apart, even two for the same album. */
  key: string
  album: Ref | null
  artist: Ref | null
  sourceUrl: string
  changes: Change[]
}

/**
 * Groups changes, newest first, by the album lookup that made them:
 * neighbouring changes from the same album and source go together.
 */
export function groupChanges(changes: Change[]): ChangeGroup[] {
  const groups: ChangeGroup[] = []
  for (const c of changes) {
    const last = groups.at(-1)
    const albumId = c.album?.id ?? null
    if (last && (last.album?.id ?? null) === albumId && last.sourceUrl === c.sourceUrl) {
      last.changes.push(c)
    } else {
      groups.push({ key: c.id, album: c.album, artist: c.artist, sourceUrl: c.sourceUrl, changes: [c] })
    }
  }
  return groups
}
