<script setup lang="ts">
import { ref } from 'vue'
import { Radio } from '@lucide/vue'
import { api } from '@/api/client'
import LoadState from '@/components/LoadState.vue'
import SongTable from '@/components/SongTable.vue'
import { useLoader, useTitle } from '@/composables'
import { usePlayback } from '@/player/playback'

const props = defineProps<{ name: string }>()
useTitle(() => props.name)
const { data, error, loading } = useLoader(
  () => api.tag(props.name),
  () => props.name,
)

const playback = usePlayback()
const starting = ref(false)
async function startRadio() {
  starting.value = true
  await playback.startTagRadio(props.name)
  starting.value = false
}
</script>

<template>
  <h1>Tag: {{ name }}</h1>
  <LoadState :loading="loading" :error="error" />
  <template v-if="data">
    <div v-if="data.songs.length" class="toolbar">
      <button
        type="button"
        class="button"
        title="Play random songs with this tag, and keep going"
        :disabled="starting"
        @click="startRadio"
      >
        <Radio :size="16" /> Radio from this tag
      </button>
    </div>
    <SongTable :songs="data.songs" sortable />
  </template>
</template>
