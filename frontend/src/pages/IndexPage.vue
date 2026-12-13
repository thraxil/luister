<script setup lang="ts">
import { api } from '@/api/client'
import LoadState from '@/components/LoadState.vue'
import SongTable from '@/components/SongTable.vue'
import { useLoader, useTitle } from '@/composables'

useTitle(() => null)
const { data, error, loading } = useLoader(() => api.index())
</script>

<template>
  <LoadState :loading="loading" :error="error" />
  <template v-if="data">
    <p class="stats">
      {{ data.stats.songs.toLocaleString() }} songs
      <span class="muted">({{ data.stats.unratedSongs.toLocaleString() }} unrated)</span>
      by {{ data.stats.artists.toLocaleString() }} artists
    </p>

    <h2>Recently played</h2>
    <SongTable :songs="data.recentPlays.map((p) => p.song)" :bulk-actions="false" />

    <h2>Recently added</h2>
    <SongTable :songs="data.recentSongs" />
  </template>
</template>
