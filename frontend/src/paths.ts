import type { RouteLocationRaw } from 'vue-router'
import type { Id } from '@/api/types'

// In-app routes. They're the same URLs the old server-rendered pages had,
// so old links and bookmarks still work.

export const songRoute = (id: Id) => `/s/${id}/`
export const albumRoute = (id: Id) => `/al/${id}/`
export const artistRoute = (id: Id) => `/ar/${id}/`
export const artistsRoute = (page = 1): RouteLocationRaw =>
  page > 1 ? { path: '/ar/', query: { page: String(page) } } : '/ar/'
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

export function formatSize(bytes: number): string {
  if (bytes < 1024 * 1024) return `${Math.ceil(bytes / 1024)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
}
