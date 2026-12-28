import { effectScope, inject, watch, type InjectionKey } from 'vue'
import type { Id, RandomFilter, Song } from '@/api/types'
import type { QueueItem, usePlayerStore } from '@/stores/player'
import type { useNotices } from '@/stores/notices'
import { ListenTracker } from './listen'

/** The parts of HTMLAudioElement playback uses. */
export interface AudioLike extends EventTarget {
  src: string
  preload: string
  currentTime: number
  readonly duration: number
  readonly paused: boolean
  readonly ended: boolean
  readonly buffered: Pick<TimeRanges, 'length' | 'start' | 'end'>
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
/**
 * The next song starts loading when the current one has this many seconds
 * left, or sooner if the current one has finished downloading.
 */
export const PRELOAD_BEFORE_END = 20
const SAVE_POSITION_EVERY_MS = 5000

type PlayerStore = ReturnType<typeof usePlayerStore>
type Notices = ReturnType<typeof useNotices>

/**
 * Makes the audio follow the player store: loads the current song, plays and
 * pauses, moves on when a song ends, records plays, keeps the queue
 * topped up in radio mode, and wires up media keys and keyboard shortcuts.
 * Created once for the whole app, so playback carries on across pages.
 *
 * It has two audio elements. One plays; the other loads the next song ahead
 * of time, and they swap roles when that song's turn comes.
 */
export class Playback {
  private tracker = new ListenTracker()
  private scope = effectScope(true)
  private cleanups: (() => void)[] = []
  private refilling = false
  private refillFailed = false
  /** The key of the last song near whose end a failed refill was retried. */
  private retriedDuring: string | null = null
  /** What the standby element has loaded, if anything. */
  private preloaded: { url: string; failed: boolean } | null = null
  /** The current song was swapped in and hasn't started playing yet. */
  private justSwapped = false
  /** False once the browser has refused to play a swapped-in element. */
  private canSwap = true

  constructor(
    private store: PlayerStore,
    private audio: AudioLike,
    private standby: AudioLike,
    private api: PlaybackApi,
    private notices: Notices,
  ) {}

