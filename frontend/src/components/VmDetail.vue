<script setup lang="ts">
import { Unplug } from '@lucide/vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '#api'
import type { Point, RangeKey, Vm } from '@/api/types'
import { useFormat } from '@/lib/format'
import { useFleet } from '@/stores/fleet'
import { byAttention, stoppedOnPurpose, useNote, useVmState } from '@/lib/vm-state'
import AccessPanel from './AccessPanel.vue'
import AlertNotice from './AlertNotice.vue'
import { command } from '@/lib/command'
import CommandBox from './CommandBox.vue'
import ContainerTable from './ContainerTable.vue'
import HistoryChart from './HistoryChart.vue'
import IncidentPanel from './IncidentPanel.vue'
import KeyTag from './KeyTag.vue'
import PageHead from './PageHead.vue'
import UseMeter from './UseMeter.vue'

const props = defineProps<{ vm: Vm }>()
const { t } = useI18n()
const fleet = useFleet()
const note = useNote()
const { pct, pair, share, ago, time, date } = useFormat()
const offline = computed(() => props.vm.link === 'offline')
const stateOf = useVmState()
const state = computed(() => stateOf(props.vm))
const removed = computed(() => props.vm.containers.length - fleet.present(props.vm).length)
const problems = computed(() => fleet.stoppedIn(props.vm).filter((c) => !stoppedOnPurpose(c)))
const rows = computed(() => [...props.vm.containers].sort(byAttention))
const range = ref<RangeKey>('1h')
const ranges: RangeKey[] = ['1h', '24h', '7d', '90d']
const table = ref(false)
const past = ref<{ cpu: Point[]; ram: Point[] }>({ cpu: [], ram: [] })
async function load() {
  const asked = `${props.vm.id} ${range.value}`
  try {
    const got = await api.usage(props.vm.id, range.value)
    if (asked === `${props.vm.id} ${range.value}`) past.value = got
  } catch {
    // Keep what is shown. The page already says when the hub is away.
  }
}
watch([() => props.vm.id, range], load, { immediate: true })
const minute = setInterval(load, 60000)
onBeforeUnmount(() => clearInterval(minute))
/** The history ends with the last full minute, so the newest reading comes from the VM itself. */
const series = computed(() => {
  const add = (points: Point[], v: number) => (offline.value || !points.length ? points : [...points.filter((p) => p.t < props.vm.lastSeen), { t: props.vm.lastSeen, v }])
  return { cpu: add(past.value.cpu, props.vm.cpuPct), ram: add(past.value.ram, share(props.vm.ramUsedMb, props.vm.ramTotalMb)) }
})
const mark = computed(() => (problems.value[0] ? { at: problems.value[0].since, label: t('vm.stopMark', { name: problems.value[0].name }) } : null))
const colour = computed(() => `var(--tag-${props.vm.tag % 4})`)
</script>

