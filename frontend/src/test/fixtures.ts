import type { Song } from '@/api/types'

// ids the size of the ones from the CockroachDB days, past 2^53
let nextId = 290215780405444609n

export function song(title: string, overrides: Partial<Song> = {}): Song {
  const id = String(nextId++)
  return {
    id,
    title,
    track: 1,
    rating: 0,
    artist: { id: '290158444372885505', name: 'Autechre' },
    album: { id: '290215756517015553', name: 'Amber' },
    audioUrl: `/file/${id}/file.mp3`,
    ...overrides,
  }
}

export const titles = (songs: { title: string }[]) => songs.map((s) => s.title)
