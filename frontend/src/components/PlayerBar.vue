<script setup lang="ts">
import { ref } from 'vue'
import { ListMusic, Pause, Play, Radio, SkipBack, SkipForward } from '@lucide/vue'
import { usePlayback } from '@/player/playback'
import { albumRoute, artistRoute, displayName, formatTime, songRoute } from '@/paths'
import { usePlayerStore } from '@/stores/player'
import CoverImage from './CoverImage.vue'
import QueuePanel from './QueuePanel.vue'
import StarRating from './StarRating.vue'

const player = usePlayerStore()
const playback = usePlayback()
const showQueue = ref(false)

function onSeek(e: Event) {
  playback.seek(Number((e.target as HTMLInputElement).value))
}
</script>

<template>
  <QueuePanel v-if="showQueue" @close="showQueue = false" />
  <footer class="player-bar" aria-label="Player">
    <div class="transport">
      <button type="button" class="icon" title="Previous (p)" @click="playback.previous()">
        <SkipBack :size="20" />
      </button>
      <button
        type="button"
        class="icon play"
        :title="player.playing ? 'Pause (space)' : 'Play (space)'"
        :disabled="!player.current"
        @click="playback.toggle()"
      >
        <Pause v-if="player.playing" :size="24" />
        <Play v-else :size="24" />
      </button>
      <button
        type="button"
        class="icon"
        title="Next (n)"
        :disabled="!player.current"
        @click="playback.next()"
      >
        <SkipForward :size="20" />
      </button>
    </div>

    <div class="now-playing">
      <RouterLink
        v-if="player.current?.song.coverUrl"
        :to="albumRoute(player.current.song.album.id)"
        class="thumbnail"
        :title="displayName(player.current.song.album.name)"
      >
        <CoverImage :url="player.current.song.coverUrl" :alt="displayName(player.current.song.album.name)" />
      </RouterLink>
      <div v-if="player.current" class="song">
        <div class="what">
          <RouterLink :to="songRoute(player.current.song.id)" class="title">{{
            displayName(player.current.song.title)
          }}</RouterLink>
          <span class="muted">
            <RouterLink :to="artistRoute(player.current.song.artist.id)">{{
              displayName(player.current.song.artist.name)
            }}</RouterLink>
            —
            <RouterLink :to="albumRoute(player.current.song.album.id)">{{
              displayName(player.current.song.album.name)
            }}</RouterLink>
          </span>
        </div>
        <div class="seek">
          <span class="time">{{ formatTime(player.position) }}</span>
          <input
            type="range"
            min="0"
            :max="player.duration || 0"
            step="1"
            :value="player.position"
            aria-label="Seek"
            @input="onSeek"
          />
          <span class="time">{{ formatTime(player.duration) }}</span>
        </div>
      </div>
      <span v-else class="muted">Nothing playing</span>
    </div>

    <div class="extras">
      <StarRating v-if="player.current" :song="player.current.song" />
      <button
        type="button"
        class="icon"
        :class="{ active: player.radio }"
        :title="player.radio ? `Radio on: random ${player.radioAlbums ? 'albums' : 'songs'} keep the queue going` : 'Radio off'"
        :aria-pressed="player.radio"
        @click="player.radio = !player.radio"
      >
        <Radio :size="18" />
      </button>
      <button
        type="button"
        class="icon"
        :class="{ active: showQueue }"
        :title="player.upNext ? `Queue: next is ${displayName(player.upNext.title)}` : 'Queue'"
        :aria-expanded="showQueue"
        @click="showQueue = !showQueue"
      >
        <ListMusic :size="18" />
        <span class="badge">{{ player.queue.length }}</span>
      </button>
    </div>
  </footer>
</template>
