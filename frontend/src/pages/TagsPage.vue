<script setup lang="ts">
import { computed, ref } from 'vue'
import { api } from '@/api/client'
import LoadState from '@/components/LoadState.vue'
import { useLoader, useTitle } from '@/composables'
import { tagRoute } from '@/paths'

useTitle(() => 'Tags')
const { data, error, loading } = useLoader(() => api.tags())
const filter = ref('')
const tags = computed(() => {
  const f = filter.value.trim().toLowerCase()
  const all = data.value?.tags ?? []
  return f ? all.filter((t) => t.name.toLowerCase().includes(f)) : all
})
</script>

<template>
  <h1>Tags</h1>
  <LoadState :loading="loading" :error="error" />
  <template v-if="data">
    <input v-model="filter" type="search" class="filter" placeholder="Filter tags" aria-label="Filter tags" />
    <ul class="tag-list">
      <li v-for="tag in tags" :key="tag.name">
        <RouterLink :to="tagRoute(tag.name)">{{ tag.name }}</RouterLink>
        <span class="muted small">{{ tag.songs }}</span>
      </li>
    </ul>
    <p v-if="tags.length === 0" class="muted">No tags.</p>
  </template>
</template>
