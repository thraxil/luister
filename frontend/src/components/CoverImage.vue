<script setup lang="ts">
import { ref, watch } from 'vue'

// An album cover. It shows nothing if there's none or it doesn't load.
// alt is empty where the album's name is already next to it.
const props = withDefaults(defineProps<{ url: string | undefined; alt?: string }>(), { alt: '' })
const failed = ref(false)
watch(
  () => props.url,
  () => (failed.value = false),
)
</script>

<template>
  <img v-if="url && !failed" class="cover" :src="url" :alt="alt" loading="lazy" @error="failed = true" />
</template>
