import { beforeEach, describe, expect, it } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import { HISTORY_LIMIT, STORAGE_KEY, usePlayerStore } from './player'
import { song, titles } from '@/test/fixtures'

function queued(store: ReturnType<typeof usePlayerStore>) {
  return titles(store.queue.map((q) => q.song))
}

beforeEach(() => {
  localStorage.clear()
  setActivePinia(createPinia())
})

describe('player store', () => {
  it('starts empty', () => {
    const p = usePlayerStore()
    expect(p.current).toBeNull()
    expect(p.queue).toEqual([])
    expect(p.radio).toBe(true)
    expect(p.radioRating).toBeNull()
    expect(p.playing).toBe(false)
  })

  it('enqueue loads the first song, paused, when nothing is current', () => {
    const p = usePlayerStore()
    p.enqueue([song('a'), song('b')])
    expect(p.current?.song.title).toBe('a')
    expect(p.playing).toBe(false)
    expect(queued(p)).toEqual(['b'])

    p.enqueue([song('c')])
    expect(queued(p)).toEqual(['b', 'c'])
  })

  it('playNow plays immediately, keeps the queue, and moves the old song to history', () => {
    const p = usePlayerStore()
    p.enqueue([song('a'), song('b')])
    p.playNow(song('x'))
    expect(p.current?.song.title).toBe('x')
    expect(p.playing).toBe(true)
    expect(queued(p)).toEqual(['b'])
    expect(titles(p.history)).toEqual(['a'])
  })

  it('playAll plays the first song and queues the rest ahead of the queue', () => {
    const p = usePlayerStore()
    p.enqueue([song('a'), song('b')])
    p.playAll([song('x'), song('y'), song('z')])
    expect(p.current?.song.title).toBe('x')
    expect(queued(p)).toEqual(['y', 'z', 'b'])
  })

  it('playAll with no songs does nothing', () => {
    const p = usePlayerStore()
    p.playAll([])
    expect(p.current).toBeNull()
    expect(p.playing).toBe(false)
  })

  it('playNext puts songs at the front of the queue', () => {
    const p = usePlayerStore()
    p.enqueue([song('a'), song('b')])
    p.playNext([song('x'), song('y')])
    expect(queued(p)).toEqual(['x', 'y', 'b'])
  })

  it('the same song can be queued twice with distinct keys', () => {
    const p = usePlayerStore()
    const s = song('a')
    p.enqueue([song('first'), s, s])
    const [k1, k2] = p.queue.map((q) => q.key)
    expect(k1).not.toBe(k2)
    p.remove(k1!)
    expect(p.queue.map((q) => q.key)).toEqual([k2])
  })

  it('next advances and stops at the end of the queue', () => {
    const p = usePlayerStore()
    p.playAll([song('a'), song('b')])
    p.position = 42
    p.next()
    expect(p.current?.song.title).toBe('b')
    expect(p.position).toBe(0)
    expect(p.playing).toBe(true)
    p.next()
    expect(p.current).toBeNull()
    expect(p.playing).toBe(false)
    expect(titles(p.history)).toEqual(['b', 'a'])
  })

  it('previous goes back and requeues the current song', () => {
    const p = usePlayerStore()
    p.playAll([song('a'), song('b')])
    p.next()
    expect(p.previous()).toBe(true)
    expect(p.current?.song.title).toBe('a')
    expect(queued(p)).toEqual(['b'])
    expect(p.history).toEqual([])
    expect(p.previous()).toBe(false)
  })

  it('jumpTo plays a queued song and keeps the songs before it queued', () => {
    const p = usePlayerStore()
    p.enqueue([song('cur'), song('a'), song('b'), song('c')])
    p.jumpTo(p.queue[1]!.key)
    expect(p.current?.song.title).toBe('b')
    expect(p.playing).toBe(true)
    expect(queued(p)).toEqual(['a', 'c'])
    expect(titles(p.history)).toEqual(['cur'])
  })

  it('move reorders the queue', () => {
    const p = usePlayerStore()
    p.enqueue([song('cur'), song('a'), song('b'), song('c')])
    p.move(2, 0)
    expect(queued(p)).toEqual(['c', 'a', 'b'])
    p.move(0, 2)
    expect(queued(p)).toEqual(['a', 'b', 'c'])
  })

  it('caps the history', () => {
    const p = usePlayerStore()
    p.playAll(Array.from({ length: HISTORY_LIMIT + 10 }, (_, i) => song(`s${i}`)))
    for (let i = 0; i < HISTORY_LIMIT + 5; i++) p.next()
    expect(p.history).toHaveLength(HISTORY_LIMIT)
    expect(p.history[0]?.title).toBe(`s${HISTORY_LIMIT + 4}`)
  })

  it('saves the queue to localStorage and restores it', async () => {
    const p = usePlayerStore()
    p.playAll([song('a'), song('b')])
    p.next()
    p.radio = false
    p.radioAlbums = true
    p.radioRating = 'weighted'
    p.radioTag = 'ambient'
    p.radioNotPlayedDays = 30
    p.position = 12.5
    p.persist()
    await nextTick()

    setActivePinia(createPinia())
    const restored = usePlayerStore()
    expect(restored.current?.song.title).toBe('b')
    expect(titles(restored.history)).toEqual(['a'])
    expect(restored.radio).toBe(false)
    expect(restored.radioFilter).toEqual({ albums: true, rating: 'weighted', tag: 'ambient', notPlayedDays: 30 })
    expect(restored.position).toBe(12.5)
    // a reload never starts playing by itself
    expect(restored.playing).toBe(false)
  })

  it('ignores a bad saved radio tag or number of days', () => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify({ radioTag: 3, radioNotPlayedDays: 12 }))
    expect(usePlayerStore().radioFilter).toEqual({ albums: false, rating: null, tag: null, notPlayedDays: null })
  })

  it('ignores a bad saved radio rating', () => {
    for (const bad of [6, -1, 2.5, '3', true]) {
      localStorage.setItem(STORAGE_KEY, JSON.stringify({ radioRating: bad }))
      setActivePinia(createPinia())
      expect(usePlayerStore().radioRating).toBeNull()
    }
  })

  it('updateSongs edits songs everywhere without changing what is loaded', () => {
    const p = usePlayerStore()
    const amber = { id: '7', name: 'Amber' }
    p.playAll([song('a', { album: amber }), song('b'), song('c', { album: amber })])
    p.next()
    const key = p.current?.key
    p.updateSongs((s) => (s.album.id === '7' ? { ...s, album: { id: '9', name: 'Amber (merged)' } } : s))
    expect(p.current?.key).toBe(key)
    expect(p.history[0]?.album).toEqual({ id: '9', name: 'Amber (merged)' })
    expect(p.queue[0]?.song.album).toEqual({ id: '9', name: 'Amber (merged)' })
    expect(p.current?.song.album.name).toBe('Amber')
  })

  it('drops queues saved before ids were strings', () => {
    localStorage.setItem(
      'luister.player.v1',
      JSON.stringify({ current: { key: 'k', song: song('old') }, queue: [], history: [], radio: true, position: 0 }),
    )
    expect(usePlayerStore().current).toBeNull()
  })

  it('keeps big ids exactly through a save and restore', async () => {
    const p = usePlayerStore()
    const s = song('a')
    p.playNow(s)
    p.persist()
    await nextTick()
    setActivePinia(createPinia())
    expect(usePlayerStore().current?.song.id).toBe(s.id)
  })

  it('ignores unreadable saved state', () => {
    localStorage.setItem(STORAGE_KEY, '{not json')
    const p = usePlayerStore()
    expect(p.current).toBeNull()
    expect(p.queue).toEqual([])
  })
})
