<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ExternalLink, Undo2, X } from '@lucide/vue'
import { api } from '@/api/client'
import type { Change, ChangeFilter, Id } from '@/api/types'
import CoverImage from '@/components/CoverImage.vue'
import EnrichPanel from '@/components/EnrichPanel.vue'
import LoadState from '@/components/LoadState.vue'
import { changeLabel, displayValue, fieldChoices, groupChanges, parseField, parseStatus, statusChoices } from '@/changes'
import { useLoader, useTitle } from '@/composables'
import { albumRoute, artistRoute, changesRoute, displayName, songRoute } from '@/paths'
import { useNotices } from '@/stores/notices'
import { usePlayerStore } from '@/stores/player'

const PER_PAGE = 100
const route = useRoute()
const router = useRouter()
const notices = useNotices()
const player = usePlayerStore()

const filter = computed<ChangeFilter>(() => ({
  field: parseField(route.query.field),
  status: parseStatus(route.query.status),
  album: typeof route.query.album === 'string' ? route.query.album : undefined,
  artist: typeof route.query.artist === 'string' ? route.query.artist : undefined,
  page: Math.max(1, Number(route.query.page) || 1),
}))

const { data, error, loading, reload } = useLoader(
  () => api.changes(filter.value, PER_PAGE),
  () => JSON.stringify(filter.value),
)
useTitle(() => 'Changes')

const pages = computed(() => Math.max(1, Math.ceil((data.value?.total ?? 0) / PER_PAGE)))
const groups = computed(() => groupChanges(data.value?.changes ?? []))
// the album or artist the list is narrowed to, named from its changes
const narrowedTo = computed(() => {
  const first = data.value?.changes[0]
  if (filter.value.album) return { what: 'album', name: first?.album?.name }
  if (filter.value.artist) {
    const artist = data.value?.changes.find((c) => c.artist?.id === filter.value.artist)?.artist
    return { what: 'artist', name: artist?.name }
  }
  return null
})

function setFilter(change: Partial<ChangeFilter>) {
  void router.push(changesRoute({ ...filter.value, page: 1, ...change }))
}

const busy = ref(new Set<Id>())
// why changes couldn't be undone, from the last try
const failures = ref<Record<Id, string>>({})

async function undo(changes: Change[]) {
  const ids = changes.filter((c) => c.undoable).map((c) => c.id)
  if (!ids.length || !data.value) return
  ids.forEach((id) => busy.value.add(id))
  try {
    const result = await api.undoChanges(ids)
    const updated = new Map(result.changes.map((c) => [c.id, c]))
    data.value = { ...data.value, changes: data.value.changes.map((c) => updated.get(c.id) ?? c) }
    failures.value = { ...failures.value, ...result.errors }
    // keep the player's queue and history in step with undone song titles
    for (const c of result.changes) {
      if (c.undoneAt && c.kind === 'song' && c.field === 'title' && c.object) {
        const { id, name } = c.object
        player.updateSongs((s) => (s.id === id ? { ...s, title: name } : s))
      }
    }
    const failed = Object.keys(result.errors).length
    if (failed) notices.error(`${failed} ${failed === 1 ? 'change' : 'changes'} couldn't be undone`)
  } catch (err) {
    notices.error('Undoing failed', err)
  } finally {
    ids.forEach((id) => busy.value.delete(id))
  }
}

function objectRoute(c: Change) {
  if (!c.object) return null
  return { song: songRoute, album: albumRoute, artist: artistRoute }[c.kind](c.object.id)
}
</script>

