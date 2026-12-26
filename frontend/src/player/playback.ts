import { effectScope, inject, watch, type InjectionKey } from 'vue'
import type { Id, RandomFilter, Song } from '@/api/types'
import type { QueueItem, usePlayerStore } from '@/stores/player'
import type { useNotices } from '@/stores/notices'
import { ListenTracker } from './listen'

/** The parts of HTMLAudioElement playback uses. */
export interface AudioLike extends EventTarget {
  src: string
  currentTime: number
  readonly duration: number
  readonly paused: boolean
  readonly ended: boolean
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
const SAVE_POSITION_EVERY_MS = 5000

type PlayerStore = ReturnType<typeof usePlayerStore>
type Notices = ReturnType<typeof useNotices>

/**
 * Makes one audio element follow the player store: loads the current song,
 * plays and pauses, moves on when a song ends, records plays, keeps the queue
 * topped up in radio mode, and wires up media keys and keyboard shortcuts.
 * Created once for the whole app, so playback carries on across pages.
 */
export class Playback {
  private tracker = new ListenTracker()
  private scope = effectScope(true)
  private cleanups: (() => void)[] = []
  private refilling = false

  constructor(
    private store: PlayerStore,
    private audio: AudioLike,
    private api: PlaybackApi,
    private notices: Notices,
  ) {}

  start() {
    const { store, audio } = this
    this.scope.run(() => {
      watch(() => store.current?.key, () => this.load(store.current), { immediate: true })
      watch(
        () => store.playing,
        (playing) => {
          if (playing && audio.paused && store.current) this.play()
          if (!playing && !audio.paused) audio.pause()
        },
      )
      watch(
        () => [store.radio, store.radioFilter, store.queue.length, store.current?.key] as const,
        () => this.refill(),
        { immediate: true },
      )
      watch(() => store.current?.song, (song) => this.updateMediaMetadata(song), { immediate: true })
    })

    this.on(audio, 'ended', () => store.next())
    this.on(audio, 'play', () => {
      store.playing = true
    })
    this.on(audio, 'pause', () => {
      // a song ending also fires pause; playing carries on to the next one
      if (!audio.ended) store.playing = false
      store.persist()
    })
    this.on(audio, 'timeupdate', () => this.onTimeUpdate())
    this.on(audio, 'seeking', () => this.tracker.seeked(audio.currentTime))
    this.on(audio, 'durationchange', () => {
      store.duration = Number.isFinite(audio.duration) ? audio.duration : 0
    })
    this.on(audio, 'error', () => this.onError())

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
    const { audio, store } = this
    if (!item) {
      audio.pause()
      audio.removeAttribute('src')
      audio.load()
      return
    }
    if (!item.song.audioUrl) {
      this.notices.error(`"${item.song.title}" has no file to play`)
      store.next()
      return
    }
    audio.src = item.song.audioUrl
    // a song restored after a reload resumes where it was
    const startAt = store.position
    if (startAt > 0) audio.currentTime = startAt
    this.tracker.reset(startAt)
    if (store.playing) this.play()
  }

  private play() {
    this.audio.play().catch((err: unknown) => {
      // AbortError: the source changed before playback started
      if (err instanceof DOMException && err.name === 'AbortError') return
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
        if (songs.length) store.enqueueRadio(songs)
        else if (Object.values(filter).some((v) => v !== null && v !== false)) {
          this.notices.info(`Radio found no ${radioSongsLabel(filter)} to play.`)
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