<template>
  <div class="stack">
    <PageHead :title="vm.name">
      <template #before><KeyTag :tag="vm.tag" :height="40" /></template>
      <template #after>
        <p class="status">
          <b :class="state.tone">{{ state.text }}</b>
          <span class="mute">{{ t(offline ? 'vm.lastSeen' : 'vm.fresh', { when: ago(vm.lastSeen) }) }}</span>
        </p>
      </template>
    </PageHead>

    <section v-if="offline" class="offline">
      <div>
        <h2><Unplug :size="24" aria-hidden="true" />{{ t('vm.offlineTitle', { name: vm.name }) }}</h2>
        <p>{{ t('vm.offlineBody', { time: time(vm.lastSeen) }) }}</p>
      </div>
      <div>
        <h3>{{ t('vm.offlineSteps') }}</h3>
        <ol>
          <li>{{ t('vm.offline1') }}</li>
          <li>{{ t('vm.offline2') }}<CommandBox :text="command.list" :where="vm.name" /></li>
          <li>{{ t('vm.offline3') }}<CommandBox :text="command.restartAgent" :where="vm.name" /></li>
          <li>{{ t('vm.offlineMore') }} <RouterLink :to="{ path: '/guide', query: { vm: vm.id }, hash: '#silent' }">{{ t('guide.see') }}</RouterLink></li>
        </ol>
      </div>
    </section>

    <p v-if="vm.dockerDown && !offline" class="docker" role="status">{{ t('vm.dockerDown', { name: vm.name }) }}</p>

    <AlertNotice v-for="a in fleet.vmAlerts.filter((x) => x.vmId === vm.id && x.kind !== 'docker-down')" :key="a.id" :alert="a" />
    <IncidentPanel v-for="c in problems" :key="c.id" :vm="vm" :container="c" />

    <section class="panel strip" :aria-label="t('vm.systemTitle')">
      <div class="res">
        <div><h2>{{ t('common.cpu') }}</h2><UseMeter v-if="!offline" :label="t('vm.cpuUse')" :text="pct(vm.cpuPct)" :pct="vm.cpuPct" /><p v-else>{{ t('common.unknown') }}</p></div>
        <div><h2>{{ t('common.ram') }}</h2><UseMeter v-if="!offline" :label="t('vm.ramUse')" :text="pair(vm.ramUsedMb, vm.ramTotalMb)" :pct="share(vm.ramUsedMb, vm.ramTotalMb)" /><p v-else>{{ t('common.unknown') }}</p></div>
        <div><h2>{{ t('common.storage') }}</h2><UseMeter :label="t('common.storage')" :text="pair(vm.diskUsedMb, vm.diskTotalMb)" :pct="share(vm.diskUsedMb, vm.diskTotalMb)" :stale="offline" /><p v-if="offline" class="mute small">{{ t('common.oldData') }}, {{ date(vm.lastSeen) }}</p></div>
        <p class="mute small sys">{{ [t('vm.system', { os: vm.os, cores: vm.cores }, vm.cores), note(vm)].filter(Boolean).join('. ') }}.</p>
      </div>
      <AccessPanel :vm="vm" />
    </section>

    <section class="panel">
      <header class="bar"><h2>{{ t('common.containers') }}</h2><span class="mute">{{ t('container.count', fleet.present(vm).length) }}<template v-if="removed">, {{ t('container.removedCount', { n: removed }) }}</template></span></header>
      <ContainerTable :rows="rows" />
    </section>

    <section class="panel pad">
      <header class="bar flat">
        <h2>{{ t('vm.history') }}</h2>
        <div class="row">
          <button class="plain" @click="table = !table">{{ t(table ? 'vm.asChart' : 'vm.asTable') }}</button>
          <div class="seg" role="group" :aria-label="t('vm.range')"><button v-for="r in ranges" :key="r" :aria-pressed="range === r" @click="range = r">{{ t(`vm.r${r}`) }}</button></div>
        </div>
      </header>
      <div class="charts">
        <HistoryChart :title="t('vm.cpuUse')" :points="series.cpu" :colour="colour" :mark="mark" :table="table" :long="range !== '1h'" />
        <HistoryChart :title="t('vm.ramUse')" :points="series.ram" :colour="colour" :mark="mark" :table="table" :long="range !== '1h'" />
      </div>
    </section>

    <section class="panel pad under">
      <div>
        <h2>{{ t('vm.networksTitle') }}</h2>
        <p class="mute small">{{ t('vm.networkHelp') }}</p>
        <ul class="nets">
          <li v-for="n in vm.networks" :key="n.name"><b>{{ n.name }}</b><span class="mute">{{ n.driver === 'null' ? '' : n.driver }}</span><span>{{ n.containers ? t('vm.netContainers', n.containers) : t('vm.netUnused') }}</span></li>
        </ul>
      </div>
      <div>
        <h2>{{ t('vm.imagesTitle') }}</h2>
        <p class="mute small">{{ t('vm.imagesHelp') }}</p>
        <p class="count">{{ t('overview.images', vm.images) }}</p>
      </div>
    </section>
  </div>
</template>

<style scoped>
.status { display: flex; flex-wrap: wrap; gap: 0 12px; }
.good { color: var(--ok); }
.bad { color: var(--crit); }
.offline { display: grid; grid-template-columns: 1fr 1fr; gap: 32px; padding: 24px; border: 1px solid var(--edge); border-radius: 12px; background: var(--panel); }
.offline h2 { display: flex; align-items: center; gap: 12px; font-size: 1.625rem; }
.offline p { margin-top: 12px; max-width: 52ch; }
ol { list-style: decimal; padding-left: 22px; display: grid; gap: 10px; margin-top: 10px; }
ol .cmd { margin-top: 8px; }
.strip { display: grid; grid-template-columns: minmax(0, 1.7fr) minmax(280px, 1fr); overflow: hidden; }
.res { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 16px 32px; padding: 20px 24px; }
.res h2 { margin-bottom: 4px; color: var(--mute); font-size: 0.9375rem; font-weight: 600; }
.res :deep(.text) { font-size: 1.25rem; font-weight: 700; }
.sys { grid-column: 1 / -1; }
.bar { display: flex; align-items: center; justify-content: space-between; gap: 12px 16px; flex-wrap: wrap; padding: 16px; border-bottom: 1px solid var(--line); }
.bar.flat { padding: 0 0 16px; border: 0; }
.pad { padding: 20px 24px 24px; }
.charts { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 32px; }
.under { display: grid; grid-template-columns: minmax(0, 1.7fr) minmax(0, 1fr); gap: 32px; }
.nets { margin-top: 12px; }
.nets li { display: grid; grid-template-columns: minmax(0, 1.2fr) minmax(0, 0.8fr) minmax(0, 1.4fr); gap: 12px; padding: 10px 0; border-top: 1px solid var(--line); }
.nets b { overflow-wrap: anywhere; }
.count { margin-top: 12px; font-size: 1.25rem; font-weight: 700; }
@media (max-width: 1099px) { .strip, .offline { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 859px) {
  .offline, .pad { padding: 16px; }
  .offline { gap: 20px; }
  .res { grid-template-columns: minmax(0, 1fr); padding: 16px; gap: 14px; }
  .res > div { display: grid; grid-template-columns: 84px minmax(0, 1fr); align-items: center; gap: 12px; }
  .res h2 { margin: 0; }
  .res > div > p.small { grid-column: 2; }
  .res :deep(.text) { font-size: 1.0625rem; }
  .charts, .under { grid-template-columns: minmax(0, 1fr); gap: 24px; }
}
.docker { background: var(--warn-bg); border-radius: 12px; padding: 16px 20px; }
</style>
