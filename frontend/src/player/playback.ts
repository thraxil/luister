import { effectScope, inject, watch, type InjectionKey } from 'vue'
import type { Id, RandomFilter, Song } from '@/api/types'
import type { QueueItem, usePlayerStore } from '@/stores/player'
import type { useNotices } from '@/stores/notices'
import { ListenTracker } from './listen'

/** The parts of HTMLAudioElement playback uses. */
export interface AudioLike extends EventTarget {
  src: string
  preload: '' | 'none' | 'metadata' | 'auto'
  currentTime: number
  readonly duration: number
  readonly paused: boolean
  readonly ended: boolean
  readonly buffered: Pick<TimeRanges, 'length' | 'end'>
  play(): Promise<void>
  pause(): void
  load(): void
  removeAttribute(name: string): void
}

export interface PlaybackApi {
  recordPlay(id: Id): Promise<void>
  random(n: number, filter: RandomFilter): Promise<{ songs: Song[] }>
}

/** The songs radio picks from, in words: "unrated songs tagged ambient". */
export function radioSongsLabel({ albums, rating, tag, notPlayedDays }: RandomFilter): string {
  let label = 'songs'
  if (typeof rating === 'number') label = (rating === 0 ? 'unrated ' : `${rating}-star `) + label
  if (tag !== null) label += ` tagged "${tag}"`
  if (notPlayedDays !== null) {
    label += ` not played in the last ${notPlayedDays === 1 ? 'day' : `${notPlayedDays} days`}`
  }
  if (albums) label = `albums with ${label}`
  return label
}

/** Radio mode tops the queue up when it gets shorter than this. */
export const RADIO_LOW_WATER = 3
export const RADIO_BATCH = 5
/** "Previous" restarts the song instead if it's this many seconds in. */
export const RESTART_AFTER = 3
/** Start preloading the next song when this many seconds remain. */
export const PRELOAD_BEFORE_END = 15
const SAVE_POSITION_EVERY_MS = 5000

type PlayerStore = ReturnType<typeof usePlayerStore>
type Notices = ReturnType<typeof useNotices>

/**
 * Drives two audio elements from the player store: one plays the current song
 * while the other preloads the next queued song, swapping when a song ends.
 * Also records plays, keeps the queue topped up in radio mode, and wires up
 * media keys and keyboard shortcuts. Created once for the whole app, so
 * playback carries on across pages.
 */
export class Playback {
  private active: AudioLike
  private standby: AudioLike
  private tracker = new ListenTracker()
  private scope = effectScope(true)
  private cleanups: (() => void)[] = []
  private refilling = false
  private loadedKey: string | null = null
  private preloaded: { key: string; url: string; failed: boolean } | null = null
  private preloadRefillKey: string | null = null
  private radioExhaustedFilter: RandomFilter | null = null

  constructor(
    private store: PlayerStore,
    [active, standby]: [AudioLike, AudioLike],
    private api: PlaybackApi,
    private notices: Notices,
  ) {
    this.active = active
    this.standby = standby
  }

  start() {
    const { store } = this
    this.scope.run(() => {
      watch(() => store.current?.key, () => this.load(store.current), { immediate: true })
      watch(
        () => store.playing,
        (playing) => {
          if (playing && this.active.paused && store.current) this.play()
          if (!playing && !this.active.paused) this.active.pause()
          if (playing) this.maybePreload()
        },
      )
      watch(
        () => [store.queue[0]?.key, store.queue[0]?.song.audioUrl] as const,
        () => this.onUpNextChange(),
      )
      watch(
        () => [store.radio, store.radioFilter, store.queue.length, store.current?.key] as const,
        () => this.refill(),
        { immediate: true },
      )
      watch(() => store.current?.song, (song) => this.updateMediaMetadata(song), { immediate: true })
    })

    for (const el of [this.active, this.standby]) {
      this.on(el, 'ended', () => {
        if (el === this.active) store.next()
      })
      this.on(el, 'play', () => {
        if (el === this.active) store.playing = true
      })
      this.on(el, 'pause', () => {
        if (el !== this.active) return
        // a song ending also fires pause; playing carries on to the next one
        if (!el.ended) store.playing = false
        store.persist()
      })
      this.on(el, 'timeupdate', () => {
        if (el === this.active) this.onTimeUpdate()
      })
      this.on(el, 'progress', () => {
        if (el === this.active) this.maybePreload()
      })
      this.on(el, 'seeking', () => {
        if (el === this.active) this.tracker.seeked(el.currentTime)
      })
      this.on(el, 'durationchange', () => {
        if (el === this.active) {
          store.duration = Number.isFinite(el.duration) ? el.duration : 0
          this.maybePreload()
        }
      })
      this.on(el, 'error', () => {
        if (el === this.active) this.onError()
        else if (el === this.standby) this.onPreloadError()
      })
    }

    const timer = setInterval(() => {
      if (store.playing) store.persist()
    }, SAVE_POSITION_EVERY_MS)
    this.cleanups.push(() => clearInterval(timer))
    if (typeof window !== 'undefined') {
      this.on(window, 'pagehide', () => store.persist())
      this.on(document, 'keydown', (e) => this.onKey(e as KeyboardEvent))
    }
    this.setUpMediaSession()
  }

