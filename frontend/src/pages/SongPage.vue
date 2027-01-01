<script setup lang="ts">
import { ref, watch } from 'vue'
import { ListPlus, ListStart, Pencil, Play } from '@lucide/vue'
import { api } from '@/api/client'
import type { Id } from '@/api/types'
import AddToPlaylist from '@/components/AddToPlaylist.vue'
import EditSongs from '@/components/EditSongs.vue'
import EditableTitle from '@/components/EditableTitle.vue'
import LoadState from '@/components/LoadState.vue'
import PageHeader from '@/components/PageHeader.vue'
import StarRating from '@/components/StarRating.vue'
import { useLoader, useTitle } from '@/composables'
import { albumRoute, artistRoute, displayName, displayYear, formatDateTime, formatSize, tagRoute } from '@/paths'
import { useNotices } from '@/stores/notices'
import { usePlayerStore } from '@/stores/player'

const props = defineProps<{ id: Id }>()
const player = usePlayerStore()
const notices = useNotices()

const { data, error, loading, reload } = useLoader(
  () => api.song(props.id),
  () => props.id,
)
useTitle(() => (data.value ? displayName(data.value.title) : null))

async function rename(title: string) {
  try {
    data.value = await api.renameSong(props.id, title)
    player.updateSongs((s) => (s.id === props.id ? { ...s, title } : s))
  } catch (err) {
    notices.error('Renaming the song failed', err)
    throw err
  }
}

const moving = ref(false)
watch(
  () => props.id,
  () => (moving.value = false),
)
function moved() {
  moving.value = false
  void reload()
}

const editingTags = ref(false)
const tagDraft = ref('')
const savingTags = ref(false)

function editTags() {
  tagDraft.value = data.value?.tags.join(', ') ?? ''
  editingTags.value = true
}

async function saveTags() {
  savingTags.value = true
  try {
    data.value = await api.setTags(props.id, tagDraft.value.split(','))
    editingTags.value = false
  } catch (err) {
    notices.error('Saving the tags failed', err)
  } finally {
    savingTags.value = false
  }
}
</script>

<template>
  <LoadState :loading="loading" :error="error" />
  <template v-if="data">
    <PageHeader kind="Song">
      <EditableTitle :value="data.title" label="Rename song" :save="rename" />
      <template #meta>
        <RouterLink :to="artistRoute(data.artist.id)">{{ displayName(data.artist.name) }}</RouterLink>
        —
        <RouterLink :to="albumRoute(data.album.id)">{{ displayName(data.album.name) }}</RouterLink>
        <template v-if="displayYear(data.year)"> · {{ displayYear(data.year) }}</template>
        <template v-if="data.track"> · track {{ data.track }}</template>
      </template>
      <template #tools>
        <button type="button" class="link-button" @click="moving = !moving">
          <Pencil :size="14" /> Edit artist/album
        </button>
      </template>
    </PageHeader>
    <EditSongs v-if="moving" :songs="[data]" @saved="moved" @cancel="moving = false" />

    <div class="toolbar">
      <template v-if="data.audioUrl">
        <button type="button" class="button" @click="player.playNow(data)"><Play :size="16" /> Play</button>
        <button type="button" class="button" @click="player.playNext([data])">
          <ListStart :size="16" /> Play next
        </button>
        <button type="button" class="button" @click="player.enqueue([data])">
          <ListPlus :size="16" /> Add to queue
        </button>
        <AddToPlaylist :songs="[data]" labelled />
      </template>
      <span v-else class="muted">This song has no file to play.</span>
      <StarRating :song="data" class="toolbar-rating" />
    </div>

    <h2>Tags</h2>
    <form v-if="editingTags" class="tag-editor" @submit.prevent="saveTags" @keydown.esc="editingTags = false">
      <input
        v-model="tagDraft"
        type="text"
        aria-label="Tags, separated by commas"
        placeholder="ambient, idm"
        :disabled="savingTags"
      />
      <button type="submit" class="button" :disabled="savingTags">Save</button>
      <button type="button" class="button" :disabled="savingTags" @click="editingTags = false">Cancel</button>
    </form>
    <p v-else class="tags">
      <RouterLink v-for="tag in data.tags" :key="tag" :to="tagRoute(tag)" class="tag">{{ tag }}</RouterLink>
      <span v-if="data.tags.length === 0" class="muted">No tags.</span>
      <button type="button" class="icon" title="Edit tags" @click="editTags"><Pencil :size="15" /></button>
    </p>

    <h2>Plays</h2>
    <p v-if="!data.plays" class="muted">Not played yet.</p>
    <template v-else>
      <p>Played {{ data.plays === 1 ? 'once' : `${data.plays.toLocaleString()} times, most recently` }}:</p>
      <ul class="play-times">
        <li v-for="(time, i) in data.recentPlays" :key="i">{{ formatDateTime(time) }}</li>
      </ul>
      <p v-if="data.plays > data.recentPlays.length" class="muted small">
        and {{ (data.plays - data.recentPlays.length).toLocaleString() }} earlier
      </p>
    </template>

    <template v-if="data.file">
      <h2>File</h2>
      <dl class="details">
        <dt>Filename</dt>
        <dd>{{ data.file.filename }}</dd>
        <dt>Format</dt>
        <dd>{{ data.file.format || '—' }}</dd>
        <dt>Type</dt>
        <dd>{{ data.file.filetype || '—' }}</dd>
        <dt>Size</dt>
        <dd>{{ formatSize(data.file.size) }}</dd>
      </dl>
    </template>
  </template>
</template>
