<script setup lang="ts">
import { api } from '@/api/client'
import LoadState from '@/components/LoadState.vue'
import SongTable from '@/components/SongTable.vue'
import { useLoader, useTitle } from '@/composables'

const props = defineProps<{ name: string }>()
useTitle(() => props.name)
const { data, error, loading } = useLoader(
  () => api.tag(props.name),
  () => props.name,
)
</script>

<template>
  <h1>Tag: {{ name }}</h1>
  <LoadState :loading="loading" :error="error" />
  <SongTable v-if="data" :songs="data.songs" />
</template>
