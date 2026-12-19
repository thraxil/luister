import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import type { PlaylistDetail, PlaylistSummary } from '@/api/types'
import { song } from '@/test/fixtures'
import { usePlaylists } from './playlists'

// ids past 2^53, like production's
const summary = (id: string, name: string, songCount = 0): PlaylistSummary => ({
  id,
  name,
  songCount,
  updatedAt: '2026-12-19T00:00:00Z',
})

let requests: { method: string; url: string; body: unknown }[]
let respond: (method: string, url: string) => unknown

function stubFetch() {
  requests = []
  vi.stubGlobal('fetch', async (url: string, init: RequestInit) => {
    const method = init.method ?? 'GET'
    requests.push({ method, url, body: init.body ? JSON.parse(String(init.body)) : undefined })
    const body = respond(method, url)
    return new Response(body === undefined ? null : JSON.stringify(body), {
      status: body === undefined ? 204 : 200,
      headers: { 'Content-Type': 'application/json' },
    })
  })
}

beforeEach(() => {
  setActivePinia(createPinia())
  stubFetch()
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('playlists store', () => {
  it('loads the list once, unless forced', async () => {
    respond = () => ({ playlists: [summary('290215780405444700', 'Mix')] })
    const p = usePlaylists()
    await Promise.all([p.load(), p.load()])
    await p.load()
    expect(requests).toHaveLength(1)
    expect(p.list?.map((q) => q.name)).toEqual(['Mix'])
    await p.load(true)
    expect(requests).toHaveLength(2)
  })

  it('keeps the list sorted and counted as playlists change', async () => {
    respond = () => ({ playlists: [summary('290215780405444700', 'beta'), summary('290215780405444701', 'Delta')] })
    const p = usePlaylists()
    await p.load()

    const created: PlaylistDetail = {
      id: '290215780405444702',
      name: 'Alpha',
      updatedAt: '2026-12-19T00:00:00Z',
      songs: [song('a'), song('b')],
    }
    respond = () => created
    await p.create('Alpha', created.songs.map((s) => s.id))
    expect(requests.at(-1)).toEqual({
      method: 'POST',
      url: '/api/playlists',
      body: { name: 'Alpha', songs: created.songs.map((s) => s.id) },
    })
    expect(p.list?.map((q) => [q.name, q.songCount])).toEqual([
      ['Alpha', 2],
      ['beta', 0],
      ['Delta', 0],
    ])

    const s = song('c')
    respond = () => ({ id: '290215780405444700', name: 'beta', updatedAt: '', songs: [s] })
    await p.add('290215780405444700', [s.id])
    expect(requests.at(-1)?.url).toBe('/api/playlists/290215780405444700/songs')
    expect(p.list?.find((q) => q.name === 'beta')?.songCount).toBe(1)

    respond = () => undefined
    await p.remove('290215780405444701')
    expect(requests.at(-1)?.method).toBe('DELETE')
    expect(p.list?.map((q) => q.name)).toEqual(['Alpha', 'beta'])
  })
})
