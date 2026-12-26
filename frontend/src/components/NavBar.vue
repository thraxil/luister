<script setup lang="ts">
import { ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Search } from '@lucide/vue'
import { artistsRoute, changesRoute, playlistsRoute, recentRoute, searchRoute, statsRoute } from '@/paths'

const route = useRoute()
const router = useRouter()
const q = ref('')

// show the current query while on the search page
watch(
  () => route.query.q,
  (query) => {
    if (route.name === 'search') q.value = typeof query === 'string' ? query : ''
  },
  { immediate: true },
)

function search() {
  if (q.value.trim()) router.push(searchRoute(q.value.trim()))
}
</script>

<template>
  <header class="nav">
    <RouterLink to="/" class="brand">Luister</RouterLink>
    <nav>
      <RouterLink :to="artistsRoute()">Artists</RouterLink>
      <RouterLink to="/t/">Tags</RouterLink>
      <RouterLink :to="playlistsRoute">Playlists</RouterLink>
      <RouterLink :to="recentRoute()">Recently added</RouterLink>
      <RouterLink :to="statsRoute()">Stats</RouterLink>
      <RouterLink :to="changesRoute()">Changes</RouterLink>
    </nav>
    <form class="search" role="search" @submit.prevent="search">
      <Search :size="16" aria-hidden="true" />
      <input v-model="q" type="search" placeholder="Search" aria-label="Search" />
    </form>
  </header>
</template>
