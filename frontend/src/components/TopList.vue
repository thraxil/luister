<script setup lang="ts">
// The most played of something, each with a bar for its share of the top one.
import { computed } from 'vue'

export interface TopItem {
  key: string
  to: string
  name: string
  /** Shown after the name, such as an album's artist. */
  by?: string
  plays: number
}
const props = defineProps<{ title: string; items: TopItem[]; empty?: string }>()
const most = computed(() => Math.max(1, ...props.items.map((i) => i.plays)))
</script>

<template>
  <section class="top-list">
    <header>
      <h2>{{ title }}</h2>
      <slot name="tools" />
    </header>
    <ol v-if="items.length">
      <li v-for="item in items" :key="item.key">
        <span class="what">
          <RouterLink :to="item.to">{{ item.name }}</RouterLink>
          <span v-if="item.by" class="by muted small">{{ item.by }}</span>
        </span>
        <span class="count" :title="item.plays === 1 ? '1 play' : `${item.plays.toLocaleString()} plays`">
          {{ item.plays.toLocaleString() }}
        </span>
        <span class="bar" aria-hidden="true" :style="{ width: `${(100 * item.plays) / most}%` }" />
      </li>
    </ol>
    <p v-else class="muted">{{ empty ?? 'Nothing yet.' }}</p>
  </section>
</template>
