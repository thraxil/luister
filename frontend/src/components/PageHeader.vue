<script setup lang="ts">
// A page's kind ("Album", "Artist"...) above its title, with facts below.
defineProps<{ kind: string }>()
</script>

<template>
  <header class="page-header">
    <p class="kind">{{ kind }}</p>
    <slot />
    <p v-if="$slots.meta" class="meta"><slot name="meta" /></p>
  </header>
</template>
