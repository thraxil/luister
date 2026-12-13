<script setup lang="ts">
import { ref } from 'vue'
import { Search } from 'lucide-vue-next'
import { artistsPath, searchPath } from '@/paths'

const q = ref('')
function search() {
  if (q.value.trim()) window.location.href = searchPath(q.value.trim())
}
</script>

<template>
  <header class="nav">
    <RouterLink to="/" class="brand">Luister</RouterLink>
    <nav>
      <a :href="artistsPath">Artists</a>
      <RouterLink to="/t/">Tags</RouterLink>
    </nav>
    <form class="search" role="search" @submit.prevent="search">
      <Search :size="16" aria-hidden="true" />
      <input v-model="q" type="search" placeholder="Search" aria-label="Search" />
    </form>
  </header>
</template>
