<script setup lang="ts">
// Plays over time as columns. Hovering, or the arrow keys, shows each
// column's value; the table below has them all.
import { computed, ref, watch } from 'vue'
import type { PlayPeriod, PlayPeriodUnit } from '@/api/types'
import { axisTicks, periodName, periodTick } from '@/stats'

const props = defineProps<{ periods: PlayPeriod[]; unit: PlayPeriodUnit }>()

const ticks = computed(() => axisTicks(Math.max(0, ...props.periods.map((p) => p.plays))))
const top = computed(() => ticks.value[ticks.value.length - 1] ?? 1)
const percent = (plays: number) => `${(100 * plays) / top.value}%`
/** Label every so many columns, so there are at most six labels. */
const labelEvery = computed(() => Math.ceil(props.periods.length / 6))

const active = ref<number | null>(null)
watch(
  () => props.periods,
  () => (active.value = null),
)
const shown = computed(() => (active.value === null ? undefined : props.periods[active.value]))
/** Where the tooltip goes: over its column, but inside the chart. */
const tooltipStyle = computed(() => {
  const x = (100 * ((active.value ?? 0) + 0.5)) / props.periods.length
  return { left: `${x}%`, transform: `translateX(-${x}%)` }
})

function onKey(e: KeyboardEvent) {
  const last = props.periods.length - 1
  const from = active.value ?? last
  const to = { ArrowLeft: from - 1, ArrowRight: from + 1, Home: 0, End: last }[e.key]
  if (to === undefined) return
  e.preventDefault()
  active.value = Math.min(last, Math.max(0, to))
}
const plays = (n: number) => `${n.toLocaleString()} ${n === 1 ? 'play' : 'plays'}`
</script>

<template>
  <div class="plays-chart">
    <div class="plot">
      <div v-for="t in ticks" :key="t" class="gridline" :style="{ bottom: percent(t) }">
        <span>{{ t.toLocaleString() }}</span>
      </div>
      <div
        class="columns"
        tabindex="0"
        role="group"
        :aria-label="`Plays per ${unit}. Use the arrow keys to read each ${unit}.`"
        @keydown="onKey"
        @focus="active ??= periods.length - 1"
        @blur="active = null"
        @pointerleave="active = null"
      >
        <div
          v-for="(p, i) in periods"
          :key="p.start"
          class="column"
          :class="{ active: active === i }"
          @pointerenter="active = i"
          @pointerdown="active = i"
        >
          <div v-if="p.plays" class="bar" :style="{ height: percent(p.plays) }" />
        </div>
      </div>
      <div v-if="shown" class="tooltip" role="status" :style="tooltipStyle">
        <strong>{{ plays(shown.plays) }}</strong> {{ periodName(shown, unit) }}
      </div>
    </div>
    <div class="axis" aria-hidden="true">
      <div v-for="(p, i) in periods" :key="p.start">
        <span v-if="i % labelEvery === 0" :class="{ extra: i % (2 * labelEvery) !== 0 }">{{ periodTick(p, unit) }}</span>
      </div>
    </div>
    <details>
      <summary class="small muted">Show as a table</summary>
      <table>
        <thead>
          <tr>
            <th>{{ { day: 'Day', week: 'Week', month: 'Month' }[unit] }}</th>
            <th>Plays</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="p in periods" :key="p.start">
            <td>{{ periodName(p, unit) }}</td>
            <td>{{ p.plays.toLocaleString() }}</td>
          </tr>
        </tbody>
      </table>
    </details>
  </div>
</template>
