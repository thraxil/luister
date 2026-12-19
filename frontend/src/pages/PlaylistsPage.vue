<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Plus } from '@lucide/vue'
import LoadState from '@/components/LoadState.vue'
import { useTitle } from '@/composables'
import { playlistRoute } from '@/paths'
import { useNotices } from '@/stores/notices'
import { usePlaylists } from '@/stores/playlists'

useTitle(() => 'Playlists')
const router = useRouter()
const notices = useNotices()
const playlists = usePlaylists()

const error = ref<unknown>(null)
// always fetch: another device may have changed them
playlists.load(true).catch((err: unknown) => {
  error.value = err
})
const loading = computed(() => !playlists.list && !error.value)

const newName = ref('')
const creating = ref(false)

async function create() {
  const name = newName.value.trim()
  if (!name) return
  creating.value = true
  try {
    const p = await playlists.create(name)
    await router.push(playlistRoute(p.id))
  } catch (err) {
    notices.error('Creating the playlist failed', err)
  } finally {
    creating.value = false
  }
}
</script>

<template>
  <h1>Playlists</h1>
  <form class="toolbar" @submit.prevent="create">
    <input v-model="newName" type="text" placeholder="New playlist name" aria-label="New playlist name" />
    <button type="submit" class="button" :disabled="creating || !newName.trim()">
      <Plus :size="16" /> Create
    </button>
  </form>

  <LoadState :loading="loading" :error="error" />
  <template v-if="playlists.list">
    <ul class="name-list">
      <li v-for="p in playlists.list" :key="p.id">
        <RouterLink :to="playlistRoute(p.id)">{{ p.name }}</RouterLink>
        <span class="muted small"> {{ p.songCount }} {{ p.songCount === 1 ? 'song' : 'songs' }}</span>
      </li>
    </ul>
    <p v-if="playlists.list.length === 0" class="muted">
      No playlists yet. Create one here, save the queue from the queue panel, or use "Add to playlist" on any song.
    </p>
  </template>
</template>
