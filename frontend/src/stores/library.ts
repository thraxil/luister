import { defineStore } from 'pinia'
import { reactive } from 'vue'
import { api } from '@/api/client'
import type { Id, Song } from '@/api/types'

/**
 * Ratings changed in this session, so every list showing a song (including
 * the queue restored from localStorage) shows its latest rating.
 */
export const useLibraryStore = defineStore('library', () => {
  const ratings = reactive(new Map<Id, number>())

  function rating(song: Song): number {
    return ratings.get(song.id) ?? song.rating
  }

  async function setRating(song: Song, value: number) {
    const before = rating(song)
    ratings.set(song.id, value)
    try {
      await api.setRating(song.id, value)
    } catch (err) {
      ratings.set(song.id, before)
      throw err
    }
  }

  return { rating, setRating }
})
