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
}

export interface RecentSongsPage {
  /** Most recently added first. */
  songs: Song[]
  page: number
  perPage: number
  /** How many songs there are in all. */
  total: number
}

/** "A" to "Z", "#" for names that don't start with A-Z, "" for all. */
export type ArtistLetter = string

export interface ArtistsPage {
  artists: Ref[]
  letter: ArtistLetter
  page: number
  perPage: number
  /** How many artists match the letter (all artists if none). */
  total: number
  /** Artists under each letter of the index, A to Z then "#". */
  letters: { letter: ArtistLetter; count: number }[]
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

export interface PlaylistSummary {
  id: Id
  name: string
  songCount: number
  updatedAt: string
}

export interface PlaylistDetail {
  id: Id
  name: string
  updatedAt: string
  /** In playlist order; a song can be in it more than once. */
  songs: Song[]
}
