import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useFleet } from '@/stores/fleet'

const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ['day', 86400000], ['hour', 3600000], ['minute', 60000], ['second', 1000],
]

/** For a text that continues a sentence. Names such as MyVM keep their capitals. */
export const midSentence = (text: string) => text.charAt(0).toLowerCase() + text.slice(1)

/** Locale-aware numbers, sizes and times. Relative times follow the shared clock. */
export function useFormat() {
  const { locale } = useI18n()
  const fleet = useFleet()
  const num = computed(() => new Intl.NumberFormat(locale.value, { maximumFractionDigits: 1 }))
  const rel = computed(() => new Intl.RelativeTimeFormat(locale.value, { numeric: 'always' }))
  const hm = computed(() => new Intl.DateTimeFormat(locale.value, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }))
  const hms = computed(() => new Intl.DateTimeFormat(locale.value, { hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' }))
  const dayTime = computed(() => new Intl.DateTimeFormat(locale.value, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }))

  const pct = (v: number) => `${Math.round(v)}%`
  /** A number and its unit. From 100 up the decimal says nothing, and it would not fit in the tables. */
  const parts = (mb: number): [string, string] => {
    const [v, unit] = mb >= 1000 * 1024 ? [mb / 1024 / 1024, 'TB'] : mb >= 1000 ? [mb / 1024, 'GB'] : [mb, 'MB']
    return [num.value.format(v >= 100 ? Math.round(v) : v), unit]
  }
  const size = (mb: number) => parts(mb).join(' ')
  const pair = (usedMb: number, totalMb: number) => {
    const [used, a] = parts(usedMb)
    const [total, b] = parts(totalMb)
    return a === b ? `${used} / ${total} ${b}` : `${used} ${a} / ${total} ${b}`
  }
  const share = (part: number, whole: number) => (whole > 0 ? (part / whole) * 100 : 0)
  function span(raw: number, style: 'long' | 'short' = 'long') {
    const ms = Math.max(1000, raw)
    const [unit, len] = UNITS.find(([, l]) => ms >= l) ?? UNITS[3]
    return new Intl.NumberFormat(locale.value, { style: 'unit', unit, unitDisplay: style, maximumFractionDigits: 0 }).format(Math.floor(ms / len))
  }
  function ago(at: number) {
    const diff = Math.max(1000, fleet.now - at)
    const [unit, len] = UNITS.find(([, l]) => diff >= l) ?? UNITS[3]
    return rel.value.format(-Math.floor(diff / len), unit)
  }
  const time = (at: number) => hm.value.format(at)
  const clock = (at: number) => hms.value.format(at)
  const date = (at: number) => dayTime.value.format(at)
  const moment = (at: number) => (fleet.now - at < 86400000 / 2 ? time(at) : date(at))
  const countdown = (ms: number) => {
    const s = Math.max(0, Math.ceil(ms / 1000))
    return `${String(Math.floor(s / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`
  }
  return { num, pct, size, pair, share, span, ago, time, clock, date, moment, countdown }
}
