<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { Square } from '@lucide/vue'
import { api } from '@/api/client'
import type { EnrichStatus } from '@/api/types'
import { batchLabel, batchSizes, progressLine, remainingLine } from '@/enrich'
import { useNotices } from '@/stores/notices'

// Runs MusicBrainz lookups in the background, and shows how they're going.
// "reload" asks for the list of changes to be loaded again.
const emit = defineEmits<{ reload: [] }>()
const notices = useNotices()

const POLL_MS = 3000
const status = ref<EnrichStatus | null>(null)
const busy = ref(false)
// changes the run had made when the list was last reloaded
const seen = ref(0)
let timer: ReturnType<typeof setTimeout> | undefined

const unseen = computed(() => (status.value ? status.value.changes - seen.value : 0))
// batch sizes worth offering: none bigger than what's left, and "all" once
const sizes = computed(() => {
  const left = status.value?.remaining ?? 0
  return batchSizes.filter((n) => n === 0 || n < left)
})

async function poll() {
  clearTimeout(timer)
  try {
    const s = await api.enrichStatus()
    const finished = status.value?.running && !s.running
    status.value = s
    if (finished && s.changes > seen.value) {
      notices.info(`MusicBrainz lookups finished: ${s.changes.toLocaleString()} changes`)
    }
  } catch {
    // try again next time
  }
  if (status.value?.running) timer = setTimeout(poll, POLL_MS)
}

async function start(limit: number) {
  const count = limit || (status.value?.remaining ?? 0)
  if (
    count > 1000 &&
    !window.confirm(
      `Look up ${count.toLocaleString()} albums and songs? MusicBrainz allows about one request a second, so that takes many hours. It can be stopped any time, and picks up where it left off.`,
    )
  ) {
    return
  }
  busy.value = true
  try {
    status.value = await api.startEnrich(limit)
    seen.value = 0
    timer = setTimeout(poll, POLL_MS)
  } catch (err) {
    notices.error("Couldn't start the MusicBrainz lookups", err)
    void poll()
  } finally {
    busy.value = false
  }
}

async function stop() {
  busy.value = true
  try {
    status.value = await api.stopEnrich()
  } catch (err) {
    notices.error("Couldn't stop the lookups", err)
  } finally {
    busy.value = false
  }
}

function showNew() {
  seen.value = status.value?.changes ?? 0
  emit('reload')
}

onMounted(async () => {
  await poll()
  // changes already in the list when the page loaded
  seen.value = status.value?.changes ?? 0
})
onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <section v-if="status" class="enrich-panel" aria-label="MusicBrainz lookups">
    <template v-if="!status.available">
      <p class="muted small">Looking albums up from here is off. {{ status.reason }}</p>
    </template>
    <template v-else-if="status.running">
      <p>
        <strong>{{ status.stopping ? 'Stopping…' : 'Looking up on MusicBrainz…' }}</strong>
        <span class="muted small">{{ progressLine(status) }}</span>
      </p>
      <progress :value="status.done" :max="status.total || 1" />
      <div class="toolbar">
        <button v-if="unseen > 0" type="button" class="button" @click="showNew">
          Show {{ unseen.toLocaleString() }} new {{ unseen === 1 ? 'change' : 'changes' }}
        </button>
        <button type="button" class="button" :disabled="busy || status.stopping" @click="stop">
          <Square :size="14" /> Stop
        </button>
      </div>
    </template>
    <template v-else>
      <p>
        {{ remainingLine(status) }}
        <span v-if="status.finishedAt" class="muted small">
          Last run: {{ progressLine(status) }}<template v-if="status.error"> · stopped: {{ status.error }}</template>
        </span>
      </p>
      <p v-if="status.fingerprintReason" class="muted small">
        Identifying unmatched songs by their audio is off. {{ status.fingerprintReason }}
      </p>
      <div class="toolbar">
        <button
          v-for="n in sizes"
          :key="n"
          type="button"
          class="button"
          :disabled="busy || !status.remaining"
          @click="start(n)"
        >
          {{ batchLabel(n, status.remaining) }}
        </button>
        <button
          v-if="!status.remaining && status.duplicates"
          type="button"
          class="button"
          :disabled="busy"
          @click="start(0)"
        >
          Merge duplicates
        </button>
        <button v-if="unseen > 0" type="button" class="button" @click="showNew">
          Show {{ unseen.toLocaleString() }} new {{ unseen === 1 ? 'change' : 'changes' }}
        </button>
      </div>
    </template>
  </section>
</template>