  start() {
    const { store } = this
    this.scope.run(() => {
      // One watcher, not two: moving on changes both of these, and the current
      // song has to take the preload before it's checked against the next one.
      watch(
        () => [store.current?.key, this.nextUrl()] as const,
        ([key], [oldKey]) => {
          if (key !== oldKey) this.load(store.current)
          // a song with no file was skipped: this runs again for the next one
          if (store.current?.key !== key) return
          this.updatePreload()
        },
      )
      this.load(store.current)
      watch(
        () => store.playing,
        (playing) => {
          if (playing && this.audio.paused && store.current) this.play()
          if (!playing && !this.audio.paused) this.audio.pause()
        },
      )
      watch(
        () => [store.radio, store.radioFilter, store.queue.length, store.current?.key] as const,
        () => this.refill(),
        { immediate: true },
      )
      watch(() => store.current?.song, (song) => this.updateMediaMetadata(song), { immediate: true })
    })

    for (const audio of [this.audio, this.standby]) {
      audio.preload = 'auto'
      // only the element in use counts: events from one that was just swapped
      // out can still arrive
      const onActive = (type: string, fn: () => void) =>
        this.on(audio, type, () => {
          if (audio === this.audio) fn()
        })
      onActive('ended', () => store.next())
      onActive('play', () => {
        store.playing = true
      })
      onActive('pause', () => {
        // a song ending also fires pause; playing carries on to the next one
        if (!audio.ended) store.playing = false
        store.persist()
      })
      onActive('timeupdate', () => this.onTimeUpdate())
      onActive('seeking', () => this.tracker.seeked(audio.currentTime))
      onActive('durationchange', () => this.updateDuration())
      this.on(audio, 'error', () => {
        if (audio === this.audio) this.onError()
        // say nothing yet: it gets a normal load, and any error, on its turn
        else if (this.preloaded) this.preloaded.failed = true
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
    if (this.audio.currentTime > RESTART_AFTER || !this.store.previous()) {
      this.seek(0)
    }
  }

  seek(time: number) {
    this.audio.currentTime = time
    this.store.position = time
    this.tracker.seeked(time)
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
    this.justSwapped = false
    if (!item) {
      this.unload(this.audio)
      return
    }
    if (!item.song.audioUrl) {
      this.notices.error(`"${item.song.title}" has no file to play`)
      store.next()
      return
    }
    if (this.preloaded?.url === item.song.audioUrl && !this.preloaded.failed) {
      this.swap()
      this.unload(this.standby)
      this.preloaded = null
      this.justSwapped = true
      // its durationchange came while it was on standby
      this.updateDuration()
    } else {
      this.audio.src = item.song.audioUrl
    }
    // a song restored after a reload resumes where it was
    const startAt = store.position
    if (startAt > 0) this.audio.currentTime = startAt
    this.tracker.reset(startAt)
    if (store.playing) this.play()
  }

  private swap() {
    ;[this.audio, this.standby] = [this.standby, this.audio]
  }

  private unload(audio: AudioLike) {
    audio.pause()
    audio.removeAttribute('src')
    audio.load()
  }

  private updateDuration() {
    const { duration } = this.audio
    this.store.duration = Number.isFinite(duration) ? duration : 0
  }

  /** The file of the next queued song that has one, or null. */
  private nextUrl(): string | null {
    return this.store.queue.find((q) => q.song.audioUrl)?.song.audioUrl ?? null
  }

  /** Whether it's time to load the next song. */
  private preloadDue(): boolean {
    const { currentTime, duration, buffered } = this.audio
    if (!this.store.playing || !this.store.current || !Number.isFinite(duration)) return false
    if (duration - currentTime <= PRELOAD_BEFORE_END) return true
    for (let i = 0; i < buffered.length; i++) {
      if (buffered.start(i) <= currentTime && buffered.end(i) >= duration - 0.5) return true
    }
    return false
  }

  /** Load the next song on standby if it's time, and drop one that's no longer next. */
  private updatePreload() {
    const { store } = this
    const url = this.nextUrl()
    if (this.preloaded && this.preloaded.url !== url) {
      this.preloaded = null
      this.unload(this.standby)
    }
    if (this.preloaded || !this.preloadDue()) return
    if (url) {
      if (!this.canSwap) return
      this.preloaded = { url, failed: false }
      this.standby.src = url
      this.standby.load()
    } else if (this.refillFailed && this.retriedDuring !== store.current?.key) {
      // radio couldn't top up the queue earlier: try once more before the end
      this.retriedDuring = store.current?.key ?? null
      void this.refill()
    }
  }

  private play() {
    const { audio } = this
    const started = () => {
      if (audio === this.audio) this.justSwapped = false
    }
    audio.play().then(started, (err: unknown) => {
      // the song has moved to, or on from, the other element
      if (audio !== this.audio) return
      // AbortError: the source changed before playback started
      if (err instanceof DOMException && err.name === 'AbortError') return
      // Safari allows each element to play separately, after a click. Go back
      // to the one that was playing, and stick to it.
      if (err instanceof DOMException && err.name === 'NotAllowedError' && this.justSwapped) {
        this.canSwap = false
        this.justSwapped = false
        const url = this.store.current?.song.audioUrl
        this.swap()
        this.unload(this.standby)
        if (!url) return
        this.audio.src = url
        if (this.store.position > 0) this.audio.currentTime = this.store.position
        if (this.store.playing) this.play()
        return
      }
      this.store.playing = false
      // NotAllowedError: the browser wants a click before playing audio
      if (!(err instanceof DOMException && err.name === 'NotAllowedError')) {
        this.notices.error('Playback failed', err)
      }
    })
  }

  private onTimeUpdate() {
    const { audio, store } = this
    store.position = audio.currentTime
    const song = store.current?.song
    if (song && this.tracker.update(audio.currentTime, audio.duration)) {
      this.api.recordPlay(song.id).catch((err) => console.error('recording play failed', err))
    }
    this.updatePreload()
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
    this.refillFailed = false
    const filter = store.radioFilter
    try {
      const { songs } = await this.api.random(RADIO_BATCH, filter)
      // radio may have been switched off, or its settings changed, while waiting
      if (store.radio && store.radioFilter === filter) {
        if (songs.length) store.enqueueRadio(songs)
        else if (Object.values(filter).some((v) => v !== null && v !== false)) {
          this.notices.info(`Radio found no ${radioSongsLabel(filter)} to play.`)
        }
      }
    } catch (err) {
      this.refillFailed = true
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
