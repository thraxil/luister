<script setup lang="ts">
import { useTitle } from '@/composables'

useTitle(() => 'Not found')
</script>

<template>
  <h1>Not found</h1>
  <p>There's no page here. <RouterLink to="/">Go home</RouterLink>.</p>
</template>
