<script setup lang="ts">
import { useRouter } from 'vue-router'
import { api } from '@/api/client'
import type { Id } from '@/api/types'
import EditableTitle from '@/components/EditableTitle.vue'
import LoadState from '@/components/LoadState.vue'
import PageHeader from '@/components/PageHeader.vue'
import SongTable from '@/components/SongTable.vue'
import { useLoader, useTitle } from '@/composables'
import { albumRoute, artistRoute, displayName, displayYear } from '@/paths'
import { useNotices } from '@/stores/notices'
import { usePlayerStore } from '@/stores/player'

const props = defineProps<{ id: Id }>()
const router = useRouter()
const player = usePlayerStore()
const notices = useNotices()

const { data, error, loading } = useLoader(
  () => api.artist(props.id),
  () => props.id,
)
useTitle(() => (data.value ? displayName(data.value.name) : null))

async function rename(name: string) {
  const oldId = props.id
  try {
    const artist = await api.renameArtist(oldId, name)
    player.updateSongs((s) => (s.artist.id === oldId ? { ...s, artist: { id: artist.id, name: artist.name } } : s))
    if (artist.id !== oldId) {
      notices.info(`Merged into the existing artist "${displayName(artist.name)}"`)
      await router.replace(artistRoute(artist.id))
    } else {
      data.value = artist
    }
  } catch (err) {
    notices.error('Renaming the artist failed', err)
    throw err
  }
}
</script>

<template>
  <LoadState :loading="loading" :error="error" />
  <template v-if="data">
    <PageHeader kind="Artist">
      <EditableTitle :value="data.name" label="Rename artist" :save="rename" />
      <template #meta>
        {{ data.albums.length }} {{ data.albums.length === 1 ? 'album' : 'albums' }} ·
        {{ data.songs.length }} {{ data.songs.length === 1 ? 'song' : 'songs' }}
      </template>
    </PageHeader>

    <template v-if="data.albums.length">
      <h2>Albums</h2>
      <ul class="album-list">
        <li v-for="album in data.albums" :key="album.id">
          <RouterLink :to="albumRoute(album.id)">{{ displayName(album.name) }}</RouterLink>
          <span class="muted small">{{ displayYear(album.year) }}</span>
        </li>
      </ul>
    </template>

    <h2>Songs</h2>
    <SongTable :songs="data.songs" :show-artist="false" sortable />
  </template>
</template>
