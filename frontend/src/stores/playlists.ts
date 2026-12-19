import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api } from '@/api/client'
import type { Id, PlaylistDetail, PlaylistSummary } from '@/api/types'

const byName = (a: PlaylistSummary, b: PlaylistSummary) =>
  a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }) || a.id.localeCompare(b.id)

/**
 * The list of playlists, for the playlists page and the "add to playlist"
 * menus. Loaded once, then kept up to date by the changes made through it.
 */
export const usePlaylists = defineStore('playlists', () => {
  const list = ref<PlaylistSummary[] | null>(null)
  let loading: Promise<void> | null = null

  /** Load the list, unless it's already loaded (or force). */
  function load(force = false): Promise<void> {
    if (list.value && !force) return Promise.resolve()
    loading ??= api
      .playlists()
      .then(({ playlists }) => {
        list.value = playlists
      })
      .finally(() => {
        loading = null
      })
    return loading
  }

  /** Bring a playlist's entry up to date with the server's answer. */
  function update(p: PlaylistDetail) {
    if (!list.value) return
    const summary: PlaylistSummary = { id: p.id, name: p.name, songCount: p.songs.length, updatedAt: p.updatedAt }
    list.value = [...list.value.filter((q) => q.id !== p.id), summary].sort(byName)
  }

  async function create(name: string, songs: Id[] = []): Promise<PlaylistDetail> {
    const p = await api.createPlaylist(name, songs)
    update(p)
    return p
  }

  async function add(id: Id, songs: Id[]): Promise<PlaylistDetail> {
    const p = await api.addToPlaylist(id, songs)
    update(p)
    return p
  }

  async function remove(id: Id) {
    await api.deletePlaylist(id)
    if (list.value) list.value = list.value.filter((p) => p.id !== id)
  }

  return { list, load, update, create, add, remove }
})