  stop() {
    this.scope.stop()
    this.cleanups.forEach((fn) => fn())
    this.cleanups = []
  }

  toggle() {
    if (this.store.current) this.store.playing = !this.store.playing
  }

  next() {
    this.store.next()
  }

  previous() {
    if (this.active.currentTime > RESTART_AFTER || !this.store.previous()) {
      this.seek(0)
    }
  }

  seek(time: number) {
    this.active.currentTime = time
    this.store.position = time
    this.tracker.seeked(time)
    this.maybePreload()
  }

  /** Play random songs with a tag now, and keep radio to that tag. */
  async startTagRadio(tag: string) {
    const filter = { ...this.store.radioFilter, tag }
    try {
      const { songs } = await this.api.random(RADIO_BATCH, filter)
      if (songs.length) this.store.startTagRadio(tag, songs)
      else this.notices.info(`Radio found no ${radioSongsLabel(filter)} to play.`)
    } catch (err) {
      this.notices.error('Could not fetch random songs', err)
    }
  }

  private on(target: EventTarget, type: string, fn: (e: Event) => void) {
    target.addEventListener(type, fn)
    this.cleanups.push(() => target.removeEventListener(type, fn))
  }

  private load(item: QueueItem | null) {
    const { store } = this
    this.loadedKey = item?.key ?? null
    this.preloadRefillKey = null
    if (!item) {
      this.clearStandby()
      this.active.pause()
      this.active.removeAttribute('src')
      this.active.load()
      return
    }
    if (!item.song.audioUrl) {
      this.clearStandby()
      this.notices.error(`"${item.song.title}" has no file to play`)
      store.next()
      return
    }
    // a song restored after a reload resumes where it was
    const startAt = store.position
    if (
      this.preloaded &&
      !this.preloaded.failed &&
      this.preloaded.key === item.key &&
      this.preloaded.url === item.song.audioUrl
    ) {
      const prev = this.active
      this.active = this.standby
      this.standby = prev
      this.clearStandby()
      store.duration = Number.isFinite(this.active.duration) ? this.active.duration : 0
      if (startAt > 0 || this.active.currentTime !== 0) this.active.currentTime = startAt
    } else {
      this.clearStandby()
      this.active.src = item.song.audioUrl
      if (startAt > 0) this.active.currentTime = startAt
    }
    this.tracker.reset(startAt)
    if (store.playing) this.play()
  }

  private play() {
    const el = this.active
    el.play().catch((err: unknown) => {
      if (el !== this.active) return
      // AbortError: the source changed before playback started
      if (err instanceof DOMException && err.name === 'AbortError') return
      this.store.playing = false
      // NotAllowedError: the browser wants a click before playing audio
      if (!(err instanceof DOMException && err.name === 'NotAllowedError')) {
        this.notices.error('Playback failed', err)
      }
    })
  }

  private shouldPreload(): boolean {
    const { active, store } = this
    if (!store.playing || !store.current || this.loadedKey !== store.current.key || active.ended) return false
    const { duration } = active
    if (!Number.isFinite(duration) || duration <= 0) return false
    if (duration - active.currentTime <= PRELOAD_BEFORE_END) return true
    const { buffered } = active
    if (buffered.length > 0) {
      const bufferedEnd = buffered.end(buffered.length - 1)
      if (bufferedEnd >= Math.max(duration - 0.5, duration * 0.99)) return true
    }
    return false
  }

  private maybePreload() {
    if (!this.shouldPreload()) return
    const next = this.store.queue[0]
    if (!next) {
      this.refillForPreload()
      return
    }
    if (!next.song.audioUrl) return
    if (this.preloaded?.key === next.key && this.preloaded.url === next.song.audioUrl) return
    this.preloaded = { key: next.key, url: next.song.audioUrl, failed: false }
    this.standby.preload = 'auto'
    this.standby.src = next.song.audioUrl
    this.standby.load()
  }

