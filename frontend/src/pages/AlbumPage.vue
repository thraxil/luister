<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { History, SearchCheck, Tag } from '@lucide/vue'
import { api, ApiError } from '@/api/client'
import type { Id, Song } from '@/api/types'
import CoverImage from '@/components/CoverImage.vue'
import EditableTitle from '@/components/EditableTitle.vue'
import LoadState from '@/components/LoadState.vue'
import PageHeader from '@/components/PageHeader.vue'
import SongTable from '@/components/SongTable.vue'
import { useLoader, useTitle } from '@/composables'
import { lookupMessage } from '@/enrich'
import { albumRoute, artistRoute, changesRoute, displayName, displayYear, tagRoute } from '@/paths'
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

// Shows what's left here after songs were edited, or goes with them if that
// was everything.
async function edited(songs: Song[]) {
  const id = props.id
  try {
    const album = await api.album(id)
    if (props.id === id) data.value = album
  } catch (err) {
    if (props.id !== id) return
    if (err instanceof ApiError && err.notFound && songs[0]) await router.replace(albumRoute(songs[0].album.id))
    else notices.error("Couldn't reload the album", err)
  }
}

const addingTags = ref(false)
const tagDraft = ref('')
const savingTags = ref(false)

// the page is reused from one album to the next
watch(
  () => props.id,
  () => (addingTags.value = false),
)

function startTagging() {
  tagDraft.value = ''
  addingTags.value = true
}

async function saveTags() {
  const id = props.id
  savingTags.value = true
  try {
    const album = await api.tagAlbum(id, tagDraft.value.split(','))
    if (props.id !== id) return
    data.value = album
    addingTags.value = false
  } catch (err) {
    notices.error('Tagging the album failed', err)
  } finally {
    savingTags.value = false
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
        <button v-if="data.songs.length" type="button" class="link-button" @click="startTagging">
          <Tag :size="14" /> Tag all songs
        </button>
        <RouterLink :to="changesRoute({ album: data.id, status: 'all' })">
          <History :size="14" /> Its changes
        </RouterLink>
      </template>
    </PageHeader>
    <p v-if="data.tags.length" class="tags">
      <RouterLink
        v-for="tag in data.tags"
        :key="tag.name"
        :to="tagRoute(tag.name)"
        class="tag"
        :title="`On ${tag.songs} of ${data.songs.length} songs`"
      >
        {{ tag.name }}
        <span v-if="tag.songs < data.songs.length" class="muted">{{ tag.songs }}/{{ data.songs.length }}</span>
      </RouterLink>
    </p>
    <form v-if="addingTags" class="tag-editor" @submit.prevent="saveTags" @keydown.esc="addingTags = false">
      <input
        v-model="tagDraft"
        type="text"
        aria-label="Tags to add to all songs, separated by commas"
        placeholder="ambient, idm"
        :disabled="savingTags"
      />
      <button type="submit" class="button" :disabled="savingTags || !tagDraft.trim()">Add to all songs</button>
      <button type="button" class="button" :disabled="savingTags" @click="addingTags = false">Cancel</button>
    </form>
    <SongTable :key="data.id" :songs="data.songs" show-track :show-artist="showArtist" :show-album="false" sortable editable @edited="edited" />
  </template>
</template>
