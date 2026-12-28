import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import type { RandomFilter, Song } from '@/api/types'
import { useNotices } from '@/stores/notices'
import { STORAGE_KEY, usePlayerStore } from '@/stores/player'
import { song, titles } from '@/test/fixtures'
import { Playback, PRELOAD_BEFORE_END, RADIO_BATCH, RADIO_LOW_WATER, type AudioLike, type PlaybackApi } from './playback'

/** Enough of an <audio> element to drive Playback. */
class FakeAudio extends EventTarget implements AudioLike {
  preload = ''
  currentTime = 0
  duration = NaN
  /** How far it has downloaded, from the start. */
  bufferedTo = 0
  paused = true
  ended = false
  plays = 0
  /** Set to make the next play() fail, as browsers do. */
  playError: DOMException | null = null

  private source = ''
  get src() {
    return this.source
  }
  // a new source starts over, as in browsers
  set src(url: string) {
    this.source = url
    this.currentTime = 0
    this.duration = NaN
    this.bufferedTo = 0
    this.paused = true
  }
  get buffered() {
    return { length: this.bufferedTo > 0 ? 1 : 0, start: () => 0, end: () => this.bufferedTo }
  }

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
  randomFilters: RandomFilter[] = []
  randomSongs: () => Song[] = () => Array.from({ length: RADIO_BATCH }, (_, i) => song(`random ${i}`))

  async recordPlay(id: string) {
    this.played.push(id)
  }
  async random(_n: number, filter: RandomFilter) {
    this.randomCalls++
    this.randomFilters.push(filter)
    return { songs: this.randomSongs() }
  }
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0))

/** The element that plays first. */
let audio: FakeAudio
/** The one that preloads first. */
let spare: FakeAudio
let api: FakeApi
let playback: Playback
let store: ReturnType<typeof usePlayerStore>
let notices: ReturnType<typeof useNotices>

function startPlayback(setup?: () => void) {
  store = usePlayerStore()
  notices = useNotices()
  setup?.()
  playback = new Playback(store, audio, spare, api, notices)
  playback.start()
}

