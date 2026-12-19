<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { ChevronDown, ChevronUp, Trash2, X } from '@lucide/vue'
import { api } from '@/api/client'
import type { Id, Song } from '@/api/types'
import EditableTitle from '@/components/EditableTitle.vue'
import LoadState from '@/components/LoadState.vue'
import PageHeader from '@/components/PageHeader.vue'
import SongTable from '@/components/SongTable.vue'
import { useLoader, useTitle } from '@/composables'
import { playlistsRoute } from '@/paths'
import { useNotices } from '@/stores/notices'
import { usePlaylists } from '@/stores/playlists'

const props = defineProps<{ id: Id }>()
const router = useRouter()
const notices = useNotices()
const playlists = usePlaylists()

const { data, error, loading } = useLoader(
  () => api.playlist(props.id),
  () => props.id,
)
useTitle(() => data.value?.name ?? null)

async function rename(name: string) {
  try {
    data.value = await api.renamePlaylist(props.id, name)
    playlists.update(data.value)
  } catch (err) {
    notices.error('Renaming the playlist failed', err)
    throw err
  }
}

const saving = ref(false)

/** Save a new order of songs; the page shows it straight away. */
async function save(songs: Song[]) {
  if (!data.value) return
  const before = data.value
  data.value = { ...before, songs }
  saving.value = true
  try {
    data.value = await api.setPlaylistSongs(
      props.id,
      songs.map((s) => s.id),
    )
    playlists.update(data.value)
  } catch (err) {
    data.value = before
    notices.error('Saving the playlist failed', err)
  } finally {
    saving.value = false
  }
}

function move(from: number, to: number) {
  if (!data.value) return
  const songs = [...data.value.songs]
  const [moved] = songs.splice(from, 1)
  if (!moved) return
  songs.splice(to, 0, moved)
  void save(songs)
}

function removeAt(index: number) {
  if (!data.value) return
  void save(data.value.songs.filter((_, i) => i !== index))
}

async function deletePlaylist() {
  if (!data.value || !confirm(`Delete the playlist "${data.value.name}"? The songs stay in the library.`)) return
  try {
    await playlists.remove(props.id)
    notices.info(`Deleted the playlist "${data.value.name}"`)
    await router.push(playlistsRoute)
  } catch (err) {
    notices.error('Deleting the playlist failed', err)
  }
}
</script>

<template>
  <LoadState :loading="loading" :error="error" />
  <template v-if="data">
    <PageHeader kind="Playlist">
      <EditableTitle :value="data.name" label="Rename playlist" :save="rename" />
      <template #meta>
        {{ data.songs.length }} {{ data.songs.length === 1 ? 'song' : 'songs' }}
        ·
        <button type="button" class="icon danger" @click="deletePlaylist">
          <Trash2 :size="14" /> Delete playlist
        </button>
      </template>
    </PageHeader>
    <SongTable :songs="data.songs">
      <template #actions="{ index }">
        <span class="playlist-actions">
          <button
            type="button"
            class="icon"
            title="Move up"
            :disabled="saving || index === 0"
            @click="move(index, index - 1)"
          >
            <ChevronUp :size="16" />
          </button>
          <button
            type="button"
            class="icon"
            title="Move down"
            :disabled="saving || index === data.songs.length - 1"
            @click="move(index, index + 1)"
          >
            <ChevronDown :size="16" />
          </button>
          <button
            type="button"
            class="icon"
            title="Remove from playlist"
            :disabled="saving"
            @click="removeAt(index)"
          >
            <X :size="16" />
          </button>
        </span>
      </template>
    </SongTable>
  </template>
</template>
