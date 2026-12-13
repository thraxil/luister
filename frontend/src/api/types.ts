// Mirrors the JSON written by api.go.
//
// Ids are strings: many are around 3e17, past the 2^53 that a JavaScript
// number holds exactly.

export type Id = string

export interface Ref {
  id: Id
  name: string
}

export interface Song {
  id: Id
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
  id: Id
  name: string
  artist: Ref
  year: string
}

export interface AlbumDetail extends Album {
  songs: Song[]
}

export interface ArtistDetail {
  id: Id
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
