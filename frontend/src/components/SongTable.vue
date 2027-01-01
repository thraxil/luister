<script setup lang="ts">
import { computed, ref } from 'vue'
import { ChevronDown, ChevronUp, ListPlus, ListStart, Pencil, Play } from '@lucide/vue'
import type { Id, Song } from '@/api/types'
import { albumRoute, artistRoute, displayName, songRoute } from '@/paths'
import { byFilename, selectTo } from '@/songEdit'
import { usePlayerStore } from '@/stores/player'
import AddToPlaylist from './AddToPlaylist.vue'
import EditSongs from './EditSongs.vue'
import StarRating from './StarRating.vue'

const props = withDefaults(
  defineProps<{
    songs: Song[]
    showTrack?: boolean
    showArtist?: boolean
    showAlbum?: boolean
    /** Show "Play all" and "Queue all" above the table. */
    bulkActions?: boolean
    /** Let the plays column sort the table, when the order given isn't the point. */
    sortable?: boolean
    /** Offer to change the artist or album of songs picked from the table. */
    editable?: boolean
    /** Always show filenames, not only when editing. */
    showFilenames?: boolean
  }>(),
  { showTrack: false, showArtist: true, showAlbum: true, bulkActions: true, sortable: false, editable: false, showFilenames: false },
)
/** Songs were given another artist or album; they're as they are now. */
const emit = defineEmits<{ edited: [songs: Song[]] }>()

const player = usePlayerStore()
const playable = (songs: Song[]) => songs.filter((s) => s.audioUrl)

const editing = ref(false)
const selected = ref(new Set<Id>())
/** The checkbox clicked last, where a shift-click's range starts. */
let anchor: Id | null = null
// songs leave the table once they belong elsewhere
const picked = computed(() => shown.value.filter((s) => selected.value.has(s.id)))

function setEditing(on: boolean) {
  editing.value = on
  selected.value = new Set()
  anchor = null
}
function pick(song: Song, e: MouseEvent) {
  const on = (e.target as HTMLInputElement).checked
  selected.value = selectTo(shown.value, selected.value, song.id, on, e.shiftKey ? anchor : null)
  anchor = song.id
}
function pickAll(e: Event) {
  selected.value = new Set((e.target as HTMLInputElement).checked ? props.songs.map((s) => s.id) : [])
}
function saved(songs: Song[]) {
  selected.value = new Set()
  anchor = null
  emit('edited', songs)
}

/** Sorted by plays, or null for the order given. */
const sort = ref<'descending' | 'ascending' | null>(null)
function cycleSort() {
  sort.value = sort.value === null ? 'descending' : sort.value === 'descending' ? 'ascending' : null
}
const shown = computed(() => {
  // songs from the same directory belong together
  if (editing.value) return byFilename(props.songs)
  if (!props.sortable || !sort.value) return props.songs
  const sign = sort.value === 'ascending' ? 1 : -1
  return [...props.songs].sort((a, b) => sign * ((a.plays ?? 0) - (b.plays ?? 0)))
})
</script>

<template>
  <div class="song-table">
    <div v-if="(bulkActions && songs.length > 1) || (editable && songs.length)" class="toolbar">
      <button v-if="songs.length > 1" type="button" class="button" @click="player.playAll(playable(shown))">
        <Play :size="16" /> Play all
      </button>
      <button v-if="songs.length > 1" type="button" class="button" @click="player.enqueue(playable(shown))">
        <ListPlus :size="16" /> Queue all
      </button>
      <AddToPlaylist v-if="songs.length > 1 && playable(songs).length" :songs="playable(shown)" labelled />
      <button v-if="editable" type="button" class="button" :aria-pressed="editing" @click="setEditing(!editing)">
        <Pencil :size="16" /> {{ editing ? 'Stop editing' : 'Edit artist/album' }}
      </button>
    </div>
    <EditSongs v-if="editing" :songs="picked" class="sticky" @saved="saved" @cancel="setEditing(false)" />
    <table class="songs">
      <thead>
        <tr>
          <th class="actions">
            <label v-if="editing" class="pick-all">
              <input
                type="checkbox"
                :checked="songs.length > 0 && picked.length === songs.length"
                :indeterminate="picked.length > 0 && picked.length < songs.length"
                @change="pickAll"
              />
              All
            </label>
            <span v-else class="visually-hidden">Actions</span>
          </th>
          <th v-if="showTrack" class="num">#</th>
          <th>Song</th>
          <th v-if="showArtist">Artist</th>
          <th v-if="showAlbum">Album</th>
          <th>Rating</th>
          <th v-if="sortable" class="num" :aria-sort="sort ?? 'none'">
            <button type="button" class="sort" title="Sort by plays" :disabled="editing" @click="cycleSort">
              Plays
              <ChevronDown v-if="sort === 'descending'" :size="14" />
              <ChevronUp v-else-if="sort === 'ascending'" :size="14" />
            </button>
          </th>
          <th v-else class="num">Plays</th>
        </tr>
      </thead>
      <tbody>
        <!-- a playlist can have a song more than once -->
        <tr
          v-for="(song, i) in shown"
          :key="`${i}-${song.id}`"
          :class="{ current: player.current?.song.id === song.id }"
        >
          <td v-if="editing" class="actions">
            <input
              type="checkbox"
              :checked="selected.has(song.id)"
              :aria-label="`Edit ${displayName(song.title)}`"
              title="Shift-click to pick a range"
              @click="pick(song, $event)"
            />
            <button v-if="song.audioUrl" type="button" class="icon" title="Play now" @click="player.playNow(song)">
              <Play :size="16" />
            </button>
          </td>
          <td v-else class="actions">
            <template v-if="song.audioUrl">
              <button type="button" class="icon" title="Play now" @click="player.playNow(song)">
                <Play :size="16" />
              </button>
              <button type="button" class="icon" title="Play next" @click="player.playNext([song])">
                <ListStart :size="16" />
              </button>
              <button type="button" class="icon" title="Add to queue" @click="player.enqueue([song])">
                <ListPlus :size="16" />
              </button>
              <AddToPlaylist :songs="[song]" />
            </template>
            <span v-else class="muted small" title="This song has no file">no file</span>
            <slot name="actions" :song="song" :index="i" />
          </td>
          <td v-if="showTrack" class="num">{{ song.track || '' }}</td>
          <td>
            <RouterLink :to="songRoute(song.id)">{{ displayName(song.title) }}</RouterLink>
            <div v-if="song.filename && (showFilenames || editing)" class="filename muted small">{{ song.filename }}</div>
          </td>
          <td v-if="showArtist">
            <RouterLink :to="artistRoute(song.artist.id)">{{ displayName(song.artist.name) }}</RouterLink>
          </td>
          <td v-if="showAlbum">
            <RouterLink :to="albumRoute(song.album.id)">{{ displayName(song.album.name) }}</RouterLink>
          </td>
          <td><StarRating :song="song" /></td>
          <td class="num">{{ (song.plays ?? 0).toLocaleString() }}</td>
        </tr>
      </tbody>
    </table>
    <p v-if="songs.length === 0" class="muted">No songs.</p>
  </div>
</template>
