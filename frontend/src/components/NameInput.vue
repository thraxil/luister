<script setup lang="ts">
import { onBeforeUnmount, ref, useId, watch } from 'vue'
import { api } from '@/api/client'

// A text box for an artist or album that suggests the existing ones.
const props = defineProps<{ kind: 'artist' | 'album'; label: string; placeholder?: string; disabled?: boolean }>()
const value = defineModel<string>({ required: true })

const listId = useId()
const names = ref<string[]>([])
let timer: ReturnType<typeof setTimeout> | undefined
let seq = 0

watch(value, (v) => {
  clearTimeout(timer)
  const mine = ++seq
  const q = v.trim()
  if (!q) {
    names.value = []
    return
  }
  timer = setTimeout(async () => {
    try {
      const found = (await api.names(props.kind, q)).names
      if (mine === seq) names.value = found
    } catch {
      // the box works without suggestions
    }
  }, 150)
})
onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <label>
    {{ label }}
    <input
      v-model="value"
      type="text"
      autocomplete="off"
      :list="listId"
      :placeholder="placeholder"
      :disabled="disabled"
    />
    <datalist :id="listId"><option v-for="n in names" :key="n" :value="n" /></datalist>
  </label>
</template>
