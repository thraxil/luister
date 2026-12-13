// Where each kind of page lives. Pages not yet in the app point at the
// server-rendered pages, which are a full page load (and stop playback).

export const songPath = (id: number) => `/s/${id}/`
export const albumPath = (id: number) => `/al/${id}/`
export const artistPath = (id: number) => `/ar/${id}/`
export const artistsPath = '/ar/'
export const searchPath = (q: string) => `/search/?q=${encodeURIComponent(q)}`

/** In-app routes, relative to the router's base. */
export const tagRoute = (name: string) => `/t/${encodeURIComponent(name)}/`

/** How a name is shown: blank names (common in bad tags) become "[missing]". */
export function displayName(name: string): string {
  return name.trim() === '' ? '[missing]' : name
}

export function formatTime(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) seconds = 0
  const m = Math.floor(seconds / 60)
  const s = Math.floor(seconds % 60)
  return `${m}:${s.toString().padStart(2, '0')}`
}
