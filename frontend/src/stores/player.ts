import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'
import type { RandomFilter, Song } from '@/api/types'

/** A song in the queue. The key tells apart two entries for the same song. */
export interface QueueItem {
  key: string
  song: Song
  /** Set if radio added it, rather than the listener. */
  radio?: true
}

// v1 stored ids as numbers, which rounded the big ones: those songs can't
// be played or counted, so v1 queues are dropped
export const STORAGE_KEY = 'luister.player.v2'
export const HISTORY_LIMIT = 50

interface Saved {
  current: QueueItem | null
  queue: QueueItem[]
  history: Song[]
  radio: boolean
  radioAlbums: RandomFilter['albums']
  radioRating: RandomFilter['rating']
  radioTag: RandomFilter['tag']
  radioNotPlayedDays: RandomFilter['notPlayedDays']
  position: number
}

/** The choices for leaving out songs played in the last so many days. */
export const NOT_PLAYED_DAYS = [1, 7, 30, 90, 365]

function parseRadioRating(value: unknown): RandomFilter['rating'] {
  if (value === 'weighted') return value
  return typeof value === 'number' && Number.isInteger(value) && value >= 0 && value <= 5 ? value : null
}

let keyCounter = 0
function newKey(): string {
  keyCounter += 1
  return `${Date.now().toString(36)}-${keyCounter}`
}

function load(): Partial<Saved> {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return {}
    const saved = JSON.parse(raw) as Partial<Saved>
    return typeof saved === 'object' && saved !== null ? saved : {}
  } catch {
    return {}
  }
}

/**
 * What's playing, what's queued and what was played. This is only state: the
 * playback controller (player/playback.ts) makes the audio element follow it.
 * The queue, history and settings are kept in localStorage so a reload picks
 * up where it left off.
 */
export const usePlayerStore = defineStore('player', () => {
  const saved = load()
  const current = ref<QueueItem | null>(saved.current ?? null)
  const queue = ref<QueueItem[]>(Array.isArray(saved.queue) ? saved.queue : [])
  /** Most recent first. */
  const history = ref<Song[]>(Array.isArray(saved.history) ? saved.history : [])
  /** Keep the queue topped up with random songs. */
  const radio = ref(saved.radio ?? true)
  /** Radio plays whole albums, less any songs the other settings rule out. */
  const radioAlbums = ref(saved.radioAlbums === true)
  // which songs radio picks
  const radioRating = ref(parseRadioRating(saved.radioRating))
  const radioTag = ref(typeof saved.radioTag === 'string' && saved.radioTag ? saved.radioTag : null)
  const radioNotPlayedDays = ref(
    NOT_PLAYED_DAYS.find((days) => days === saved.radioNotPlayedDays) ?? null,
  )
  /** The radio settings together: a new object whenever one changes. */
  const radioFilter = computed<RandomFilter>(() => ({
    albums: radioAlbums.value,
    rating: radioRating.value,
    tag: radioTag.value,
    notPlayedDays: radioNotPlayedDays.value,
  }))
  /** Whether playback should be running. */
  const playing = ref(false)
  /** Seconds into the current song. */
  const position = ref(typeof saved.position === 'number' ? saved.position : 0)
  const duration = ref(0)

  const upNext = computed(() => queue.value[0]?.song ?? null)

  function item(song: Song): QueueItem {
    return { key: newKey(), song }
  }

  function radioItem(song: Song): QueueItem {
    return { ...item(song), radio: true }
  }

  function retireCurrent() {
    if (current.value) {
      history.value.unshift(current.value.song)
      history.value.splice(HISTORY_LIMIT)
    }
  }

  function setCurrent(next: QueueItem | null) {
    current.value = next
    position.value = 0
    duration.value = 0
    if (!next) playing.value = false
  }

  /** Play a song right away, keeping the rest of the queue. */
  function playNow(song: Song) {
    playAll([song])
  }

  /** Play songs right away, in order, ahead of the rest of the queue. */
  function playAll(songs: Song[]) {
    playItems(songs.map(item))
  }

  function playItems(items: QueueItem[]) {
    const [first, ...rest] = items
    if (!first) return
    retireCurrent()
    setCurrent(first)
    queue.value.unshift(...rest)
    playing.value = true
  }

  /**
   * Switch radio on for one tag and play these first songs from it right
   * away. They replace what radio had queued; other queued songs stay.
   */
  function startTagRadio(tag: string, songs: Song[]) {
    radio.value = true
    radioTag.value = tag
    queue.value = queue.value.filter((q) => !q.radio)
    playItems(songs.map(radioItem))
  }

  /** Queue songs to play after the current one. */
  function playNext(songs: Song[]) {
    queue.value.unshift(...songs.map(item))
    startIfIdle()
  }

  /** Add songs to the end of the queue. */
  function enqueue(songs: Song[]) {
    queue.value.push(...songs.map(item))
    startIfIdle()
  }

  /** Add songs radio picked to the end of the queue. */
  function enqueueRadio(songs: Song[]) {
    queue.value.push(...songs.map(radioItem))
    startIfIdle()
  }

  // With nothing loaded, the first queued song becomes current (paused).
  function startIfIdle() {
    if (!current.value) setCurrent(queue.value.shift() ?? null)
  }

  /** Move on to the next queued song. */
  function next() {
    retireCurrent()
    setCurrent(queue.value.shift() ?? null)
  }

  /** Go back to the most recently played song. Returns false if there is none. */
  function previous(): boolean {
    const prev = history.value.shift()
    if (!prev) return false
    if (current.value) queue.value.unshift(current.value)
    setCurrent(item(prev))
    return true
  }

  /** Play a queued song now. The songs queued before it stay queued. */
  function jumpTo(key: string) {
    const idx = queue.value.findIndex((q) => q.key === key)
    if (idx < 0) return
    const [picked] = queue.value.splice(idx, 1)
    retireCurrent()
    setCurrent(picked ?? null)
    playing.value = true
  }

  function remove(key: string) {
    queue.value = queue.value.filter((q) => q.key !== key)
  }

  function move(from: number, to: number) {
    const [moved] = queue.value.splice(from, 1)
    if (moved) queue.value.splice(to, 0, moved)
  }

  function clearQueue() {
    queue.value = []
  }

  /**
   * Apply an edit (a rename, or a merge that changes an id) to every song
   * in the player, so the queue and history don't show stale names.
   */
  function updateSongs(update: (song: Song) => Song) {
    if (current.value) current.value = { ...current.value, song: update(current.value.song) }
    queue.value = queue.value.map((q) => ({ ...q, song: update(q.song) }))
    history.value = history.value.map(update)
  }

  function persist() {
    const state: Saved = {
      current: current.value,
      queue: queue.value,
      history: history.value,
      radio: radio.value,
      radioAlbums: radioAlbums.value,
      radioRating: radioRating.value,
      radioTag: radioTag.value,
      radioNotPlayedDays: radioNotPlayedDays.value,
      position: position.value,
    }
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(state))
    } catch {
      // storage full or unavailable: the queue just won't survive a reload
    }
  }

  // position changes several times a second; the playback controller saves it
  watch([current, queue, history, radio, radioFilter], persist, { deep: true })

  return {
    current,
    queue,
    history,
    radio,
    radioAlbums,
    radioRating,
    radioTag,
    radioNotPlayedDays,
    radioFilter,
    playing,
    position,
    duration,
    upNext,
    playNow,
    playAll,
    playNext,
    enqueue,
    enqueueRadio,
    startTagRadio,
    next,
    previous,
    jumpTo,
    remove,
    move,
    clearQueue,
    updateSongs,
    persist,
  }
})
