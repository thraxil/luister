import type { RouteLocationRaw } from 'vue-router'
import type { ChangeFilter, Id } from '@/api/types'

// In-app routes. They're the same URLs the old server-rendered pages had,
// so old links and bookmarks still work.

export const songRoute = (id: Id) => `/s/${id}/`
export const albumRoute = (id: Id) => `/al/${id}/`
export const artistRoute = (id: Id) => `/ar/${id}/`
export function artistsRoute(letter = '', page = 1): RouteLocationRaw {
  const query: Record<string, string> = {}
  if (letter) query.letter = letter
  if (page > 1) query.page = String(page)
  return { path: '/ar/', query }
}
/**
 * The artist index letter in a URL query: "A" to "Z" (either case) or "#".
 * Anything else means all artists.
 */
export function parseArtistLetter(value: unknown): string {
  if (typeof value !== 'string') return ''
  if (value === '#') return value
  const up = value.toUpperCase()
  return /^[A-Z]$/.test(up) ? up : ''
}

export function recentRoute(page = 1): RouteLocationRaw {
  return { path: '/recent/', query: page > 1 ? { page: String(page) } : {} }
}

/** The changes page; empty or default parts of the filter stay out of the URL. */
export function changesRoute(f: ChangeFilter = {}): RouteLocationRaw {
  const query: Record<string, string> = {}
  if (f.field) query.field = f.field
  if (f.status && f.status !== 'active') query.status = f.status
  if (f.album) query.album = f.album
  if (f.artist) query.artist = f.artist
  if (f.page && f.page > 1) query.page = String(f.page)
  return { path: '/changes/', query }
}

/** The stats page for the last so many days; null for all time. */
export const statsRoute = (days: number | null = 30): RouteLocationRaw => ({
  path: '/stats/',
  query: days === 30 ? {} : { days: days === null ? 'all' : String(days) },
})

export const playlistsRoute = '/pl/'
export const playlistRoute = (id: Id) => `/pl/${id}/`

export const tagRoute = (name: string) => `/t/${encodeURIComponent(name)}/`
export const searchRoute = (q: string): RouteLocationRaw => ({ path: '/search/', query: { q } })

/** How a name is shown: blank names (common in bad tags) become "[missing]". */
export function displayName(name: string): string {
  return name.trim() === '' ? '[missing]' : name
}

/** Years are stored as text; a missing one is "0" or "". */
export function displayYear(year: string): string {
  return year === '0' ? '' : year
}

export function formatTime(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) seconds = 0
  const m = Math.floor(seconds / 60)
  const s = Math.floor(seconds % 60)
  return `${m}:${s.toString().padStart(2, '0')}`
}

export function formatDateTime(iso: string): string {
  return new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

export function formatSize(bytes: number): string {
  if (bytes < 1024 * 1024) return `${Math.ceil(bytes / 1024)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
}
