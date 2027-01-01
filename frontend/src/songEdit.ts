import type { Id, Song, SongEdit } from '@/api/types'

// Picking songs in a table and changing their artist or album.

/** In order of filename, so that each directory's songs are together. */
export function byFilename(songs: Song[]): Song[] {
  const collator = new Intl.Collator(undefined, { numeric: true })
  return [...songs].sort((a, b) => collator.compare(a.filename ?? '', b.filename ?? ''))
}

/**
 * The selection after (un)checking a song, with every song shown between it
 * and the anchor when there is one (a shift-click).
 */
export function selectTo(shown: Song[], selected: Set<Id>, id: Id, on: boolean, anchor: Id | null): Set<Id> {
  const at = shown.findIndex((s) => s.id === id)
  const from = anchor === null ? -1 : shown.findIndex((s) => s.id === anchor)
  const range = from < 0 ? [id] : shown.slice(Math.min(at, from), Math.max(at, from) + 1).map((s) => s.id)
  const out = new Set(selected)
  for (const x of range) {
    if (on) out.add(x)
    else out.delete(x)
  }
  return out
}

/** The edit a form asks for: only what was filled in. Null if nothing was. */
export function toEdit(form: Required<SongEdit>): SongEdit | null {
  const edit: SongEdit = {}
  for (const key of ['artist', 'album', 'albumArtist'] as const) {
    const value = form[key].trim()
    if (value) edit[key] = value
  }
  return Object.keys(edit).length ? edit : null
}

/** The name all the songs share, "(various)" if they don't, or "" for no songs. */
export function sharedName(names: string[]): string {
  const distinct = new Set(names)
  return distinct.size > 1 ? '(various)' : (names[0] ?? '')
}
