import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import type { RandomFilter, Song } from '@/api/types'
import { useNotices } from '@/stores/notices'
import { STORAGE_KEY, usePlayerStore } from '@/stores/player'
import { song, titles } from '@/test/fixtures'
import {
  Playback,
  PRELOAD_BEFORE_END,
  RADIO_BATCH,
  RADIO_LOW_WATER,
  type AudioLike,
  type PlaybackApi,
} from './playback'

/** Enough of an <audio> element to drive Playback. */
class FakeAudio extends EventTarget implements AudioLike {
  src = ''
  preload: '' | 'none' | 'metadata' | 'auto' = ''
  currentTime = 0
  duration = NaN
  paused = true
  ended = false
  bufferedEnd = 0
  plays = 0
  loads = 0
  /** Set to make the next play() fail, as browsers do. */
  playError: DOMException | null = null

  get buffered() {
    const end = this.bufferedEnd
    return {
      length: end > 0 ? 1 : 0,
      end: () => end,
    }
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
  load() {
    this.loads++
  }
  removeAttribute(name: string) {
    if (name === 'src') {
      this.src = ''
      this.bufferedEnd = 0
      this.duration = NaN
      this.currentTime = 0
    }
  }

  setDuration(d: number) {
    this.duration = d
    this.dispatchEvent(new Event('durationchange'))
  }
  setBuffered(end: number) {
    this.bufferedEnd = end
    this.dispatchEvent(new Event('progress'))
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
  randomError: Error | null = null

  async recordPlay(id: string) {
    this.played.push(id)
  }
  async random(_n: number, filter: RandomFilter) {
    this.randomCalls++
    this.randomFilters.push(filter)
    if (this.randomError) throw this.randomError
    return { songs: this.randomSongs() }
  }
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0))

let audio: FakeAudio
let standby: FakeAudio
let api: FakeApi
let playback: Playback
let store: ReturnType<typeof usePlayerStore>
let notices: ReturnType<typeof useNotices>

function startPlayback(setup?: () => void) {
  store = usePlayerStore()
  notices = useNotices()
  setup?.()
  playback = new Playback(store, [audio, standby], api, notices)
  playback.start()
}

beforeEach(() => {
  localStorage.clear()
  setActivePinia(createPinia())
  audio = new FakeAudio()
  standby = new FakeAudio()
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

  it('preloads the next song near the end and swaps elements when it finishes', async () => {
    startPlayback(() => (store.radio = false))
    const [a, b, c] = [song('a'), song('b'), song('c')]
    store.playAll([a, b, c])
    await settle()

    audio.setDuration(100)
    audio.tick(100 - PRELOAD_BEFORE_END - 1)
    expect(standby.src).toBe('')

    audio.tick(100 - PRELOAD_BEFORE_END)
    expect(standby.preload).toBe('auto')
    expect(standby.src).toBe(b.audioUrl)
    expect(standby.paused).toBe(true)
    expect(standby.loads).toBe(1)

    // metadata arriving on standby does not overwrite the playing song's duration
    standby.setDuration(180)
    expect(store.duration).toBe(100)

    // additional ticks do not restart the preload
    audio.tick(100 - PRELOAD_BEFORE_END + 5)
    expect(standby.loads).toBe(1)

    // when a ends, standby takes over without reloading src, and audio is cleared
    audio.finish()
    await settle()
    expect(store.current?.song.title).toBe('b')
    expect(store.duration).toBe(180)
    expect(standby.src).toBe(b.audioUrl)
    expect(standby.paused).toBe(false)
    expect(standby.loads).toBe(1)
    expect(audio.src).toBe('')
    expect(audio.paused).toBe(true)

    // the elements ping-pong for the next transition
    standby.tick(180 - PRELOAD_BEFORE_END)
    expect(audio.preload).toBe('auto')
    expect(audio.src).toBe(c.audioUrl)
    expect(audio.paused).toBe(true)

    standby.finish()
    await settle()
    expect(store.current?.song.title).toBe('c')
    expect(audio.src).toBe(c.audioUrl)
    expect(audio.paused).toBe(false)
    expect(standby.src).toBe('')
  })

  it('preloads early once the current song finishes buffering', async () => {
    startPlayback(() => (store.radio = false))
    const [a, b] = [song('a'), song('b')]
    store.playAll([a, b])
    await settle()

    audio.setDuration(200)
    audio.tick(5)
    audio.setBuffered(100)
    expect(standby.src).toBe('')

    audio.setBuffered(200)
    expect(standby.preload).toBe('auto')
    expect(standby.src).toBe(b.audioUrl)
    expect(standby.paused).toBe(true)
  })

  it('keeps listen tracking and controls on the swapped element', async () => {
    const handlers = new Map<MediaSessionAction, MediaSessionActionHandler>()
    const mediaSession = {
      metadata: null as MediaMetadata | null,
      setActionHandler(action: MediaSessionAction, handler: MediaSessionActionHandler | null) {
        if (handler) handlers.set(action, handler)
      },
    }
    vi.stubGlobal('navigator', { mediaSession })
    vi.stubGlobal(
      'MediaMetadata',
      class {
        constructor(public init: MediaMetadataInit) {}
      },
    )

    try {
      startPlayback(() => (store.radio = false))
      const [a, b] = [song('a'), song('b')]
      store.playAll([a, b])
      await settle()

      audio.setDuration(10)
      audio.setBuffered(10)
      standby.setDuration(10)
      audio.finish()
      await settle()

      // listen tracker records the play for b on the swapped element
      for (let t = 0; t <= 10; t += 0.25) standby.tick(t)
      expect(api.played).toEqual([b.id])

      // events on the now-idle original element are ignored
      audio.dispatchEvent(new Event('pause'))
      expect(store.playing).toBe(true)

      // media session metadata and actions control the swapped element
      expect((mediaSession.metadata as unknown as { init: MediaMetadataInit })?.init.title).toBe('b')
      handlers.get('pause')?.({ action: 'pause' })
      await settle()
      expect(standby.paused).toBe(true)
      handlers.get('play')?.({ action: 'play' })
      await settle()
      expect(standby.paused).toBe(false)
      handlers.get('seekto')?.({ action: 'seekto', seekTime: 4 })
      expect(standby.currentTime).toBe(4)
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('swaps to the preloaded song when skipping ahead', async () => {
    startPlayback(() => (store.radio = false))
    const [a, b] = [song('a'), song('b')]
    store.playAll([a, b])
    await settle()

    audio.setDuration(100)
    audio.tick(90)
    expect(standby.src).toBe(b.audioUrl)
    const loadsBeforeSkip = standby.loads

    // skipping pauses and clears the active element without pausing playback
    playback.next()
    await settle()
    expect(store.current?.song.title).toBe('b')
    expect(store.playing).toBe(true)
    expect(standby.src).toBe(b.audioUrl)
    expect(standby.paused).toBe(false)
    expect(standby.loads).toBe(loadsBeforeSkip)
    expect(audio.paused).toBe(true)
    expect(audio.src).toBe('')
  })

  it('discards a preloaded song when jumping to another song', async () => {
    startPlayback(() => (store.radio = false))
    const [a, b, c] = [song('a'), song('b'), song('c')]
    store.playAll([a, b])
    await settle()

    audio.setDuration(100)
    audio.tick(90)
    expect(standby.src).toBe(b.audioUrl)

    store.playNow(c)
    await settle()
    expect(audio.src).toBe(c.audioUrl)
    expect(audio.paused).toBe(false)
    expect(standby.src).toBe('')
  })

  it('handles pausing near the end without starting standby or losing the preload', async () => {
    startPlayback(() => (store.radio = false))
    const [a, b] = [song('a'), song('b')]
    store.playAll([a, b])
    await settle()

    audio.setDuration(100)
    audio.tick(90)
    expect(standby.src).toBe(b.audioUrl)

    // pausing near the end leaves the preload ready and paused
    playback.toggle()
    await settle()
    expect(audio.paused).toBe(true)
    expect(standby.paused).toBe(true)
    expect(standby.src).toBe(b.audioUrl)

    // resuming and finishing still swaps cleanly
    playback.toggle()
    await settle()
    expect(audio.paused).toBe(false)
    audio.finish()
    await settle()
    expect(store.current?.song.title).toBe('b')
    expect(standby.src).toBe(b.audioUrl)
    expect(standby.paused).toBe(false)
  })

  it("doesn't start preloading while paused, but preloads once resumed near the end", async () => {
    startPlayback(() => (store.radio = false))
    const [a, b] = [song('a'), song('b')]
    store.enqueue([a, b])
    await settle()

    audio.setDuration(100)
    playback.seek(95)
    expect(store.playing).toBe(false)
    expect(standby.src).toBe('')

    playback.toggle()
    await settle()
    expect(standby.src).toBe(b.audioUrl)
  })

  it('updates or clears the preload if the queue changes after preloading starts', async () => {
    startPlayback(() => (store.radio = false))
    const [a, b, c, d] = [song('a'), song('b'), song('c'), song('d')]
    store.playAll([a, b, c])
    await settle()

    audio.setDuration(100)
    audio.tick(90)
    expect(standby.src).toBe(b.audioUrl)

    // removing the preloaded song switches preload to the new next song
    store.remove(store.queue[0]!.key)
    await settle()
    expect(standby.src).toBe(c.audioUrl)

    // inserting a song at the front replaces the preload again
    store.playNext([d])
    await settle()
    expect(standby.src).toBe(d.audioUrl)

    // clearing the queue cancels the preload
    store.clearQueue()
    await settle()
    expect(standby.src).toBe('')

    // ending now stops cleanly without playing any cancelled song
    audio.finish()
    await settle()
    expect(store.current).toBeNull()
    expect(store.playing).toBe(false)
  })

  it('tops up an empty queue in radio mode before the song ends so the next song can preload', async () => {
    api.randomError = new Error('temporary failure')
    startPlayback()
    await settle()
    const a = song('a')
    store.playNow(a)
    await settle()
    expect(store.queue).toHaveLength(0)

    // API recovers before the song ends; reaching the preload window refills and preloads
    const radioSong = song('radio next')
    api.randomError = null
    api.randomSongs = () => [radioSong, song('r2'), song('r3')]

    audio.setDuration(100)
    audio.tick(100 - PRELOAD_BEFORE_END)
    await settle()
    await settle()

    expect(store.queue[0]?.song.title).toBe('radio next')
    expect(standby.src).toBe(radioSong.audioUrl)

    audio.finish()
    await settle()
    expect(store.current?.song.title).toBe('radio next')
    expect(standby.paused).toBe(false)
    expect(audio.src).toBe('')
  })

  it('ignores a preload error until the song is due, then falls back to loading it normally', async () => {
    startPlayback(() => (store.radio = false))
    const [a, b] = [song('a'), song('b')]
    store.playAll([a, b])
    await settle()

    audio.setDuration(100)
    audio.tick(90)
    expect(standby.src).toBe(b.audioUrl)
    const loadsAfterPreload = standby.loads

    // preload fails silently while a keeps playing
    standby.dispatchEvent(new Event('error'))
    expect(store.current?.song.title).toBe('a')
    expect(store.playing).toBe(true)
    expect(notices.notices).toEqual([])
    expect(standby.src).toBe('')

    // further ticks do not retry the failed preload in a loop
    audio.tick(92)
    audio.tick(95)
    expect(standby.src).toBe('')
    expect(standby.loads).toBe(loadsAfterPreload + 1)

    // when a finishes, b is loaded fresh onto the active element
    audio.finish()
    await settle()
    expect(store.current?.song.title).toBe('b')
    expect(audio.src).toBe(b.audioUrl)
    expect(audio.paused).toBe(false)
  })
})
