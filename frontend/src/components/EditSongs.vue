<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { api } from '@/api/client'
import type { Song } from '@/api/types'
import { displayName } from '@/paths'
import { sharedName, toEdit } from '@/songEdit'
import { useNotices } from '@/stores/notices'
import { usePlayerStore } from '@/stores/player'
import NameInput from './NameInput.vue'

// A form that changes the artist or album of some songs.
const props = defineProps<{ songs: Song[] }>()
const emit = defineEmits<{ saved: [songs: Song[]]; cancel: [] }>()

const player = usePlayerStore()
const notices = useNotices()
const form = reactive({ artist: '', album: '', albumArtist: '' })
const saving = ref(false)
const edit = computed(() => toEdit(form))
const count = (n: number) => (n === 1 ? '1 song' : `${n} songs`)

// what they have now, which is what an empty box keeps
const current = (names: string[]) => (names.length ? displayName(sharedName(names)) : '')
const artist = computed(() => current(props.songs.map((s) => s.artist.name)))
const album = computed(() => current(props.songs.map((s) => s.album.name)))

async function save() {
  if (!edit.value || !props.songs.length) return
  saving.value = true
  try {
    const { songs, newArtists } = await api.editSongs(
      props.songs.map((s) => s.id),
      edit.value,
    )
    const byId = new Map(songs.map((s) => [s.id, s]))
    player.updateSongs((s) => byId.get(s.id) ?? s)
    const made = newArtists.length ? ` (new: ${newArtists.map((n) => `"${n}"`).join(', ')})` : ''
    notices.info(`Changed ${count(songs.length)}${made}`)
    Object.assign(form, { artist: '', album: '', albumArtist: '' })
    emit('saved', songs)
  } catch (err) {
    notices.error('Changing the songs failed', err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <form class="edit-songs" @submit.prevent="save" @keydown.esc="emit('cancel')">
    <p class="muted small">
      {{ songs.length ? `Changing ${count(songs.length)}.` : 'Pick the songs to change (shift-click for a range).' }}
      Boxes left empty keep what's there.
    </p>
    <NameInput v-model="form.artist" kind="artist" label="Artist" :placeholder="artist" :disabled="saving" />
    <NameInput v-model="form.album" kind="album" label="Album" :placeholder="album" :disabled="saving" />
    <NameInput
      v-model="form.albumArtist"
      kind="artist"
      label="Album artist, for compilations"
      :placeholder="form.artist.trim() && form.album.trim() ? form.artist.trim() : ''"
      :disabled="saving"
    />
    <button type="submit" class="button" :disabled="saving || !edit || !songs.length">
      {{ saving ? 'Saving…' : 'Save' }}
    </button>
    <button type="button" class="button" :disabled="saving" @click="emit('cancel')">Cancel</button>
  </form>
</template>
