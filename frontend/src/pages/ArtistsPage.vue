<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@/api/client'
import LoadState from '@/components/LoadState.vue'
import { useLoader, useTitle } from '@/composables'
import { artistRoute, artistsRoute, displayName, parseArtistLetter } from '@/paths'

const PER_PAGE = 100
const route = useRoute()
const letter = computed(() => parseArtistLetter(route.query.letter))
const page = computed(() => Math.max(1, Number(route.query.page) || 1))

const { data, error, loading } = useLoader(
  () => api.artists(letter.value, page.value, PER_PAGE),
  () => [letter.value, page.value],
)

const heading = computed(() => (letter.value ? `Artists: ${letter.value}` : 'Artists'))
useTitle(() => (page.value > 1 ? `${heading.value}, page ${page.value}` : heading.value))
const pages = computed(() => Math.max(1, Math.ceil((data.value?.total ?? 0) / PER_PAGE)))
// keep the index on screen while the next letter loads
const letters = computed(() => data.value?.letters ?? [])
</script>

<template>
  <h1>{{ heading }}</h1>
  <nav v-if="letters.length" class="letter-index" aria-label="Artists by first letter">
    <RouterLink :to="artistsRoute()" :aria-current="letter === '' ? 'page' : undefined">All</RouterLink>
    <template v-for="l in letters" :key="l.letter">
      <RouterLink
        v-if="l.count > 0"
        :to="artistsRoute(l.letter)"
        :aria-current="letter === l.letter ? 'page' : undefined"
        :title="`${l.count.toLocaleString()} ${l.count === 1 ? 'artist' : 'artists'}`"
      >
        {{ l.letter }}
      </RouterLink>
      <span v-else class="empty" :title="`No artists under ${l.letter}`">{{ l.letter }}</span>
    </template>
  </nav>

  <LoadState :loading="loading" :error="error" />
  <template v-if="data">
    <nav v-if="pages > 1" class="pagination" aria-label="Pages">
      <RouterLink v-if="page > 1" :to="artistsRoute(letter, page - 1)" rel="prev">← Previous</RouterLink>
      <span>Page {{ page }} of {{ pages }}</span>
      <RouterLink v-if="page < pages" :to="artistsRoute(letter, page + 1)" rel="next">Next →</RouterLink>
    </nav>
    <p v-if="letter === '#'" class="muted small">Names that don't start with a letter from A to Z.</p>
    <ul class="name-list">
      <li v-for="artist in data.artists" :key="artist.id">
        <RouterLink :to="artistRoute(artist.id)">{{ displayName(artist.name) }}</RouterLink>
      </li>
    </ul>
    <p v-if="data.artists.length === 0" class="muted">No artists here.</p>
    <nav v-if="pages > 1 && data.artists.length > 40" class="pagination" aria-label="Pages">
      <RouterLink v-if="page > 1" :to="artistsRoute(letter, page - 1)" rel="prev">← Previous</RouterLink>
      <span>Page {{ page }} of {{ pages }}</span>
      <RouterLink v-if="page < pages" :to="artistsRoute(letter, page + 1)" rel="next">Next →</RouterLink>
    </nav>
  </template>
</template>
