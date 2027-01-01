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
  /** Its album's cover, or "". Missing on songs queued before covers. */
  coverUrl?: string
  /** Times played. Missing on songs queued before it was added. */
  plays?: number
  /** Its file's name, where songs can be edited: on artists, albums and searches. */
  filename?: string
}

/** What to change on some songs; what's left out stays as it is. */
export interface SongEdit {
  artist?: string
  album?: string
  /** Left out, it's the artist given, or stays as it is on a compilation. */
  albumArtist?: string
}

export interface SongEditResult {
  songs: Song[]
  /** Artists that didn't exist before. */
  newArtists: string[]
}

export interface SongDetail extends Song {
  year: string
  tags: string[]
  file: { filename: string; format: string; filetype: string; size: number } | null
  /** When it was last played, up to 10 times, newest first. */
  recentPlays: string[]
}

export interface Album {
  id: Id
  name: string
  artist: Ref
  year: string
  /** "" for an album with no cover. */
  coverUrl: string
}

export interface AlbumDetail extends Album {
  songs: Song[]
  /** Tags on any of its songs, with how many of them have each. */
  tags: TagCount[]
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

export type PlayPeriodUnit = 'day' | 'week' | 'month'

/** The plays in one day, week or month. Dates are YYYY-MM-DD, inclusive. */
export interface PlayPeriod {
  start: string
  end: string
  plays: number
}

/** Plays in some period, with up to 10 of each most played thing. */
export interface PlayStats {
  plays: number
  unit: PlayPeriodUnit
  periods: PlayPeriod[]
  songs: { song: Song; plays: number }[]
  artists: { artist: Ref; plays: number }[]
  albums: { album: Album; plays: number }[]
  /** A play counts towards each of the song's tags. */
  tags: { name: string; plays: number }[]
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
  /** Songs that match only by filename. */
  files: Song[]
}

export interface TagCount {
  name: string
  songs: number
}

/** Which songs a random pick chooses from; all of them have a file. */
export interface RandomFilter {
  /**
   * Pick one album and take its songs that match the rest, in track order,
   * rather than single songs.
   */
  albums: boolean
  /**
   * Only songs with this rating (0 for unrated), 'weighted' for any but the
   * higher the likelier, or null for any.
   */
  rating: number | 'weighted' | null
  /** Only songs with this tag; null for any. */
  tag: string | null
  /** No songs played in this many days; null to allow them. */
  notPlayedDays: number | null
}

export interface TagDetail {
  name: string
  songs: Song[]
}

export type ChangeKind = 'album' | 'artist' | 'song'
export type ChangeField = 'name' | 'title' | 'year' | 'track' | 'artist' | 'cover' | 'merged_into'
export type ChangeStatus = 'active' | 'undone' | 'all'

/** A metadata change made automatically, such as from MusicBrainz. */
export interface Change {
  id: Id
  createdAt: string
  kind: ChangeKind
  field: ChangeField
  /** For merged_into, the name of the duplicate merged, or empty after a rename. */
  oldValue: string
  /** For merged_into, the id of the album or artist it was merged into. */
  newValue: string
  /** The field's value now. */
  current: string
  source: string
  /** The record the new value came from, e.g. a MusicBrainz release. */
  sourceUrl: string
  /** The cover added, for changes to covers; otherwise "". */
  coverUrl: string
  undoneAt: string | null
  undoable: boolean
  /** Why it can't be undone, if it can't. */
  reason: string
  /** What changed; null if it's since been merged away. */
  object: Ref | null
  /** The album whose lookup made the change (none for duplicate artists), and its artist. */
  album: Ref | null
  artist: Ref | null
}

export interface ChangesPage {
  changes: Change[]
  page: number
  perPage: number
  total: number
}

export interface ChangeFilter {
  field?: ChangeField | ''
  status?: ChangeStatus | ''
  album?: Id
  artist?: Id
  page?: number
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

/** Batch MusicBrainz lookups run from the web app. */
export interface EnrichStatus {
  /** False when the server has no MusicBrainz contact; reason says so. */
  available: boolean
  reason: string
  running: boolean
  stopping: boolean
  startedAt: string | null
  finishedAt: string | null
  /** Albums and songs the run was asked to look up; 0 for all. */
  limit: number
  /** Lookups made so far, of total: albums, then songs, then fingerprints. */
  done: number
  total: number
  matched: number
  noMatch: number
  skipped: number
  errors: number
  changes: number
  /** Songs on albums that didn't match, looked up on their own. */
  songs: number
  songsMatched: number
  /** Songs still unmatched, looked up by their audio. */
  fingerprints: number
  fingerprintsMatched: number
  /** Albums whose cover was looked for, and how many got one. */
  covers: number
  coversFound: number
  /** Duplicate artists and albums merged at the end. */
  merged: number
  /** Why the last run stopped early, if it did. */
  error: string
  /** Lookups not made yet, or that failed: the sum of the four below. */
  remaining: number
  remainingAlbums: number
  /** Songs on albums that didn't match; more come as albums are looked up. */
  remainingSongs: number
  /** Songs to look up by their audio; 0 when that's off. */
  remainingFingerprints: number
  /** Albums whose cover to look for. */
  remainingCovers: number
  /** Duplicate artists and albums a run would merge. */
  duplicates: number
  /** Why songs aren't looked up by their audio, or empty if they are. */
  fingerprintReason: string
}

export type LookupStatus = 'matched' | 'no_match' | 'skipped' | 'error'

export interface AlbumLookupResult {
  status: LookupStatus
  note: string
  changes: number
  /** The album afterwards: a rename can merge it into another. */
  albumId: Id
  /** Songs looked up one by one, when the album didn't match. */
  songs: number
  songsMatched: number
  /** Songs then looked up by their audio. */
  fingerprints: number
  fingerprintsMatched: number
  /** Whether it had no cover and one was found. */
  coverAdded: boolean
}
