<script setup lang="ts">
import { ArrowLeft, ShieldCheck } from '@lucide/vue'
import { computed, reactive, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api } from '#api'
import type { Stop, StopLog } from '@/api/types'
import ContainerActions from '@/components/ContainerActions.vue'
import HistoryChart from '@/components/HistoryChart.vue'
import LogView from '@/components/LogView.vue'
import PageHead from '@/components/PageHead.vue'
import StateLabel from '@/components/StateLabel.vue'
import { useFormat } from '@/lib/format'
import { useLog } from '@/lib/log'
import { useSince } from '@/lib/since'
import { isProblem, stoppedOnPurpose } from '@/lib/vm-state'
import { useFleet } from '@/stores/fleet'
import NotFoundView from './NotFoundView.vue'

const { t, tm, rt } = useI18n()
const route = useRoute()
const fleet = useFleet()
const { pct, size, ago, date, time } = useFormat()
const since = useSince()
const vm = computed(() => fleet.vmById(String(route.params.vm)))
const c = computed(() => fleet.containerById(`${route.params.vm}.${route.params.name}`))
const stop = computed(() => (c.value && ['exited', 'removed'].includes(c.value.state) ? c.value.stop : null))

const steps = computed(() => (stop.value ? (tm(`stop.${stop.value.reason}.steps`) as string[]).map((s) => rt(s)) : []))
const live = computed(() => !!c.value && ['running', 'paused', 'restarting'].includes(c.value.state))
const log = useLog(() => (live.value && c.value ? { vm: c.value.vmId, name: c.value.name, run: c.value.since } : null))

const measured = computed(() => c.value?.state === 'running' || c.value?.state === 'paused')

const past = shallowRef<Stop[]>([])
/** Logs of the stops, loaded when they are first shown. */
const logs = reactive<Record<number, StopLog>>({})
async function open(id: number) {
  if (!logs[id]) logs[id] = await api.stopLog(id).catch(() => ({ logs: [], ram: [], logError: 'server' }))
}
watch(() => [c.value?.id, c.value?.stop?.id, c.value?.since], async () => {
  if (!c.value) return
  past.value = await api.stops(c.value.vmId, c.value.name).catch(() => past.value)
  for (const id of new Set([stop.value?.id, past.value[0]?.id])) if (id) void open(id)
}, { immediate: true })
const last = computed(() => (stop.value ? logs[stop.value.id] : undefined))
const roof = computed(() => {
  const most = Math.max(c.value?.ramLimitMb ?? 0, ...(last.value?.ram ?? []).map((p) => p.v ?? 0))
  return Math.ceil((most * 1.1) / 50) * 50
})
const tabs = ['log', 'history', 'details'] as const
const tab = ref<(typeof tabs)[number]>('log')
function arrow(e: KeyboardEvent) {
  const d = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0
  if (!d) return
  tab.value = tabs[(tabs.indexOf(tab.value) + d + tabs.length) % tabs.length]
  ;(e.currentTarget as HTMLElement).querySelector<HTMLElement>(`#tab-${tab.value}`)?.focus()
}
</script>

