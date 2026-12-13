<script setup lang="ts">
import { X } from 'lucide-vue-next'
import NavBar from '@/components/NavBar.vue'
import PlayerBar from '@/components/PlayerBar.vue'
import { useNotices } from '@/stores/notices'

const notices = useNotices()
</script>

<template>
  <NavBar />
  <div class="notices" aria-live="polite">
    <p v-for="n in notices.notices" :key="n.id" class="notice" :class="n.kind">
      {{ n.message }}
      <button type="button" class="icon" title="Dismiss" @click="notices.dismiss(n.id)"><X :size="14" /></button>
    </p>
  </div>
  <main>
    <RouterView />
  </main>
  <PlayerBar />
</template>
