import type { PlayPeriod, PlayPeriodUnit } from '@/api/types'

/** The periods the stats page offers, in days; null for all time. */
export const STATS_RANGES: { days: number | null; label: string }[] = [
  { days: 30, label: 'Last 30 days' },
  { days: 365, label: 'Last year' },
  { days: null, label: 'All time' },
]

/** Reads the period in the stats page's URL: ?days=365 or ?days=all. */
export function parseStatsDays(value: unknown): number | null {
  if (value === 'all') return null
  return STATS_RANGES.find((r) => r.days !== null && String(r.days) === value)?.days ?? 30
}

/** Whole, evenly spaced axis ticks from 0 to at least max. */
export function axisTicks(max: number): number[] {
  let step = 1
  for (let scale = 1; max > step * 4; scale *= 10) {
    step = [scale, 2 * scale, 5 * scale].find((s) => max <= s * 4) ?? 10 * scale
  }
  const ticks = [0]
  while (ticks[ticks.length - 1]! < Math.max(max, 1)) ticks.push(ticks.length * step)
  return ticks
}

// a date with no time is read as UTC; these are local days
const localDay = (date: string) => new Date(`${date}T00:00:00`)

/** A period in full: "5 Jan 2026", "5 – 11 Jan 2026" or "January 2026". */
export function periodName(p: PlayPeriod, unit: PlayPeriodUnit, locale?: string): string {
  if (unit === 'month') {
    return localDay(p.start).toLocaleDateString(locale, { month: 'long', year: 'numeric' })
  }
  const format = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short', year: 'numeric' })
  return format.formatRange(localDay(p.start), localDay(p.end))
}

/** A period's label on the axis. */
export function periodTick(p: PlayPeriod, unit: PlayPeriodUnit, locale?: string): string {
  return localDay(p.start).toLocaleDateString(
    locale,
    unit === 'month' ? { month: 'short', year: 'numeric' } : { day: 'numeric', month: 'short' },
  )
}