  private onUpNextChange() {
    if (this.preloaded && this.preloaded.key === this.store.current?.key) return
    const next = this.store.queue[0]
    if (
      this.preloaded &&
      (this.preloaded.key !== next?.key || this.preloaded.url !== next?.song.audioUrl)
    ) {
      this.clearStandby()
    }
    this.maybePreload()
  }

  private clearStandby() {
    this.preloaded = null
    if (!this.standby.src && this.standby.paused) return
    this.standby.pause()
    this.standby.removeAttribute('src')
    this.standby.load()
  }

  private onPreloadError() {
    if (!this.preloaded || this.preloaded.failed) return
    this.preloaded.failed = true
    this.standby.pause()
    this.standby.removeAttribute('src')
    this.standby.load()
  }

  private refillForPreload() {
    const { store } = this
    const key = store.current?.key ?? null
    if (!store.radio || !key || this.preloadRefillKey === key) return
    if (this.radioExhaustedFilter === store.radioFilter) return
    this.preloadRefillKey = key
    void this.refill()
  }

  private onTimeUpdate() {
    const { active, store } = this
    store.position = active.currentTime
    const song = store.current?.song
    if (song && this.tracker.update(active.currentTime, active.duration)) {
      this.api.recordPlay(song.id).catch((err) => console.error('recording play failed', err))
    }
    this.maybePreload()
  }

  private onError() {
    const song = this.store.current?.song
    if (!song) return
    this.notices.error(`Couldn't play "${song.title}"`)
    if (this.store.playing) this.store.next()
  }

  private async refill() {
    const { store } = this
    if (!store.radio || this.refilling || store.queue.length >= RADIO_LOW_WATER) return
    this.refilling = true
    const filter = store.radioFilter
    try {
      const { songs } = await this.api.random(RADIO_BATCH, filter)
      // radio may have been switched off, or its settings changed, while waiting
      if (store.radio && store.radioFilter === filter) {
        if (songs.length) {
          this.radioExhaustedFilter = null
          store.enqueueRadio(songs)
        } else {
          this.radioExhaustedFilter = filter
          if (Object.values(filter).some((v) => v !== null && v !== false)) {
            this.notices.info(`Radio found no ${radioSongsLabel(filter)} to play.`)
          }
        }
      }
    } catch (err) {
      this.notices.error('Could not fetch random songs', err)
    } finally {
      this.refilling = false
    }
    // a settings change while this fetch ran couldn't start its own
    if (store.radioFilter !== filter) void this.refill()
  }

  private onKey(e: KeyboardEvent) {
    if (e.altKey || e.ctrlKey || e.metaKey) return
    const target = e.target as HTMLElement | null
    if (target?.closest('input, textarea, select, [contenteditable]')) return
    if (e.key === ' ' && !target?.closest('button, a')) {
      e.preventDefault()
      this.toggle()
    } else if (e.key === 'n') {
      this.next()
    } else if (e.key === 'p') {
      this.previous()
    }
  }

  private setUpMediaSession() {
    if (typeof navigator === 'undefined' || !('mediaSession' in navigator)) return
    const ms = navigator.mediaSession
    const handlers: [MediaSessionAction, MediaSessionActionHandler][] = [
      ['play', () => (this.store.playing = true)],
      ['pause', () => (this.store.playing = false)],
      ['nexttrack', () => this.next()],
      ['previoustrack', () => this.previous()],
      ['seekto', (d) => d.seekTime !== undefined && this.seek(d.seekTime)],
    ]
    for (const [action, handler] of handlers) {
      try {
        ms.setActionHandler(action, handler)
      } catch {
        // action not supported by this browser
      }
    }
  }

  private updateMediaMetadata(song: Song | undefined) {
    if (typeof navigator === 'undefined' || !('mediaSession' in navigator)) return
    if (typeof MediaMetadata === 'undefined') return
    navigator.mediaSession.metadata = song
      ? new MediaMetadata({
          title: song.title,
          artist: song.artist.name,
          album: song.album.name,
          artwork: song.coverUrl ? [{ src: song.coverUrl }] : [],
        })
      : null
  }
}

export const playbackKey: InjectionKey<Playback> = Symbol('playback')

export function usePlayback(): Playback {
  const playback = inject(playbackKey)
  if (!playback) throw new Error('usePlayback() called without a Playback provided')
  return playback
}
