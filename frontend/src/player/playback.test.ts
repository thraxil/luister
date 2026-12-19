import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import type { Song } from '@/api/types'
import { useNotices } from '@/stores/notices'
import { STORAGE_KEY, usePlayerStore } from '@/stores/player'
import { song, titles } from '@/test/fixtures'
import { Playback, RADIO_BATCH, type AudioLike, type PlaybackApi } from './playback'

/** Enough of an <audio> element to drive Playback. */
class FakeAudio extends EventTarget implements AudioLike {
  src = ''
  currentTime = 0
  duration = NaN
  paused = true
  ended = false
  plays = 0
  /** Set to make the next play() fail, as browsers do. */
  playError: DOMException | null = null

  async play() {
    this.plays++
    if (this.playError) throw this.playError
    this.paused = false
    this.dispatchEvent(new Event('play'))
  }
  pause() {
    if (this.paused) return
    this.paused = true
    this.dispatchEvent(new Event('pause'))
  }
  load() {}
  removeAttribute(name: string) {
    if (name === 'src') this.src = ''
  }

  setDuration(d: number) {
    this.duration = d
    this.dispatchEvent(new Event('durationchange'))
  }
  tick(time: number) {
    this.currentTime = time
    this.dispatchEvent(new Event('timeupdate'))
  }
  finish() {
    this.ended = true
    this.pause()
    this.dispatchEvent(new Event('ended'))
    this.ended = false
  }
}

class FakeApi implements PlaybackApi {
  played: string[] = []
  randomCalls = 0
  randomRatings: (number | null)[] = []
  randomSongs: () => Song[] = () => Array.from({ length: RADIO_BATCH }, (_, i) => song(`random ${i}`))

  async recordPlay(id: string) {
    this.played.push(id)
  }
  async random(_n: number, rating: number | null) {
    this.randomCalls++
    this.randomRatings.push(rating)
    return { songs: this.randomSongs() }
  }
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0))

let audio: FakeAudio
let api: FakeApi
let playback: Playback
let store: ReturnType<typeof usePlayerStore>
let notices: ReturnType<typeof useNotices>

function startPlayback(setup?: () => void) {
  store = usePlayerStore()
  notices = useNotices()
  setup?.()
  playback = new Playback(store, audio, api, notices)
  playback.start()
}

beforeEach(() => {
  localStorage.clear()
  setActivePinia(createPinia())
  audio = new FakeAudio()
  api = new FakeApi()
  vi.spyOn(console, 'error').mockImplementation(() => {})
})

afterEach(() => {
  playback.stop()
  vi.restoreAllMocks()
})

