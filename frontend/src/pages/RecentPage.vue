<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@/api/client'
import LoadState from '@/components/LoadState.vue'
import SongTable from '@/components/SongTable.vue'
import { useLoader, useTitle } from '@/composables'
import { recentRoute } from '@/paths'

const PER_PAGE = 50
const route = useRoute()
const page = computed(() => Math.max(1, Number(route.query.page) || 1))

const { data, error, loading } = useLoader(
  () => api.recentSongs(page.value, PER_PAGE),
  () => page.value,
)

useTitle(() => (page.value > 1 ? `Recently added, page ${page.value}` : 'Recently added'))
const pages = computed(() => Math.max(1, Math.ceil((data.value?.total ?? 0) / PER_PAGE)))
</script>

<template>
  <h1>Recently added</h1>
  <LoadState :loading="loading" :error="error" />
  <template v-if="data">
    <nav v-if="pages > 1" class="pagination" aria-label="Pages">
      <RouterLink v-if="page > 1" :to="recentRoute(page - 1)" rel="prev">← Newer</RouterLink>
      <span>Page {{ page }} of {{ pages }}</span>
      <RouterLink v-if="page < pages" :to="recentRoute(page + 1)" rel="next">Older →</RouterLink>
    </nav>
    <SongTable :songs="data.songs" />
    <p v-if="data.songs.length === 0" class="muted">No songs here.</p>
    <nav v-if="pages > 1 && data.songs.length > 20" class="pagination" aria-label="Pages">
      <RouterLink v-if="page > 1" :to="recentRoute(page - 1)" rel="prev">← Newer</RouterLink>
      <span>Page {{ page }} of {{ pages }}</span>
      <RouterLink v-if="page < pages" :to="recentRoute(page + 1)" rel="next">Older →</RouterLink>
    </nav>
  </template>
</template>
