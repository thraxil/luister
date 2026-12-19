<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref } from 'vue'
import { Plus } from '@lucide/vue'
import type { Song } from '@/api/types'
import { displayName } from '@/paths'
import { useNotices } from '@/stores/notices'
import { usePlaylists } from '@/stores/playlists'

// A button that opens a menu of playlists to add songs to, with a way to
// start a new one.
const props = withDefaults(
  defineProps<{
    songs: Song[]
    /** A labelled button (toolbars) rather than an icon (song rows). */
    labelled?: boolean
  }>(),
  { labelled: false },
)

const playlists = usePlaylists()
const notices = useNotices()
const open = ref(false)
const busy = ref(false)
const naming = ref(false)
const newName = ref('')
const root = ref<HTMLElement | null>(null)
const nameInput = ref<HTMLInputElement | null>(null)

function onOutside(e: PointerEvent) {
  if (root.value && !root.value.contains(e.target as Node)) close()
}

function close() {
  open.value = false
  naming.value = false
  document.removeEventListener('pointerdown', onOutside)
}

async function toggle() {
  if (open.value) return close()
  open.value = true
  document.addEventListener('pointerdown', onOutside)
  try {
    await playlists.load()
  } catch (err) {
    notices.error('Could not load the playlists', err)
    close()
  }
}

onBeforeUnmount(close)

const ids = () => props.songs.map((s) => s.id)
const what = () => (props.songs.length === 1 ? `"${displayName(props.songs[0]!.title)}"` : `${props.songs.length} songs`)

async function addTo(id: string, name: string) {
  busy.value = true
  try {
    await playlists.add(id, ids())
    notices.info(`Added ${what()} to "${name}"`)
    close()
  } catch (err) {
    notices.error(`Adding to "${name}" failed`, err)
  } finally {
    busy.value = false
  }
}

async function startNew() {
  naming.value = true
  newName.value = ''
  await nextTick()
  nameInput.value?.focus()
}

async function createNew() {
  const name = newName.value.trim()
  if (!name) return
  busy.value = true
  try {
    await playlists.create(name, ids())
    notices.info(`Added ${what()} to the new playlist "${name}"`)
    close()
  } catch (err) {
    notices.error('Creating the playlist failed', err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <span ref="root" class="add-to-playlist" @keydown.esc="close">
    <button
      v-if="labelled"
      type="button"
      class="button"
      aria-haspopup="menu"
      :aria-expanded="open"
      @click="toggle"
    >
      <Plus :size="16" /> Add to playlist
    </button>
    <button
      v-else
      type="button"
      class="icon"
      title="Add to playlist"
      aria-haspopup="menu"
      :aria-expanded="open"
      @click="toggle"
    >
      <Plus :size="16" />
    </button>
    <div v-if="open" class="menu" role="menu" aria-label="Add to playlist">
      <p v-if="!playlists.list" class="muted small">Loading…</p>
      <template v-else>
        <button
          v-for="p in playlists.list"
          :key="p.id"
          type="button"
          role="menuitem"
          :disabled="busy"
          @click="addTo(p.id, p.name)"
        >
          {{ p.name }} <span class="muted small">{{ p.songCount }}</span>
        </button>
        <form v-if="naming" class="new-playlist" @submit.prevent="createNew">
          <input
            ref="nameInput"
            v-model="newName"
            type="text"
            placeholder="Playlist name"
            aria-label="New playlist name"
            :disabled="busy"
          />
          <button type="submit" class="button" :disabled="busy || !newName.trim()">Create</button>
        </form>
        <button v-else type="button" role="menuitem" class="new" :disabled="busy" @click="startNew">
          <Plus :size="14" /> New playlist…
        </button>
      </template>
    </div>
  </span>
</template>
