<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { Play } from '@lucide/vue'
import { api } from '@/api/client'
import LoadState from '@/components/LoadState.vue'
import PlaysChart from '@/components/PlaysChart.vue'
import SongTable from '@/components/SongTable.vue'
import TopList from '@/components/TopList.vue'
import { useLoader, useTitle } from '@/composables'
import { albumRoute, artistRoute, displayName, songRoute, statsRoute, tagRoute } from '@/paths'
import { parseStatsDays, STATS_RANGES } from '@/stats'
import { usePlayerStore } from '@/stores/player'

useTitle(() => 'Listening stats')
const route = useRoute()
const player = usePlayerStore()
const days = computed(() => parseStatsDays(route.query.days))

const { data, error, loading } = useLoader(
  () => api.stats(days.value),
  () => days.value,
)
const { data: rediscover, error: rediscoverError } = useLoader(() => api.rediscover())

const playable = computed(() => (data.value?.songs ?? []).map((s) => s.song).filter((s) => s.audioUrl))
const songs = computed(() =>
  (data.value?.songs ?? []).map(({ song, plays }) => ({
    key: song.id,
    to: songRoute(song.id),
    name: displayName(song.title),
    by: displayName(song.artist.name),
    plays,
  })),
)
const artists = computed(() =>
  (data.value?.artists ?? []).map(({ artist, plays }) => ({
    key: artist.id,
    to: artistRoute(artist.id),
    name: displayName(artist.name),
    plays,
  })),
)
const albums = computed(() =>
  (data.value?.albums ?? []).map(({ album, plays }) => ({
    key: album.id,
    to: albumRoute(album.id),
    name: displayName(album.name),
    by: displayName(album.artist.name),
    plays,
  })),
)
const tags = computed(() =>
  (data.value?.tags ?? []).map(({ name, plays }) => ({ key: name, to: tagRoute(name), name, plays })),
)
</script>

<template>
  <h1>Listening stats</h1>
  <nav class="letter-index" aria-label="Period">
    <RouterLink
      v-for="r in STATS_RANGES"
      :key="r.label"
      :to="statsRoute(r.days)"
      :aria-current="r.days === days ? 'page' : undefined"
      >{{ r.label }}</RouterLink
    >
  </nav>
  <!-- while another period loads, the last one stays, faded -->
  <LoadState :loading="loading && !data" :error="error" />
  <div v-if="data && !error" class="stats-period" :class="{ loading }">
    <p v-if="data.plays === 0" class="muted">Nothing played in this period.</p>
    <template v-else>
      <h2>{{ data.plays.toLocaleString() }} {{ data.plays === 1 ? 'play' : 'plays' }}, by {{ data.unit }}</h2>
      <PlaysChart :periods="data.periods" :unit="data.unit" />
      <div class="top-lists">
        <TopList title="Most played songs" :items="songs">
          <template #tools>
            <button v-if="playable.length" type="button" class="button small" @click="player.playAll(playable)">
              <Play :size="14" /> Play all
            </button>
          </template>
        </TopList>
        <TopList title="Most played artists" :items="artists" />
        <TopList title="Most played albums" :items="albums" />
        <TopList title="Most played tags" :items="tags" empty="No tagged songs played." />
      </div>
    </template>
  </div>

  <h2>Rediscover</h2>
  <p class="muted">Songs rated 4 or 5 stars that haven't been played in the last year.</p>
  <LoadState :loading="!rediscover && !rediscoverError" :error="rediscoverError" />
  <SongTable v-if="rediscover" :songs="rediscover.songs" />
</template>
