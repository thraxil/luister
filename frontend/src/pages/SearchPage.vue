<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@/api/client'
import type { SearchResults } from '@/api/types'
import LoadState from '@/components/LoadState.vue'
import SongTable from '@/components/SongTable.vue'
import { useLoader, useTitle } from '@/composables'
import { albumRoute, artistRoute, displayName, displayYear } from '@/paths'

/** The server returns at most this many of each kind of result. */
const LIMIT = 200
const route = useRoute()
const q = computed(() => (typeof route.query.q === 'string' ? route.query.q.trim() : ''))

const { data, error, loading, reload } = useLoader<SearchResults | null>(
  () => (q.value ? api.search(q.value) : Promise.resolve(null)),
  () => q.value,
)
useTitle(() => (q.value ? `Search: ${q.value}` : 'Search'))
const nothing = computed(
  () =>
    data.value &&
    [data.value.artists, data.value.albums, data.value.songs, data.value.files].every((r) => !r.length),
)
</script>

<template>
  <h1>{{ q ? `Search: ${q}` : 'Search' }}</h1>
  <p v-if="!q" class="muted">Search for artists, albums, songs and filenames with the box at the top.</p>
  <LoadState v-else :loading="loading" :error="error" />
  <template v-if="data">
    <p v-if="nothing" class="muted">Nothing matches "{{ data.query }}".</p>

    <template v-if="data.artists.length">
      <h2>Artists <span class="muted small">{{ data.artists.length }}</span></h2>
      <ul class="name-list">
        <li v-for="artist in data.artists" :key="artist.id">
          <RouterLink :to="artistRoute(artist.id)">{{ displayName(artist.name) }}</RouterLink>
        </li>
      </ul>
    </template>

    <template v-if="data.albums.length">
      <h2>Albums <span class="muted small">{{ data.albums.length }}</span></h2>
      <ul class="album-list">
        <li v-for="album in data.albums" :key="album.id">
          <RouterLink :to="albumRoute(album.id)">{{ displayName(album.name) }}</RouterLink>
          <span class="muted small">
            <RouterLink :to="artistRoute(album.artist.id)">{{ displayName(album.artist.name) }}</RouterLink>
            {{ displayYear(album.year) }}
          </span>
        </li>
      </ul>
    </template>

    <template v-if="data.songs.length">
      <h2>Songs <span class="muted small">{{ data.songs.length }}</span></h2>
      <SongTable :songs="data.songs" sortable editable @edited="reload" />
    </template>

    <template v-if="data.files.length">
      <h2>Filenames <span class="muted small">{{ data.files.length }}</span></h2>
      <SongTable :songs="data.files" sortable editable show-filenames @edited="reload" />
    </template>

    <p v-if="[data.artists, data.albums, data.songs, data.files].some((r) => r.length >= LIMIT)" class="muted small">
      Some lists show only the first {{ LIMIT }} matches. Try a longer search.
    </p>
  </template>
</template>
