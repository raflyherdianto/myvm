<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Point } from '@/api/types'
import { useFormat } from '@/lib/format'

const props = withDefaults(defineProps<{
  title: string
  points: Point[]
  colour: string
  max?: number
  unit?: 'pct' | 'mb'
  limit?: number | null
  mark?: { at: number; label: string } | null
  table?: boolean
  long?: boolean
}>(), { max: 100, unit: 'pct', limit: null, mark: null, table: false, long: false })

const { t } = useI18n()
const { pct, size, time, clock, date } = useFormat()
const H = 176
const M = { top: 22, right: 12, bottom: 26, left: props.unit === 'mb' ? 64 : 52 }
const box = ref<HTMLElement>()
const width = ref(560)
const at = ref<number | null>(null)
let watcher: ResizeObserver
onMounted(() => {
  watcher = new ResizeObserver(([e]) => (width.value = Math.max(240, e.contentRect.width)))
  watcher.observe(box.value!)
})
onBeforeUnmount(() => watcher.disconnect())

const fmt = (v: number) => (props.unit === 'pct' ? pct(v) : size(Math.round(v)))
const t0 = computed(() => props.points[0]?.t ?? 0)
const t1 = computed(() => props.points.at(-1)?.t ?? 1)
const stamp = (v: number) => (props.long ? date(v) : t1.value - t0.value < 5 * 60000 ? clock(v) : time(v))
const x = (v: number) => M.left + ((v - t0.value) / Math.max(1, t1.value - t0.value)) * (width.value - M.left - M.right)
const y = (v: number) => H - M.bottom - (v / props.max) * (H - M.top - M.bottom)
const runs = computed(() => {
  const out: Point[][] = [[]]
  for (const p of props.points) p.v === null ? out.push([]) : out.at(-1)!.push(p)
  return out.filter((r) => r.length > 1)
})
const line = (r: Point[]) => r.map((p, i) => `${i ? 'L' : 'M'}${x(p.t).toFixed(1)} ${y(p.v!).toFixed(1)}`).join('')
const area = (r: Point[]) => `${line(r)}L${x(r.at(-1)!.t).toFixed(1)} ${y(0)}L${x(r[0].t).toFixed(1)} ${y(0)}Z`
const ticks = computed(() => [0, props.max / 2, props.max])
const times = computed(() => {
  const n = width.value < 420 ? 2 : 4
  return Array.from({ length: n + 1 }, (_, i) => t0.value + ((t1.value - t0.value) * i) / n)
})
const last = computed(() => [...props.points].reverse().find((p) => p.v !== null) ?? null)
const gap = computed(() => (props.points.at(-1)?.v === null && last.value ? { x: x(last.value.t), w: x(t1.value) - x(last.value.t) } : null))
const headline = computed(() => (last.value ? (gap.value ? t('vm.lastKnown', { v: fmt(last.value.v!), time: stamp(last.value.t) }) : fmt(last.value.v!)) : ''))
const active = computed(() => (at.value === null ? null : props.points[at.value]))
const markIn = computed(() => (props.mark && props.mark.at >= t0.value && props.mark.at <= t1.value ? props.mark : null))

function move(e: PointerEvent) {
  const r = (e.currentTarget as Element).getBoundingClientRect()
  const f = (e.clientX - r.left - M.left) / (width.value - M.left - M.right)
  const when = t0.value + f * (t1.value - t0.value)
  at.value = props.points.reduce((best, p, i) => (Math.abs(p.t - when) < Math.abs(props.points[best].t - when) ? i : best), 0)
}
function key(e: KeyboardEvent) {
  const step = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0
  if (!step) return
  e.preventDefault()
  at.value = Math.min(props.points.length - 1, Math.max(0, (at.value ?? props.points.length - 1) + step))
}
const tipLeft = computed(() => (active.value ? Math.min(width.value - 150, Math.max(4, x(active.value.t) - 70)) : 0))
const rows = computed(() => props.points.filter((_, i) => i % Math.ceil(props.points.length / 12) === 0 || i === props.points.length - 1).reverse())
</script>

