/** Longest a song has to be listened to before it counts as played. */
export const MAX_LISTEN_SECONDS = 240

/**
 * Decides when a song counts as played: after half of it, or four minutes,
 * has actually been listened to. Seeking ahead doesn't count as listening.
 */
export class ListenTracker {
  private listened = 0
  private last: number | null = null
  private counted = false

  reset(startAt = 0) {
    this.listened = 0
    this.last = startAt
    this.counted = false
  }

  /** The playhead jumped (a seek, or a restart). */
  seeked(time: number) {
    this.last = time
  }

  /** Feed the playhead position; true exactly once, when the play counts. */
  update(time: number, duration: number): boolean {
    if (this.last !== null) {
      const delta = time - this.last
      // timeupdate fires every ~250ms; anything bigger is a seek
      if (delta > 0 && delta < 2) this.listened += delta
    }
    this.last = time
    if (this.counted || !Number.isFinite(duration) || duration <= 0) return false
    if (this.listened >= Math.min(duration / 2, MAX_LISTEN_SECONDS)) {
      this.counted = true
      return true
    }
    return false
  }
}
