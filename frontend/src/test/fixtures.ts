import type { Song } from '@/api/types'

let nextId = 1

export function song(title: string, overrides: Partial<Song> = {}): Song {
  const id = nextId++
  return {
    id,
    title,
    track: 1,
    rating: 0,
    artist: { id: 1, name: 'Autechre' },
    album: { id: 1, name: 'Amber' },
    audioUrl: `/file/${id}/file.mp3`,
    ...overrides,
  }
}

export const titles = (songs: { title: string }[]) => songs.map((s) => s.title)
