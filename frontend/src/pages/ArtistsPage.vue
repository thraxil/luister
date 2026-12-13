<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@/api/client'
import LoadState from '@/components/LoadState.vue'
import { useLoader, useTitle } from '@/composables'
import { artistRoute, artistsRoute, displayName } from '@/paths'

const PER_PAGE = 100
const route = useRoute()
const page = computed(() => Math.max(1, Number(route.query.page) || 1))

const { data, error, loading } = useLoader(
  () => api.artists(page.value, PER_PAGE),
  () => page.value,
)
useTitle(() => (page.value > 1 ? `Artists, page ${page.value}` : 'Artists'))
const pages = computed(() => Math.max(1, Math.ceil((data.value?.total ?? 0) / PER_PAGE)))
</script>

<template>
  <h1>Artists</h1>
  <LoadState :loading="loading" :error="error" />
  <template v-if="data">
    <nav class="pagination" aria-label="Pages">
      <RouterLink v-if="page > 1" :to="artistsRoute(page - 1)" rel="prev">← Previous</RouterLink>
      <span>Page {{ page }} of {{ pages }}</span>
      <RouterLink v-if="page < pages" :to="artistsRoute(page + 1)" rel="next">Next →</RouterLink>
    </nav>
    <ul class="name-list">
      <li v-for="artist in data.artists" :key="artist.id">
        <RouterLink :to="artistRoute(artist.id)">{{ displayName(artist.name) }}</RouterLink>
      </li>
    </ul>
    <p v-if="data.artists.length === 0" class="muted">No artists on this page.</p>
  </template>
</template>