beforeEach(() => {
  localStorage.clear()
  setActivePinia(createPinia())
  audio = new FakeAudio()
  spare = new FakeAudio()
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
    expect(api.randomFilters.map((f) => f.rating)).toEqual([0])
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
    expect(api.randomFilters.map((f) => f.rating)).toEqual([0, 3])
    expect(store.queue.length + (store.current ? 1 : 0)).toBe(RADIO_BATCH)
  })

  it('says which settings left radio with no songs', async () => {
    api.randomSongs = () => []
    startPlayback(() => {
      store.radioRating = 0
      store.radioTag = 'ambient'
      store.radioNotPlayedDays = 30
    })
    await settle()
    expect(notices.notices.map((n) => n.message)).toEqual([
      'Radio found no unrated songs tagged "ambient" not played in the last 30 days to play.',
    ])
  })

  it('plays albums in order, fetching the next as one runs out', async () => {
    let n = 0
    api.randomSongs = () => {
      n++
      return [1, 2, 3, 4].map((t) => song(`album ${n} track ${t}`))
    }
    startPlayback(() => (store.radioAlbums = true))
    await settle()
    expect(api.randomFilters.map((f) => f.albums)).toEqual([true])
    const heard = [store.current?.song.title]
    for (let i = 0; i < 5; i++) {
      playback.next()
      await settle()
      heard.push(store.current?.song.title)
    }
    expect(heard).toEqual([
      'album 1 track 1',
      'album 1 track 2',
      'album 1 track 3',
      'album 1 track 4',
      'album 2 track 1',
      'album 2 track 2',
    ])
  })

  it('keeps fetching albums while they have only a song or two each', async () => {
    api.randomSongs = () => [song('only one')]
    startPlayback(() => {
      store.radioAlbums = true
      store.radioRating = 0
    })
    for (let i = 0; i < 10; i++) await settle()
    expect(store.queue).toHaveLength(RADIO_LOW_WATER)
  })

  it('says so when no album has songs that match', async () => {
    api.randomSongs = () => []
    startPlayback(() => {
      store.radioAlbums = true
      store.radioRating = 0
    })
    await settle()
    expect(notices.notices.map((n) => n.message)).toEqual([
      'Radio found no albums with unrated songs to play.',
    ])
  })

  it('starts radio from a tag right away, keeping the songs the listener queued', async () => {
    startPlayback(() => (store.radioRating = 'weighted'))
    await settle()
    store.enqueue([song('mine')])
    api.randomSongs = () => ['t1', 't2', 't3', 't4', 't5'].map((t) => song(t))
    await playback.startTagRadio('ambient')
    await settle()
    expect(api.randomFilters.at(-1)).toEqual({ albums: false, rating: 'weighted', tag: 'ambient', notPlayedDays: null })
    expect(store.radio).toBe(true)
    expect(store.radioTag).toBe('ambient')
    expect(store.current?.song.title).toBe('t1')
    expect(store.playing).toBe(true)
    // what radio had queued before is gone
    expect(titles(store.queue.map((q) => q.song))).toEqual(['t2', 't3', 't4', 't5', 'mine'])
  })

  it('changes nothing if a tag has no songs for radio', async () => {
    startPlayback(() => {
      store.radio = false
      store.playAll([song('a'), song('b')])
    })
    api.randomSongs = () => []
    await playback.startTagRadio('lost')
    expect(store.radio).toBe(false)
    expect(store.radioTag).toBeNull()
    expect(store.current?.song.title).toBe('a')
    expect(notices.notices.map((n) => n.message)).toEqual(['Radio found no songs tagged "lost" to play.'])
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

describe('preloading the next song', () => {
  /** Play a, with b and c queued, up to 10 seconds before its end. */
  async function nearEnd() {
    startPlayback(() => (store.radio = false))
    const songs = [song('a'), song('b'), song('c')] as const
    store.playAll([...songs])
    await settle()
    audio.setDuration(100)
    audio.tick(90)
    return songs
  }

  it('loads the next song near the end, without playing it', async () => {
    startPlayback(() => (store.radio = false))
    const [a, b] = [song('a'), song('b')]
    store.playAll([a, b])
    await settle()
    audio.setDuration(100)
    audio.tick(50)
    expect(spare.src).toBe('')
    audio.tick(100 - PRELOAD_BEFORE_END)
    expect(spare.src).toBe(b.audioUrl)
    expect(spare.plays).toBe(0)
    expect(audio.src).toBe(a.audioUrl)
  })

  it('loads it sooner if the current song has finished downloading', async () => {
    startPlayback(() => (store.radio = false))
    const b = song('b')
    store.playAll([song('a'), b])
    await settle()
    audio.setDuration(100)
    audio.bufferedTo = 100
    audio.tick(5)
    expect(spare.src).toBe(b.audioUrl)
  })

  it('swaps to the preloaded song when the current one ends, and back for the one after', async () => {
    const [, b, c] = await nearEnd()
    spare.setDuration(200)
    expect(store.duration).toBe(100) // still a's
    audio.finish()
    await settle()
    expect(store.current?.song.title).toBe('b')
    expect(store.playing).toBe(true)
    expect(store.duration).toBe(200)
    expect(spare.src).toBe(b.audioUrl)
    expect(spare.paused).toBe(false)
    expect(audio.src).toBe('')

    spare.tick(195)
    expect(audio.src).toBe(c.audioUrl)
    spare.finish()
    await settle()
    expect(store.current?.song.title).toBe('c')
    expect(audio.paused).toBe(false)
    expect(titles(store.history)).toEqual(['b', 'a'])
  })

  it('records plays of a swapped-in song', async () => {
    const [, b] = await nearEnd()
    spare.setDuration(10)
    audio.finish()
    await settle()
    for (let t = 0; t <= 10; t += 0.25) spare.tick(t)
    expect(api.played).toEqual([b.id])
  })

  it('uses the preload when skipping to the next song', async () => {
    const [, b] = await nearEnd()
    playback.next()
    await settle()
    expect(spare.src).toBe(b.audioUrl)
    expect(spare.paused).toBe(false)
    expect(audio.src).toBe('')
    expect(audio.paused).toBe(true)
    expect(store.playing).toBe(true)
  })

  it('ignores late events from the element swapped out', async () => {
    await nearEnd()
    playback.next()
    await settle()
    for (const type of ['pause', 'timeupdate', 'ended', 'error']) audio.dispatchEvent(new Event(type))
    await settle()
    expect(store.current?.song.title).toBe('b')
    expect(store.playing).toBe(true)
    expect(notices.notices).toEqual([])
  })

  it('pauses and resumes near the end without starting the next song', async () => {
    const [a, b] = await nearEnd()
    playback.toggle()
    await settle()
    expect(audio.paused).toBe(true)
    expect(spare.plays).toBe(0)
    playback.toggle()
    await settle()
    expect(audio.src).toBe(a.audioUrl)
    expect(audio.paused).toBe(false)
    expect(spare.plays).toBe(0)
    expect(spare.src).toBe(b.audioUrl)
  })

  it('stays paused when skipping to a preloaded song while paused', async () => {
    await nearEnd()
    playback.toggle()
    await settle()
    playback.next()
    await settle()
    expect(spare.plays).toBe(0)
    playback.toggle()
    await settle()
    expect(spare.paused).toBe(false)
  })

  it('loads the new next song if the queue changes', async () => {
    const [, , c] = await nearEnd()
    const x = song('x')
    store.playNext([x])
    await settle()
    expect(spare.src).toBe(x.audioUrl)
    store.clearQueue()
    await settle()
    expect(spare.src).toBe('')
    store.enqueue([c])
    await settle()
    audio.finish()
    await settle()
    expect(store.current?.song.title).toBe('c')
    expect(spare.src).toBe(c.audioUrl)
    expect(spare.paused).toBe(false)
  })

  it('drops the preload when a different song is played', async () => {
    await nearEnd()
    const x = song('x')
    store.jumpTo(store.queue[1]!.key)
    store.playNow(x)
    await settle()
    expect(audio.src).toBe(x.audioUrl)
    expect(audio.paused).toBe(false)
    expect(spare.plays).toBe(0)
  })

  it('preloads past a song with no file', async () => {
    startPlayback(() => (store.radio = false))
    const c = song('c')
    store.playAll([song('a'), song('b', { audioUrl: '' }), c])
    await settle()
    audio.setDuration(100)
    audio.tick(90)
    expect(spare.src).toBe(c.audioUrl)
    audio.finish()
    await settle()
    expect(store.current?.song.title).toBe('c')
    expect(spare.paused).toBe(false)
  })

  it('gives a failed preload a normal load on its turn', async () => {
    const [a, b] = await nearEnd()
    spare.dispatchEvent(new Event('error'))
    audio.tick(91)
    expect(store.current?.song.id).toBe(a.id)
    expect(notices.notices).toEqual([])
    audio.finish()
    await settle()
    expect(store.current?.song.title).toBe('b')
    expect(audio.src).toBe(b.audioUrl)
    expect(audio.paused).toBe(false)
  })

  it('goes back to the first element for good if the browser blocks the other', async () => {
    const [, b, c] = await nearEnd()
    spare.playError = new DOMException('needs a click', 'NotAllowedError')
    audio.finish()
    await settle()
    expect(store.playing).toBe(true)
    expect(audio.src).toBe(b.audioUrl)
    expect(audio.paused).toBe(false)
    audio.setDuration(100)
    audio.tick(90)
    expect(spare.src).toBe('')
    audio.finish()
    await settle()
    expect(audio.src).toBe(c.audioUrl)
    expect(audio.paused).toBe(false)
  })

  it('tries radio once more near the end if it could not fill the queue', async () => {
    api.randomSongs = () => {
      throw new Error('offline')
    }
    startPlayback()
    store.playNow(song('a'))
    await settle()
    await settle()
    const before = api.randomCalls
    audio.setDuration(100)
    audio.tick(90)
    await settle()
    audio.tick(91)
    await settle()
    expect(api.randomCalls).toBe(before + 1)

    playback.next()
    api.randomSongs = () => [song('r1'), song('r2'), song('r3'), song('r4')]
    store.playNow(song('b'))
    await settle()
    await settle()
    audio.setDuration(100)
    audio.tick(90)
    await settle()
    expect(spare.src).toBe(store.queue[0]?.song.audioUrl)
  })
})
