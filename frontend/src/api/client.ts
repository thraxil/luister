import type {
  AlbumDetail,
  AlbumLookupResult,
  ArtistLetter,
  Id,
  ArtistDetail,
  ArtistsPage,
  IndexData,
  Change,
  ChangeFilter,
  ChangesPage,
  EnrichStatus,
  Play,
  PlaylistDetail,
  PlaylistSummary,
  PlayStats,
  RandomFilter,
  RecentSongsPage,
  SearchResults,
  Song,
  SongDetail,
  SongEdit,
  SongEditResult,
  TagCount,
  TagDetail,
} from './types'

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message)
    this.name = 'ApiError'
  }

  get notFound(): boolean {
    return this.status === 404
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method, headers: {} }
  if (body !== undefined) {
    init.body = JSON.stringify(body)
    init.headers = { 'Content-Type': 'application/json' }
  }
  const res = await fetch('/api' + path, init)
  if (!res.ok) {
    let message = res.statusText
    try {
      message = ((await res.json()) as { error?: string }).error ?? message
    } catch {
      // not a JSON error body
    }
    throw new ApiError(res.status, message)
  }
  if (res.status === 204) {
    return undefined as T
  }
  return (await res.json()) as T
}

const enc = encodeURIComponent

export const api = {
  index: () => request<IndexData>('GET', '/index'),

  recentSongs: (page = 1, perPage = 50) =>
    request<RecentSongsPage>('GET', `/songs?page=${page}&perPage=${perPage}`),
  song: (id: Id) => request<SongDetail>('GET', `/songs/${id}`),
  renameSong: (id: Id, title: string) => request<SongDetail>('PATCH', `/songs/${id}`, { title }),
  /** Change the artist or album of songs, making them if they're new. */
  editSongs: (ids: Id[], edit: SongEdit) => request<SongEditResult>('POST', '/songs/edit', { ids, ...edit }),
  /** Existing names that contain q. */
  names: (kind: 'artist' | 'album', q: string) =>
    request<{ names: string[] }>('GET', `/names?kind=${kind}&q=${enc(q)}`),
  setTags: (id: Id, tags: string[]) => request<SongDetail>('PUT', `/songs/${id}/tags`, { tags }),
  setRating: (id: Id, rating: number) => request<void>('PUT', `/songs/${id}/rating`, { rating }),
  recordPlay: (id: Id) => request<void>('POST', `/songs/${id}/plays`),
  recentPlays: (limit = 10) => request<{ plays: Play[] }>('GET', `/plays?limit=${limit}`),

  /** The last so many days, today included; null for all time. */
  stats: (days: number | null) => {
    const params = new URLSearchParams({ tz: Intl.DateTimeFormat().resolvedOptions().timeZone })
    if (days !== null) params.set('days', String(days))
    return request<PlayStats>('GET', `/stats?${params}`)
  },
  /** Highly rated songs not played in the last year. */
  rediscover: () => request<{ songs: Song[] }>('GET', '/stats/rediscover'),

  album: (id: Id) => request<AlbumDetail>('GET', `/albums/${id}`),
  renameAlbum: (id: Id, name: string) => request<AlbumDetail>('PATCH', `/albums/${id}`, { name }),
  /** Add tags to every song on the album, keeping those they have. */
  tagAlbum: (id: Id, tags: string[]) => request<AlbumDetail>('POST', `/albums/${id}/tags`, { tags }),

  artists: (letter: ArtistLetter, page = 1, perPage = 100) =>
    request<ArtistsPage>('GET', `/artists?letter=${enc(letter)}&page=${page}&perPage=${perPage}`),
  artist: (id: Id) => request<ArtistDetail>('GET', `/artists/${id}`),
  renameArtist: (id: Id, name: string) => request<ArtistDetail>('PATCH', `/artists/${id}`, { name }),

  search: (q: string) => request<SearchResults>('GET', `/search?q=${enc(q)}`),
  /** n random songs, or the songs of one random album however many it has. */
  random: (n: number, f: RandomFilter) => {
    const params = new URLSearchParams(f.albums ? {} : { n: String(n) })
    if (f.rating === 'weighted') params.set('weighted', '1')
    else if (f.rating !== null) params.set('rating', String(f.rating))
    if (f.tag !== null) params.set('tag', f.tag)
    if (f.notPlayedDays !== null) params.set('notPlayedDays', String(f.notPlayedDays))
    return request<{ songs: Song[] }>('GET', `/random${f.albums ? '/album' : ''}?${params}`)
  },

  tags: () => request<{ tags: TagCount[] }>('GET', '/tags'),
  tag: (name: string) => request<TagDetail>('GET', `/tags/${enc(name)}`),

  changes: (f: ChangeFilter, perPage = 100) => {
    const params = new URLSearchParams({ page: String(f.page ?? 1), perPage: String(perPage) })
    if (f.field) params.set('field', f.field)
    if (f.status) params.set('status', f.status)
    if (f.album) params.set('album', f.album)
    if (f.artist) params.set('artist', f.artist)
    return request<ChangesPage>('GET', `/changes?${params}`)
  },
  /** Puts back old values; errors says, by id, why any couldn't be. */
  undoChanges: (ids: Id[]) =>
    request<{ changes: Change[]; errors: Record<Id, string> }>('POST', '/changes/undo', { ids }),

  enrichStatus: () => request<EnrichStatus>('GET', '/enrich'),
  /** Look up the next limit albums in the background; 0 for all. */
  startEnrich: (limit: number) => request<EnrichStatus>('POST', '/enrich', { limit }),
  stopEnrich: () => request<EnrichStatus>('DELETE', '/enrich'),
  /** Look the album up now, even if it was before, and apply a match. */
  lookUpAlbum: (id: Id) => request<AlbumLookupResult>('POST', `/albums/${id}/lookup`),

  playlists: () => request<{ playlists: PlaylistSummary[] }>('GET', '/playlists'),
  playlist: (id: Id) => request<PlaylistDetail>('GET', `/playlists/${id}`),
  createPlaylist: (name: string, songs: Id[] = []) =>
    request<PlaylistDetail>('POST', '/playlists', { name, songs }),
  renamePlaylist: (id: Id, name: string) => request<PlaylistDetail>('PATCH', `/playlists/${id}`, { name }),
  deletePlaylist: (id: Id) => request<void>('DELETE', `/playlists/${id}`),
  /** Replace the playlist's songs. */
  setPlaylistSongs: (id: Id, songs: Id[]) => request<PlaylistDetail>('PUT', `/playlists/${id}/songs`, { songs }),
  /** Add songs to the end of the playlist. */
  addToPlaylist: (id: Id, songs: Id[]) => request<PlaylistDetail>('POST', `/playlists/${id}/songs`, { songs }),
}
