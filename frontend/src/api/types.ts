// Mirrors the JSON written by api.go.

export interface Ref {
  id: number
  name: string
}

export interface Song {
  id: number
  title: string
  track: number
  rating: number
  artist: Ref
  album: Ref
  /** "" for a song with no file. */
  audioUrl: string
}

export interface SongDetail extends Song {
  year: string
  tags: string[]
  file: { filename: string; format: string; filetype: string; size: number } | null
}

export interface Album {
  id: number
  name: string
  artist: Ref
  year: string
}

export interface AlbumDetail extends Album {
  songs: Song[]
}

export interface ArtistDetail {
  id: number
  name: string
  albums: Album[]
  songs: Song[]
}

export interface Play {
  playedAt: string
  song: Song
}

export interface IndexData {
  stats: { songs: number; unratedSongs: number; artists: number }
  recentPlays: Play[]
  recentSongs: Song[]
}

export interface ArtistsPage {
  artists: Ref[]
  page: number
  perPage: number
  total: number
}

export interface SearchResults {
  query: string
  artists: Ref[]
  albums: Album[]
  songs: Song[]
}

export interface TagCount {
  name: string
  songs: number
}

export interface TagDetail {
  name: string
  songs: Song[]
}
