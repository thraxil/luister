<script setup lang="ts">
import { computed } from 'vue'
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
  () => api.album(props.id),
  () => props.id,
)
useTitle(() => (data.value ? displayName(data.value.name) : null))

// a compilation's songs are by other artists than the album's
const showArtist = computed(() => data.value?.songs.some((s) => s.artist.id !== data.value?.artist.id) ?? false)

async function rename(name: string) {
  const oldId = props.id
  try {
    const album = await api.renameAlbum(oldId, name)
    player.updateSongs((s) => (s.album.id === oldId ? { ...s, album: { id: album.id, name: album.name } } : s))
    if (album.id !== oldId) {
      notices.info(`Merged into the existing album "${displayName(album.name)}"`)
      await router.replace(albumRoute(album.id))
    } else {
      data.value = album
    }
  } catch (err) {
    notices.error('Renaming the album failed', err)
    throw err
  }
}
</script>

<template>
  <LoadState :loading="loading" :error="error" />
  <template v-if="data">
    <PageHeader kind="Album">
      <EditableTitle :value="data.name" label="Rename album" :save="rename" />
      <template #meta>
        <RouterLink :to="artistRoute(data.artist.id)">{{ displayName(data.artist.name) }}</RouterLink>
        <template v-if="displayYear(data.year)"> · {{ displayYear(data.year) }}</template>
        · {{ data.songs.length }} {{ data.songs.length === 1 ? 'song' : 'songs' }}
      </template>
    </PageHeader>
    <SongTable :songs="data.songs" show-track :show-artist="showArtist" :show-album="false" />
  </template>
</template>
