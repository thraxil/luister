<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { ChevronUp, GripVertical, ListPlus, Play, Save, Trash2, X } from '@lucide/vue'
import { api } from '@/api/client'
import { displayName } from '@/paths'
import { useNotices } from '@/stores/notices'
import { NOT_PLAYED_DAYS, usePlayerStore } from '@/stores/player'
import { usePlaylists } from '@/stores/playlists'

defineEmits<{ close: [] }>()
const player = usePlayerStore()
const notices = useNotices()
const playlists = usePlaylists()
const tab = ref<'queue' | 'history'>('queue')

// tags radio can stick to, always with the one it's on
const tagNames = ref<string[]>([])
const radioTags = computed(() => {
  const tag = player.radioTag
  return tag === null || tagNames.value.includes(tag) ? tagNames.value : [tag, ...tagNames.value]
})
onMounted(async () => {
  try {
    const { tags } = await api.tags()
    tagNames.value = tags.filter((t) => t.songs > 0).map((t) => t.name)
  } catch (err) {
    notices.error('Could not fetch the tags', err)
  }
})

// saving the queue as a playlist: the current song, then the queue
const toSave = computed(() => [
  ...(player.current ? [player.current.song] : []),
  ...player.queue.map((q) => q.song),
])
const naming = ref(false)
const saving = ref(false)
const playlistName = ref('')
const nameInput = ref<HTMLInputElement | null>(null)

async function startSave() {
  playlistName.value = ''
  naming.value = true
  await nextTick()
  nameInput.value?.focus()
}

async function save() {
  const name = playlistName.value.trim()
  if (!name) return
  saving.value = true
  try {
    const songs = toSave.value
    await playlists.create(
      name,
      songs.map((s) => s.id),
    )
    notices.info(`Saved ${songs.length} ${songs.length === 1 ? 'song' : 'songs'} as the playlist "${name}"`)
    naming.value = false
  } catch (err) {
    notices.error('Saving the playlist failed', err)
  } finally {
    saving.value = false
  }
}

const dragFrom = ref<number | null>(null)
function onDragStart(e: DragEvent, i: number) {
  dragFrom.value = i
  // Firefox won't start a drag without data
  e.dataTransfer?.setData('text/plain', String(i))
  if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
}
function onDrop(i: number) {
  if (dragFrom.value !== null && dragFrom.value !== i) player.move(dragFrom.value, i)
  dragFrom.value = null
}
</script>

<template>
  <section class="queue-panel" aria-label="Queue">
    <header>
      <div class="tabs" role="tablist">
        <button type="button" role="tab" :aria-selected="tab === 'queue'" @click="tab = 'queue'">
          Queue ({{ player.queue.length }})
        </button>
        <button type="button" role="tab" :aria-selected="tab === 'history'" @click="tab = 'history'">
          History
        </button>
      </div>
      <button
        v-if="tab === 'queue' && toSave.length"
        type="button"
        class="icon"
        title="Save the current song and the queue as a playlist"
        @click="startSave"
      >
        <Save :size="17" />
      </button>
      <button
        v-if="tab === 'queue' && player.queue.length"
        type="button"
        class="icon"
        title="Clear the queue"
        @click="player.clearQueue()"
      >
        <Trash2 :size="17" />
      </button>
      <button type="button" class="icon" title="Close" @click="$emit('close')"><X :size="18" /></button>
    </header>
    <div class="radio-settings" role="group" aria-label="Radio">
      <label class="radio-toggle" title="Keep the queue topped up with random songs or albums">
        <input v-model="player.radio" type="checkbox" /> Radio
      </label>
      <select v-model="player.radioAlbums" aria-label="What radio plays" title="What radio plays">
        <option :value="false">Songs</option>
        <option :value="true">Albums</option>
      </select>
      <select v-model="player.radioRating" aria-label="Ratings radio picks" title="Ratings radio picks">
        <option :value="null">Any rating</option>
        <option value="weighted">Favour high ★</option>
        <option :value="0">Unrated</option>
        <option v-for="r in 5" :key="r" :value="r">{{ '★'.repeat(r) }}</option>
      </select>
      <select v-model="player.radioTag" aria-label="Tag radio sticks to" title="Tag radio sticks to">
        <option :value="null">Any tag</option>
        <option v-for="tag in radioTags" :key="tag" :value="tag">{{ tag }}</option>
      </select>
      <select
        v-model="player.radioNotPlayedDays"
        aria-label="Recently played songs radio skips"
        title="Recently played songs radio skips"
      >
        <option :value="null">Any last play</option>
        <option v-for="days in NOT_PLAYED_DAYS" :key="days" :value="days">
          Skip last {{ days === 1 ? 'day' : `${days} days` }}
        </option>
      </select>
    </div>
    <form v-if="naming" class="save-queue" @submit.prevent="save" @keydown.esc="naming = false">
      <input
        ref="nameInput"
        v-model="playlistName"
        type="text"
        placeholder="Playlist name"
        aria-label="Playlist name"
        :disabled="saving"
      />
      <button type="submit" class="button" :disabled="saving || !playlistName.trim()">Save playlist</button>
      <button type="button" class="button" :disabled="saving" @click="naming = false">Cancel</button>
    </form>

    <ol v-if="tab === 'queue'" class="queue-list">
      <li
        v-for="(item, i) in player.queue"
        :key="item.key"
        draggable="true"
        :class="{ dragging: dragFrom === i }"
        @dragstart="onDragStart($event, i)"
        @dragover.prevent
        @drop.prevent="onDrop(i)"
        @dragend="dragFrom = null"
      >
        <GripVertical :size="16" class="grip" aria-hidden="true" />
        <span class="what">
          <strong>{{ displayName(item.song.title) }}</strong>
          <span class="muted">{{ displayName(item.song.artist.name) }}</span>
        </span>
        <button type="button" class="icon" title="Play now" @click="player.jumpTo(item.key)">
          <Play :size="15" />
        </button>
        <!-- hidden, not removed, on the first row so the buttons line up -->
        <button
          type="button"
          class="icon"
          title="Move to top"
          :class="{ placeholder: i === 0 }"
          :disabled="i === 0"
          :aria-hidden="i === 0"
          @click="player.move(i, 0)"
        >
          <ChevronUp :size="15" />
        </button>
        <button type="button" class="icon" title="Remove" @click="player.remove(item.key)">
          <X :size="15" />
        </button>
      </li>
      <li v-if="player.queue.length === 0" class="muted empty">
        The queue is empty.{{ player.radio ? ' Radio will add songs shortly.' : '' }}
      </li>
    </ol>

    <ol v-else class="queue-list">
      <li v-for="(song, i) in player.history" :key="`${i}-${song.id}`">
        <span class="what">
          <strong>{{ displayName(song.title) }}</strong>
          <span class="muted">{{ displayName(song.artist.name) }}</span>
        </span>
        <button type="button" class="icon" title="Play again" @click="player.playNow(song)">
          <Play :size="15" />
        </button>
        <button type="button" class="icon" title="Add to queue" @click="player.enqueue([song])">
          <ListPlus :size="15" />
        </button>
      </li>
      <li v-if="player.history.length === 0" class="muted empty">Nothing played yet.</li>
    </ol>
  </section>
</template>
