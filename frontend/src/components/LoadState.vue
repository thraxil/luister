<script setup lang="ts">
import { computed } from 'vue'
import { ApiError } from '@/api/client'

const props = defineProps<{ loading: boolean; error: unknown }>()

const message = computed(() => {
  const err = props.error
  if (err instanceof ApiError && err.notFound) return 'Not found.'
  if (err instanceof Error) return `Something went wrong: ${err.message}`
  return err ? 'Something went wrong.' : ''
})
</script>

<template>
  <p v-if="error" class="load-state error">{{ message }}</p>
  <p v-else-if="loading" class="load-state muted">Loading…</p>
</template>