<template>
  <h1>Changes</h1>
  <p class="muted">
    Metadata fixed automatically from MusicBrainz, newest first. Undoing a change puts the old value back, and stops
    it being made again.
  </p>
  <EnrichPanel @reload="reload" />

  <div class="toolbar changes-filters">
    <select
      :value="filter.field"
      aria-label="Kind of change"
      @change="setFilter({ field: parseField(($event.target as HTMLSelectElement).value) })"
    >
      <option v-for="c in fieldChoices" :key="c.value" :value="c.value">{{ c.label }}</option>
    </select>
    <select
      :value="filter.status"
      aria-label="Undone or not"
      @change="setFilter({ status: parseStatus(($event.target as HTMLSelectElement).value) })"
    >
      <option v-for="c in statusChoices" :key="c.value" :value="c.value">{{ c.label }}</option>
    </select>
    <span v-if="narrowedTo" class="chip">
      Only {{ narrowedTo.what }} {{ narrowedTo.name ? `“${displayName(narrowedTo.name)}”` : '' }}
      <RouterLink :to="changesRoute({ field: filter.field, status: filter.status })" title="Show all" class="icon">
        <X :size="14" />
      </RouterLink>
    </span>
  </div>

  <LoadState :loading="loading" :error="error" />
  <template v-if="data">
    <nav v-if="pages > 1" class="pagination" aria-label="Pages">
      <RouterLink v-if="filter.page! > 1" :to="changesRoute({ ...filter, page: filter.page! - 1 })" rel="prev">
        ← Newer
      </RouterLink>
      <span>Page {{ filter.page }} of {{ pages }} · {{ data.total.toLocaleString() }} changes</span>
      <RouterLink v-if="filter.page! < pages" :to="changesRoute({ ...filter, page: filter.page! + 1 })" rel="next">
        Older →
      </RouterLink>
    </nav>
    <p v-if="data.changes.length === 0" class="muted">No changes here.</p>

    <section v-for="g in groups" :key="g.key" class="change-group">
      <header>
        <h2>
          <template v-if="g.album">
            <RouterLink v-if="g.artist" :to="artistRoute(g.artist.id)">{{ displayName(g.artist.name) }}</RouterLink>
            —
            <RouterLink :to="albumRoute(g.album.id)">{{ displayName(g.album.name) }}</RouterLink>
          </template>
          <template v-else-if="g.changes.every((c) => c.kind === 'artist' && c.field === 'merged_into')">
            Duplicate artists
          </template>
          <span v-else class="muted">An album since merged into another</span>
        </h2>
        <RouterLink
          v-if="g.album && !filter.album"
          :to="changesRoute({ field: filter.field, status: filter.status, album: g.album.id })"
          class="small"
        >
          Only this album
        </RouterLink>
        <a v-if="g.sourceUrl" :href="g.sourceUrl" target="_blank" rel="noopener" class="small">
          MusicBrainz <ExternalLink :size="12" />
        </a>
        <button
          v-if="g.changes.filter((c) => c.undoable).length > 1"
          type="button"
          class="button"
          :disabled="g.changes.some((c) => busy.has(c.id))"
          @click="undo(g.changes)"
        >
          <Undo2 :size="15" /> Undo all {{ g.changes.filter((c) => c.undoable).length }}
        </button>
      </header>
      <table class="changes">
        <tbody>
          <tr v-for="c in g.changes" :key="c.id" :class="{ undone: c.undoneAt }">
            <td class="what">
              <span class="muted small">{{ changeLabel(c) }}</span>
              <template v-if="c.kind === 'song'">
                <RouterLink v-if="c.object" :to="objectRoute(c)!">{{ displayName(c.object.name) }}</RouterLink>
              </template>
            </td>
            <td v-if="c.field === 'merged_into'" class="values">
              <template v-if="c.oldValue">{{ displayName(c.oldValue) }}</template>
              into
              <RouterLink :to="(c.kind === 'album' ? albumRoute : artistRoute)(c.newValue)">
                {{ c.kind === 'album' ? 'this album' : 'this artist' }}
              </RouterLink>
            </td>
            <td v-else-if="c.field === 'cover'" class="values"><CoverImage :url="c.coverUrl" alt="The cover added" /></td>
            <td v-else class="values">
              <del>{{ displayValue(c.field, c.oldValue) }}</del>
              →
              <ins>{{ displayValue(c.field, c.newValue) }}</ins>
            </td>
            <td class="status">
              <span v-if="c.undoneAt" class="muted small">Undone</span>
              <span v-else-if="failures[c.id]" class="error small">{{ failures[c.id] }}</span>
              <button
                v-else-if="c.undoable"
                type="button"
                class="icon"
                title="Undo: put the old value back"
                :disabled="busy.has(c.id)"
                @click="undo([c])"
              >
                <Undo2 :size="16" />
              </button>
              <span v-else class="muted small">{{ c.reason }}</span>
            </td>
          </tr>
        </tbody>
      </table>
    </section>

    <nav v-if="pages > 1 && data.changes.length > 20" class="pagination" aria-label="Pages">
      <RouterLink v-if="filter.page! > 1" :to="changesRoute({ ...filter, page: filter.page! - 1 })" rel="prev">
        ← Newer
      </RouterLink>
      <span>Page {{ filter.page }} of {{ pages }}</span>
      <RouterLink v-if="filter.page! < pages" :to="changesRoute({ ...filter, page: filter.page! + 1 })" rel="next">
        Older →
      </RouterLink>
    </nav>
  </template>
</template>
