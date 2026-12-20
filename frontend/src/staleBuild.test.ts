import { describe, expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { isStaleChunkError, reloadOnStaleBuild } from './staleBuild'

const gone = new TypeError(
  'Failed to fetch dynamically imported module: https://luister.example/assets/AlbumPage-CcuglOuY.js',
)

function setup(opts: { playing?: boolean; fail?: unknown } = {}) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: { template: '<p/>' } },
      {
        path: '/al/:id/',
        component: () => Promise.reject(opts.fail ?? gone),
      },
    ],
  })
  const loaded: string[] = []
  const notices: string[] = []
  const items = new Map<string, string>()
  let time = 1_000_000
  reloadOnStaleBuild(router, {
    playing: () => opts.playing ?? false,
    notify: (m) => notices.push(m),
    load: (url) => loaded.push(url),
    storage: { getItem: (k) => items.get(k) ?? null, setItem: (k, v) => void items.set(k, v) },
    now: () => time,
  })
  const go = async (path: string) => {
    await router.push(path).catch(() => {})
  }
  return { router, loaded, notices, go, later: (ms: number) => (time += ms) }
}

describe('stale builds', () => {
  it('recognises a chunk that is gone', () => {
    expect(isStaleChunkError(gone)).toBe(true)
    expect(isStaleChunkError(new TypeError('error loading dynamically imported module: /assets/x.js'))).toBe(true)
    expect(isStaleChunkError(new TypeError('Importing a module script failed.'))).toBe(true)
    expect(isStaleChunkError(new Error('Not found'))).toBe(false)
  })

  it('loads the page afresh', async () => {
    const t = setup()
    await t.go('/al/290158444372885505/?x=1')
    expect(t.loaded).toEqual(['/al/290158444372885505/?x=1'])
    expect(t.notices).toEqual([])
  })

  it("doesn't stop the music", async () => {
    const t = setup({ playing: true })
    await t.go('/al/1/')
    expect(t.loaded).toEqual([])
    expect(t.notices[0]).toMatch(/updated/)
  })

  it("doesn't reload the same page over and over", async () => {
    const t = setup()
    await t.go('/al/1/')
    // the reloaded page fails again straight away
    await t.go('/al/1/')
    expect(t.loaded).toEqual(['/al/1/'])
    expect(t.notices).toHaveLength(1)
    // a while later, it's worth trying again
    t.later(60_000)
    await t.go('/al/1/')
    expect(t.loaded).toEqual(['/al/1/', '/al/1/'])
  })

  it('leaves other errors alone', async () => {
    const t = setup({ fail: new Error('something else') })
    await t.go('/al/1/')
    expect(t.loaded).toEqual([])
    expect(t.notices).toEqual([])
  })
})
