<script setup lang="ts">
// A page's kind ("Album", "Artist"...) above its title, with facts below,
// and then any tools for looking after it. The cover slot goes beside it all.
defineProps<{ kind: string }>()
</script>

<template>
  <header class="page-header">
    <slot name="cover" />
    <div class="about">
      <p class="kind">{{ kind }}</p>
      <slot />
      <p v-if="$slots.meta" class="meta"><slot name="meta" /></p>
      <p v-if="$slots.tools" class="tools small"><slot name="tools" /></p>
    </div>
  </header>
</template>
