import type { Router } from 'vue-router'

// After a deploy, a page loaded before it still asks for the old build's
// chunks (AlbumPage-<hash>.js), which are gone. index.html is never cached,
// so loading the page afresh gets the new build.

const messages = [
  'Failed to fetch dynamically imported module', // Chrome
  'error loading dynamically imported module', // Firefox
  'Importing a module script failed', // Safari
]

/** Whether err is a page's code failing to load. */
export function isStaleChunkError(err: unknown): boolean {
  const message = err instanceof Error ? err.message : String(err)
  return messages.some((m) => message.includes(m))
}

const RELOADED_KEY = 'luister:stale-build-reload'
/** A second failure on the same page this soon after reloading isn't a stale build. */
const RELOAD_WINDOW_MS = 30_000

export interface StaleBuildOptions {
  /** Whether music is playing, which a reload would stop. */
  playing: () => boolean
  notify: (message: string) => void
  /** Loads url as a whole new page. */
  load: (url: string) => void
  storage?: Pick<Storage, 'getItem' | 'setItem'>
  now?: () => number
}

/**
 * When a page's code is gone after a deploy, loads that page afresh,
 * unless that would stop the music, or it was only just tried.
 */
export function reloadOnStaleBuild(router: Router, opts: StaleBuildOptions) {
  const storage = opts.storage ?? sessionStorage
  const now = opts.now ?? Date.now
  router.onError((err, to) => {
    if (!isStaleChunkError(err)) return
    const url = to.fullPath
    if (opts.playing()) {
      opts.notify('Luister has been updated. Reload the page to see this one (the queue is kept).')
      return
    }
    try {
      const last = JSON.parse(storage.getItem(RELOADED_KEY) ?? 'null') as { url: string; at: number } | null
      if (last && last.url === url && now() - last.at < RELOAD_WINDOW_MS) {
        opts.notify("This page couldn't be loaded. Try again in a moment.")
        return
      }
      storage.setItem(RELOADED_KEY, JSON.stringify({ url, at: now() }))
    } catch {
      // no session storage: reload anyway
    }
    opts.load(url)
  })
}