describe('Playback', () => {
  it('plays a song when asked', async () => {
    startPlayback(() => (store.radio = false))
    const s = song('Foil')
    store.playNow(s)
    await settle()
    expect(audio.src).toBe(s.audioUrl)
    expect(audio.paused).toBe(false)
  })

  it('pauses and resumes', async () => {
    startPlayback(() => (store.radio = false))
    store.playNow(song('Foil'))
    await settle()
    playback.toggle()
    await settle()
    expect(audio.paused).toBe(true)
    playback.toggle()
    await settle()
    expect(audio.paused).toBe(false)
  })

  it('follows play and pause from outside the app (media keys, OS controls)', async () => {
    startPlayback(() => (store.radio = false))
    store.playNow(song('Foil'))
    await settle()
    audio.pause()
    expect(store.playing).toBe(false)
  })

  it('moves on to the next song when one ends', async () => {
    startPlayback(() => (store.radio = false))
    const [a, b] = [song('a'), song('b')]
    store.playAll([a, b])
    await settle()
    audio.finish()
    await settle()
    expect(store.current?.song.title).toBe('b')
    expect(audio.src).toBe(b.audioUrl)
    expect(audio.paused).toBe(false)
    expect(titles(store.history)).toEqual(['a'])
  })

  it('stops after the last song with radio off', async () => {
    startPlayback(() => (store.radio = false))
    store.playNow(song('a'))
    await settle()
    audio.finish()
    await settle()
    expect(store.current).toBeNull()
    expect(store.playing).toBe(false)
    expect(audio.src).toBe('')
  })

  it('restores a song after a reload without playing it, at the saved position', async () => {
    const s = song('Foil')
    localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({ current: { key: 'k', song: s }, queue: [], history: [], radio: false, position: 30 }),
    )
    startPlayback()
    await settle()
    expect(audio.src).toBe(s.audioUrl)
    expect(audio.currentTime).toBe(30)
    expect(audio.plays).toBe(0)
  })

  it('records a play once, after half the song is listened to', async () => {
    startPlayback(() => (store.radio = false))
    const s = song('Foil')
    store.playNow(s)
    await settle()
    audio.setDuration(10)
    for (let t = 0; t <= 10; t += 0.25) audio.tick(t)
    expect(api.played).toEqual([s.id])
    expect(store.position).toBe(10)
  })

  it("doesn't record a play for a song skipped early", async () => {
    startPlayback(() => (store.radio = false))
    store.playAll([song('a'), song('b')])
    await settle()
    audio.setDuration(100)
    for (let t = 0; t <= 10; t += 0.25) audio.tick(t)
    playback.next()
    await settle()
    expect(api.played).toEqual([])
  })

  it('fills the queue with random songs in radio mode', async () => {
    startPlayback()
    await settle()
    expect(api.randomCalls).toBe(1)
    // the first random song is loaded, paused; the rest are queued
    expect(store.current?.song.title).toBe('random 0')
    expect(store.queue).toHaveLength(RADIO_BATCH - 1)
    expect(audio.plays).toBe(0)
  })

  it('tops the queue up as it runs low', async () => {
    startPlayback()
    await settle()
    store.playing = true
    audio.finish()
    await settle()
    expect(api.randomCalls).toBe(1) // 3 left
    audio.finish()
    await settle()
    expect(api.randomCalls).toBe(2) // 2 left: refilled
    expect(store.queue.length).toBeGreaterThanOrEqual(RADIO_BATCH)
  })

  it('asks radio for songs with the chosen rating', async () => {
    startPlayback(() => (store.radioRating = 0))
    await settle()
    expect(api.randomRatings).toEqual([0])
  })

  it('says so when no songs have the chosen rating', async () => {
    api.randomSongs = () => []
    startPlayback(() => (store.radioRating = 5))
    await settle()
    expect(store.current).toBeNull()
    expect(notices.notices.map((n) => n.message)).toEqual(['Radio found no 5-star songs to play.'])
  })

  it('drops songs fetched for a rating that has since changed', async () => {
    startPlayback(() => (store.radioRating = 0))
    store.radioRating = 3 // before the first fetch comes back
    await settle()
    await settle()
    expect(api.randomRatings).toEqual([0, 3])
    expect(store.queue.length + (store.current ? 1 : 0)).toBe(RADIO_BATCH)
  })

  it("doesn't fetch random songs with radio off", async () => {
    startPlayback(() => (store.radio = false))
    await settle()
    expect(api.randomCalls).toBe(0)
  })

  it('stays paused, quietly, when the browser blocks autoplay', async () => {
    startPlayback(() => (store.radio = false))
    audio.playError = new DOMException('needs a click', 'NotAllowedError')
    store.playNow(song('a'))
    await settle()
    expect(store.playing).toBe(false)
    expect(notices.notices).toEqual([])
  })

  it('skips a song with no file, saying so', async () => {
    startPlayback(() => (store.radio = false))
    const b = song('b')
    store.playAll([song('a', { audioUrl: '' }), b])
    await settle()
    expect(store.current?.song.title).toBe('b')
    expect(audio.src).toBe(b.audioUrl)
    expect(notices.notices.map((n) => n.message)).toEqual(['"a" has no file to play'])
  })

  it('skips a song that fails to load', async () => {
    startPlayback(() => (store.radio = false))
    store.playAll([song('a'), song('b')])
    await settle()
    audio.dispatchEvent(new Event('error'))
    await settle()
    expect(store.current?.song.title).toBe('b')
    expect(notices.notices.map((n) => n.message)).toEqual([`Couldn't play "a"`])
  })

  it('previous restarts the song once it is a few seconds in, otherwise goes back', async () => {
    startPlayback(() => (store.radio = false))
    store.playAll([song('a'), song('b')])
    await settle()
    playback.next()
    await settle()
    audio.tick(10)
    playback.previous()
    expect(store.current?.song.title).toBe('b')
    expect(audio.currentTime).toBe(0)
    playback.previous()
    await settle()
    expect(store.current?.song.title).toBe('a')
  })

  it('toggles with the space bar, but not while typing', async () => {
    startPlayback(() => (store.radio = false))
    store.enqueue([song('a')])
    await settle()
    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', bubbles: true }))
    expect(store.playing).toBe(true)

    const input = document.createElement('input')
    document.body.append(input)
    input.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', bubbles: true }))
    expect(store.playing).toBe(true)
    input.remove()
  })
})
