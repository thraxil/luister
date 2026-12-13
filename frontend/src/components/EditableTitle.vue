<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { Pencil } from 'lucide-vue-next'
import { displayName } from '@/paths'

const props = defineProps<{
  value: string
  /** Label for the edit button and input, e.g. "Rename album". */
  label: string
  /** Saves the new value; the form stays open if this throws. */
  save: (value: string) => Promise<void>
}>()

const editing = ref(false)
const saving = ref(false)
const draft = ref('')
const input = ref<HTMLInputElement | null>(null)

async function start() {
  draft.value = props.value
  editing.value = true
  await nextTick()
  input.value?.select()
}

async function submit() {
  if (draft.value === props.value) {
    editing.value = false
    return
  }
  saving.value = true
  try {
    await props.save(draft.value)
    editing.value = false
  } catch {
    // the caller reports the error; keep the form open to retry
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <form v-if="editing" class="editable-title" @submit.prevent="submit" @keydown.esc="editing = false">
    <input ref="input" v-model="draft" type="text" :aria-label="label" :disabled="saving" />
    <button type="submit" class="button" :disabled="saving">Save</button>
    <button type="button" class="button" :disabled="saving" @click="editing = false">Cancel</button>
  </form>
  <h1 v-else class="editable-title">
    {{ displayName(value) }}
    <button type="button" class="icon" :title="label" @click="start"><Pencil :size="16" /></button>
  </h1>
</template>