<template>
  <figure ref="box">
    <figcaption><b>{{ title }}</b><span v-if="last" :class="{ old: gap }">{{ headline }}</span></figcaption>
    <table v-if="table" class="table">
      <thead><tr><th scope="col">{{ t('vm.time') }}</th><th scope="col" class="num">{{ title }}</th></tr></thead>
      <tbody><tr v-for="p in rows" :key="p.t"><td>{{ stamp(p.t) }}</td><td class="num">{{ p.v === null ? t('common.unknown') : fmt(p.v) }}</td></tr></tbody>
    </table>
    <p v-else-if="!last" class="mute none">{{ t('vm.noData') }}</p>
    <div v-else class="plot" tabindex="0" role="img" :aria-label="`${title}: ${headline}`" @pointermove="move" @pointerleave="at = null" @keydown="key" @blur="at = null">
      <svg :width="width" :height="H" :viewBox="`0 0 ${width} ${H}`" aria-hidden="true">
        <g class="grid">
          <template v-for="v in ticks" :key="v">
            <line :x1="M.left" :x2="width - M.right" :y1="y(v)" :y2="y(v)" />
            <text :x="M.left - 8" :y="y(v) + 4" text-anchor="end">{{ fmt(v) }}</text>
          </template>
          <text v-for="(v, i) in times" :key="v" :x="x(v)" :y="H - 6" :text-anchor="i === 0 ? 'start' : i === times.length - 1 ? 'end' : 'middle'">{{ stamp(v) }}</text>
        </g>
        <rect v-if="gap && gap.w > 2" class="gap" :x="gap.x" :y="M.top" :width="gap.w" :height="H - M.top - M.bottom" />
        <g v-if="limit"><line class="limit" :x1="M.left" :x2="width - M.right" :y1="y(limit)" :y2="y(limit)" /><text class="limit-text" :x="M.left + 4" :y="y(limit) - 6">{{ t('stop.limitLine', { v: fmt(limit) }) }}</text></g>
        <path v-for="(r, i) in runs" :key="`a${i}`" :d="area(r)" :fill="colour" opacity=".1" />
        <path v-for="(r, i) in runs" :key="`l${i}`" :d="line(r)" fill="none" :stroke="colour" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" />
        <g v-if="markIn"><line class="mark" :x1="x(markIn.at)" :x2="x(markIn.at)" :y1="M.top - 4" :y2="H - M.bottom" /><text class="mark-text" :x="x(markIn.at) + (x(markIn.at) > width / 2 ? -6 : 6)" :y="M.top - 8" :text-anchor="x(markIn.at) > width / 2 ? 'end' : 'start'">{{ markIn.label }}</text></g>
        <circle :cx="x(last.t)" :cy="y(last.v!)" r="4" :fill="colour" stroke="var(--panel)" stroke-width="2" />
        <g v-if="active"><line class="cross" :x1="x(active.t)" :x2="x(active.t)" :y1="M.top" :y2="H - M.bottom" /><circle v-if="active.v !== null" :cx="x(active.t)" :cy="y(active.v)" r="5" :fill="colour" stroke="var(--panel)" stroke-width="2" /></g>
      </svg>
      <div v-if="active" class="tip" :style="{ left: `${tipLeft}px` }" aria-live="polite"><b>{{ active.v === null ? t('common.unknown') : fmt(active.v) }}</b>{{ stamp(active.t) }}</div>
    </div>
  </figure>
</template>

<style scoped>
figure { min-width: 0; }
figcaption { display: flex; justify-content: space-between; gap: 12px; }
figcaption span { font-weight: 700; }
figcaption .old { font-weight: 400; color: var(--mute); }
.plot { position: relative; margin-top: 4px; touch-action: pan-y; }
text { font: 400 0.8125rem var(--sans); fill: var(--mute); }
.grid line { stroke: var(--line); }
.gap { fill: var(--sunk); }
.limit { stroke: var(--mute); stroke-width: 1.5; stroke-dasharray: 6 4; }
.mark { stroke: var(--crit); stroke-width: 1.5; }
.mark-text { fill: var(--crit); font-weight: 600; }
.cross { stroke: var(--edge); }
.tip { position: absolute; top: 28px; width: 146px; pointer-events: none; background: var(--ink); color: var(--floor); border-radius: 6px; padding: 6px 10px; font-size: 0.875rem; line-height: 1.4; }
.tip b { display: block; font-size: 1rem; }
.none { padding: 40px 0; text-align: center; }
.table th, .table td { padding: 6px 0; }
</style>
