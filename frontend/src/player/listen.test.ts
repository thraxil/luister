import { describe, expect, it } from 'vitest'
import { ListenTracker, MAX_LISTEN_SECONDS } from './listen'

/** Plays from `from` to `to` in timeupdate-sized steps; true if it counted. */
function listen(t: ListenTracker, from: number, to: number, duration: number): boolean {
  let counted = false
  for (let time = from; time <= to + 1e-9; time += 0.25) {
    if (t.update(time, duration)) counted = true
  }
  return counted
}

describe('ListenTracker', () => {
  it('counts a play after half the song', () => {
    const t = new ListenTracker()
    t.reset()
    expect(listen(t, 0, 49, 100)).toBe(false)
    expect(listen(t, 49.25, 50.5, 100)).toBe(true)
  })

  it('counts only once', () => {
    const t = new ListenTracker()
    t.reset()
    expect(listen(t, 0, 60, 100)).toBe(true)
    expect(listen(t, 60.25, 100, 100)).toBe(false)
  })

  it('caps the listening needed for long songs', () => {
    const t = new ListenTracker()
    t.reset()
    expect(listen(t, 0, MAX_LISTEN_SECONDS - 1, 3600)).toBe(false)
    expect(listen(t, MAX_LISTEN_SECONDS - 0.75, MAX_LISTEN_SECONDS + 1, 3600)).toBe(true)
  })

  it("doesn't count seeking ahead as listening", () => {
    const t = new ListenTracker()
    t.reset()
    listen(t, 0, 10, 100)
    // jump to near the end without seeked(): the gap is ignored
    expect(listen(t, 90, 95, 100)).toBe(false)
  })

  it('waits for a known duration', () => {
    const t = new ListenTracker()
    t.reset()
    expect(listen(t, 0, 20, NaN)).toBe(false)
    expect(t.update(20.25, 30)).toBe(true)
  })

  it('reset starts counting again for a resumed song', () => {
    const t = new ListenTracker()
    t.reset(80)
    expect(listen(t, 80, 99, 100)).toBe(false)
  })
})