<template>
  <NotFoundView v-if="!vm || !c" />
  <div v-else class="stack">
    <RouterLink class="up" :to="`/vms/${vm.id}`"><ArrowLeft :size="18" aria-hidden="true" />{{ vm.name }}</RouterLink>
    <PageHead :title="c.name">
      <template #after><StateLabel :state="c.state" :chosen="stoppedOnPurpose(c)" /><span class="mute">{{ since(c) }}</span></template>
    </PageHead>

    <section v-if="stop" class="why" :class="{ chosen: !isProblem(stop.reason) }">
      <div class="told">
        <h2>{{ t(`stop.${stop.reason}.title`, { name: c.name }) }}</h2>
        <p>{{ stop.reason === 'oom' && !c.ramLimitMb ? t('stop.oom.bodyVm') : t(`stop.${stop.reason}.body`, { limit: size(c.ramLimitMb ?? 0) }) }}</p>
        <dl>
          <div><dt>{{ t('stop.stoppedSince') }}</dt><dd>{{ stop.at > fleet.now - 43200000 ? time(stop.at) : date(stop.at) }}, {{ ago(stop.at) }}</dd></div>
          <div><dt>{{ t('stop.exitCode') }}</dt><dd>{{ stop.exitCode }}</dd><dd class="means">{{ t(`stop.${stop.reason}.code`) }}</dd></div>
        </dl>
      </div>
      <div class="todo">
        <h3>{{ t('stop.whatToTry') }}</h3>
        <ol><li v-for="s in steps" :key="s">{{ s }}</li></ol>
        <ContainerActions v-if="c.state === 'exited'" :vm="vm" :container="c" primary />
        <p v-else class="small">{{ t('container.removedNote') }}</p>
      </div>
      <div v-if="isProblem(stop.reason) && last && last.ram.length > 1" class="mem">
        <HistoryChart :title="t('stop.memoryBefore')" :points="last.ram" colour="var(--crit)" unit="mb" :max="roof" :limit="c.ramLimitMb" />
      </div>
    </section>

    <section v-else class="panel now">
      <dl>
        <div><dt>{{ t('common.vm') }}</dt><dd>{{ vm.name }}</dd></div>
        <div v-if="measured"><dt>{{ t('common.cpu') }}</dt><dd>{{ pct(c.cpuPct) }}</dd></div>
        <div v-if="measured"><dt>{{ t('common.ram') }}</dt><dd>{{ size(c.ramMb) }}</dd><dd class="means">{{ c.ramLimitMb ? t('container.limit', { v: size(c.ramLimitMb) }) : t('container.noLimit') }}</dd></div>
      </dl>
      <ContainerActions v-if="c.protectedAs !== 'agent'" :vm="vm" :container="c" />
      <p v-if="c.protectedAs" class="guard"><ShieldCheck :size="20" aria-hidden="true" />{{ t(`container.guard.${c.protectedAs}`) }}</p>
    </section>

    <section class="panel pad">
      <div class="seg" role="tablist" @keydown="arrow">
        <button v-for="k in tabs" :id="`tab-${k}`" :key="k" role="tab" :aria-selected="tab === k" :aria-controls="`pane-${k}`" :tabindex="tab === k ? 0 : -1" @click="tab = k">{{ t(`container.tabs.${k}`) }}</button>
      </div>
      <div v-if="tab === 'log'" id="pane-log" role="tabpanel" aria-labelledby="tab-log">
        <p v-if="live && log.state.value === 'refused'" class="foot" role="status">{{ t('log.offline') }}</p>
        <LogView v-if="live && (log.lines.value.length || log.state.value !== 'refused')" :lines="log.lines.value" :skipped="log.skipped.value" :loading="log.state.value === 'loading'" tools :label="t('container.tabs.log')" />
        <LogView v-else-if="stop" :lines="last?.logs ?? []" :loading="!last" tools :label="t('container.tabs.log')" />
        <p v-else-if="!live" class="mute">{{ t(c.state === 'unknown' ? 'log.offline' : 'log.empty') }}</p>
        <p v-if="last?.logError" class="small foot">{{ t('log.unreadable') }}</p>
        <p class="mute small foot">{{ stop ? `${t('log.kept')} ${t('log.masked')}` : t('log.masked') }}</p>
      </div>
      <div v-else-if="tab === 'history'" id="pane-history" role="tabpanel" aria-labelledby="tab-history">
        <p v-if="!past.length" class="mute">{{ t('container.noStops') }}</p>
        <details v-for="(s, i) in past" :key="s.id" :open="i === 0" @toggle="($event.target as HTMLDetailsElement).open && open(s.id)">
          <summary><b>{{ t(`stop.${s.reason}.short`) }}</b><span>{{ date(s.at) }}</span><span class="mute">{{ t('stop.exitCode') }} {{ s.exitCode }}</span></summary>
          <LogView :lines="logs[s.id]?.logs ?? []" :loading="!logs[s.id]" :label="t('log.last')" />
        </details>
      </div>
      <dl v-else id="pane-details" class="facts" role="tabpanel" aria-labelledby="tab-details">
        <div><dt>{{ t('container.image') }}</dt><dd>{{ c.image }}</dd></div>
        <div><dt>{{ t('container.networks') }}</dt><dd>{{ c.networks.join(', ') || t('container.noNetworks') }}</dd></div>
        <div><dt>{{ t('container.memoryLimit') }}</dt><dd>{{ c.ramLimitMb ? size(c.ramLimitMb) : t('container.noLimit') }}</dd></div>
        <div><dt>{{ t(stop ? 'container.stoppedAt' : 'container.startedAt') }}</dt><dd>{{ date(c.since) }}</dd></div>
      </dl>
    </section>
  </div>
</template>

<style scoped>
.up { display: inline-flex; align-items: center; gap: 6px; justify-self: start; font-weight: 600; margin-bottom: -16px; min-height: 32px; }
.why { display: grid; grid-template-columns: minmax(0, 1.15fr) minmax(0, 1fr); gap: 28px 40px; padding: 24px; background: var(--crit-bg); border: 1px solid var(--crit-line); border-radius: 12px; overflow: hidden; }
.why h2 { font-size: 1.75rem; color: var(--crit-ink); }
.told > p { margin-top: 12px; max-width: 54ch; }
dl { display: flex; flex-wrap: wrap; gap: 12px 40px; }
.told dl { margin-top: 16px; }
dt { font-size: 0.9375rem; color: var(--mute); }
.why dt, .why .means { color: var(--crit-mute); }
dd { font-size: 1.0625rem; font-weight: 700; }
dd.means { font-size: 0.875rem; font-weight: 400; color: var(--mute); }
ol { list-style: decimal; padding-left: 22px; display: grid; gap: 8px; margin: 10px 0 20px; }
.mem { grid-column: 1 / -1; margin: 0 -24px -24px; padding: 20px 24px; background: var(--panel); border-top: 1px solid var(--crit-line); }
.why.chosen { --crit-bg: var(--panel); --crit-line: var(--line); --crit-ink: var(--ink); --crit-mute: var(--mute); }
.now { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 20px 32px; padding: 20px 24px; }
.guard { flex-basis: 100%; display: flex; gap: 10px; align-items: flex-start; background: var(--sunk); border-radius: 8px; padding: 12px 16px; }
.pad { padding: 20px 24px 24px; }
.pad .seg { margin-bottom: 16px; }
.foot { margin-top: 12px; }
details { border-top: 1px solid var(--line); padding: 4px 0; }
details:first-of-type { border-top: 0; }
summary { gap: 4px 20px; padding: 12px 4px; }
.facts { display: grid; gap: 0; }
.facts div { display: grid; grid-template-columns: 200px 1fr; gap: 16px; padding: 12px 0; border-top: 1px solid var(--line); }
.facts div:first-child { border-top: 0; }
.facts dd { font-size: 1rem; overflow-wrap: anywhere; }
@media (max-width: 1023px) { .why { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 859px) {
  .up { margin-bottom: -12px; min-height: 44px; }
  .why, .now, .pad { padding: 16px; }
  .why h2 { font-size: 1.5rem; }
  .mem { margin: 0 -16px -16px; padding: 16px; }
  .pad .seg { display: flex; }
  .pad .seg button { flex: 1; padding-inline: 6px; }
  .facts div { grid-template-columns: 1fr; gap: 0; }
}
</style>
