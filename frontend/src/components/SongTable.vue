<script setup lang="ts">
import { ListPlus, ListStart, Play } from '@lucide/vue'
import type { Song } from '@/api/types'
import { albumRoute, artistRoute, displayName, songRoute } from '@/paths'
import { usePlayerStore } from '@/stores/player'
import AddToPlaylist from './AddToPlaylist.vue'
import StarRating from './StarRating.vue'

withDefaults(
  defineProps<{
    songs: Song[]
    showTrack?: boolean
    showArtist?: boolean
    showAlbum?: boolean
    /** Show "Play all" and "Queue all" above the table. */
    bulkActions?: boolean
  }>(),
  { showTrack: false, showArtist: true, showAlbum: true, bulkActions: true },
)

const player = usePlayerStore()
const playable = (songs: Song[]) => songs.filter((s) => s.audioUrl)
</script>

<template>
  <div class="song-table">
    <div v-if="bulkActions && songs.length > 1" class="toolbar">
      <button type="button" class="button" @click="player.playAll(playable(songs))">
        <Play :size="16" /> Play all
      </button>
      <button type="button" class="button" @click="player.enqueue(playable(songs))">
        <ListPlus :size="16" /> Queue all
      </button>
      <AddToPlaylist v-if="playable(songs).length" :songs="playable(songs)" labelled />
    </div>
    <table class="songs">
      <thead>
        <tr>
          <th class="actions"><span class="visually-hidden">Actions</span></th>
          <th v-if="showTrack" class="num">#</th>
          <th>Song</th>
          <th v-if="showArtist">Artist</th>
          <th v-if="showAlbum">Album</th>
          <th>Rating</th>
        </tr>
      </thead>
      <tbody>
        <!-- a playlist can have a song more than once -->
        <tr
          v-for="(song, i) in songs"
          :key="`${i}-${song.id}`"
          :class="{ current: player.current?.song.id === song.id }"
        >
          <td class="actions">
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
          <td><RouterLink :to="songRoute(song.id)">{{ displayName(song.title) }}</RouterLink></td>
          <td v-if="showArtist">
            <RouterLink :to="artistRoute(song.artist.id)">{{ displayName(song.artist.name) }}</RouterLink>
          </td>
          <td v-if="showAlbum">
            <RouterLink :to="albumRoute(song.album.id)">{{ displayName(song.album.name) }}</RouterLink>
          </td>
          <td><StarRating :song="song" /></td>
        </tr>
      </tbody>
    </table>
    <p v-if="songs.length === 0" class="muted">No songs.</p>
  </div>
</template>
