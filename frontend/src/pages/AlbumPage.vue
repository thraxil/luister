<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { History, SearchCheck } from '@lucide/vue'
import { api } from '@/api/client'
import type { Id } from '@/api/types'
import CoverImage from '@/components/CoverImage.vue'
import EditableTitle from '@/components/EditableTitle.vue'
import LoadState from '@/components/LoadState.vue'
import PageHeader from '@/components/PageHeader.vue'
import SongTable from '@/components/SongTable.vue'
import { useLoader, useTitle } from '@/composables'
import { lookupMessage } from '@/enrich'
import { albumRoute, artistRoute, changesRoute, displayName, displayYear } from '@/paths'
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

const lookingUp = ref(false)

// Looks the album up on MusicBrainz now, and shows what it changed.
async function lookUp() {
  const oldId = props.id
  lookingUp.value = true
  try {
    const result = await api.lookUpAlbum(oldId)
    const message = lookupMessage(result)
    if (result.status === 'error') notices.error(message)
    else notices.info(message)
    if (!result.changes) return
    const album = await api.album(result.albumId)
    // keep the queue and history in step with the new names (a merge
    // moves every song, so the album has them all)
    const songs = new Map(album.songs.map((s) => [s.id, s]))
    player.updateSongs((s) => songs.get(s.id) ?? s)
    if (album.id !== oldId) {
      notices.info('Renamed, and merged into an album that already had that name')
      await router.replace(albumRoute(album.id))
    } else {
      data.value = album
    }
  } catch (err) {
    notices.error("Couldn't look the album up on MusicBrainz", err)
  } finally {
    lookingUp.value = false
  }
}
</script>

<template>
  <LoadState :loading="loading" :error="error" />
  <template v-if="data">
    <PageHeader kind="Album">
      <template #cover><CoverImage :url="data.coverUrl" :alt="`Cover of ${displayName(data.name)}`" /></template>
      <EditableTitle :value="data.name" label="Rename album" :save="rename" />
      <template #meta>
        <RouterLink :to="artistRoute(data.artist.id)">{{ displayName(data.artist.name) }}</RouterLink>
        <template v-if="displayYear(data.year)"> · {{ displayYear(data.year) }}</template>
        · {{ data.songs.length }} {{ data.songs.length === 1 ? 'song' : 'songs' }}
      </template>
      <template #tools>
        <button type="button" class="link-button" :disabled="lookingUp" @click="lookUp">
          <SearchCheck :size="14" /> {{ lookingUp ? 'Looking it up…' : 'Look up on MusicBrainz' }}
        </button>
        <RouterLink :to="changesRoute({ album: data.id, status: 'all' })">
          <History :size="14" /> Its changes
        </RouterLink>
      </template>
    </PageHeader>
    <SongTable :songs="data.songs" show-track :show-artist="showArtist" :show-album="false" sortable />
  </template>
</template>
