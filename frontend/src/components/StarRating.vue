<script setup lang="ts">
import { computed } from 'vue'
import { Star } from 'lucide-vue-next'
import type { Song } from '@/api/types'
import { useLibraryStore } from '@/stores/library'
import { useNotices } from '@/stores/notices'

const props = defineProps<{ song: Song }>()
const library = useLibraryStore()
const notices = useNotices()
const rating = computed(() => library.rating(props.song))

// clicking the current rating clears it
function rate(n: number) {
  const value = n === rating.value ? 0 : n
  library.setRating(props.song, value).catch((err) => notices.error('Saving the rating failed', err))
}
</script>

<template>
  <span class="rating" :class="`rating-${rating}`" role="group" :aria-label="`Rating: ${rating} of 5`">
    <button
      v-for="n in 5"
      :key="n"
      type="button"
      class="star"
      :class="{ on: n <= rating }"
      :title="n === rating ? 'Clear rating' : `Rate ${n}`"
      :aria-pressed="n <= rating"
      @click="rate(n)"
    >
      <Star :size="15" :fill="n <= rating ? 'currentColor' : 'none'" />
    </button>
  </span>
</template>
