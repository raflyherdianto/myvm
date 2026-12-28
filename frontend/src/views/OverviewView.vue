<script setup lang="ts">
import { CircleCheck, CircleStop, Search, Unplug } from '@lucide/vue'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AlertNotice from '@/components/AlertNotice.vue'
import IncidentPanel from '@/components/IncidentPanel.vue'
import KeyTag from '@/components/KeyTag.vue'
import PageHead from '@/components/PageHead.vue'
import UseMeter from '@/components/UseMeter.vue'
import VmDetail from '@/components/VmDetail.vue'
import { auditText } from '@/lib/audit'
import { midSentence, useFormat } from '@/lib/format'
import { stoppedOnPurpose, switchedOff, useNote, useVmState } from '@/lib/vm-state'
import { useAccess } from '@/stores/access'
import { useFleet } from '@/stores/fleet'

const { t } = useI18n()
const router = useRouter()
const fleet = useFleet()
const access = useAccess()
const note = useNote()
const { pct, pair, share, ago, time, moment } = useFormat()
onMounted(fleet.refresh)
const query = ref('')

const broken = computed(() =>
  fleet.vms.flatMap((vm) => fleet.stoppedIn(vm).filter((c) => !stoppedOnPurpose(c)).map((container) => ({ vm, container }))))
const paused = computed(() => fleet.vms.flatMap((v) => v.containers).filter(switchedOff))
const stateOf = useVmState()
const offline = computed(() => fleet.vms.filter((v) => v.link === 'offline'))
const count = computed(() => broken.value.length + offline.value.length + fleet.vmAlerts.length)
const running = computed(() => fleet.vms.flatMap(fleet.runningIn).length)
/** Finished jobs can be many, and none of them needs attention. */
const PAUSED = 5
const recent = computed(() => [...fleet.audit].sort((a, b) => b.at - a.at).slice(0, 4))
const find = () => router.push({ path: '/containers', query: { q: query.value } })
</script>

<template>
  <VmDetail v-if="fleet.vms.length === 1" :vm="fleet.vms[0]" />

  <div v-else-if="!fleet.vms.length" class="stack">
    <PageHead :title="t('add.firstTitle')" />
    <section class="first">
      <div class="hooks" role="img" :aria-label="t('overview.emptyHooks')"><KeyTag v-for="n in 4" :key="n" :tag="0" :height="72" out idle /></div>
      <div class="intro">
        <p class="lead">{{ t('add.firstBody') }}</p>
        <p class="mute">{{ t('add.firstHint') }}</p>
        <RouterLink class="btn" to="/vms/new">{{ t('nav.addVm') }}</RouterLink>
      </div>
    </section>
  </div>

  <div v-else class="stack">
    <PageHead :title="count ? t('overview.problems', count) : paused.length ? t('overview.calmPaused', paused.length) : t('overview.calm')">
      <form class="find" role="search" @submit.prevent="find">
        <Search :size="18" aria-hidden="true" />
        <input v-model="query" class="input" type="search" :placeholder="t('overview.findPlaceholder')" :aria-label="t('overview.findPlaceholder')" />
      </form>
    </PageHead>

    <IncidentPanel v-for="b in broken" :key="b.container.id" :vm="b.vm" :container="b.container" />
    <RouterLink v-for="vm in offline" :key="vm.id" class="notice panel" :to="`/vms/${vm.id}`">
      <Unplug :size="22" aria-hidden="true" />
      <span><b>{{ t('overview.alsoOffline', { name: vm.name }) }}</b> <span class="mute">{{ t('vm.lastSeen', { when: ago(vm.lastSeen) }) }}</span></span>
      <span class="go">{{ t('overview.seeSteps') }}</span>
    </RouterLink>
    <AlertNotice v-for="a in fleet.vmAlerts" :key="a.id" :alert="a" :to="`/vms/${a.vmId}`" />
    <ul v-if="paused.length" class="panel paused">
      <li v-for="c in paused.slice(0, PAUSED)" :key="c.id"><CircleStop :size="20" aria-hidden="true" /><span><RouterLink :to="`/vms/${c.vmId}/containers/${c.name}`">{{ c.name }}</RouterLink> {{ midSentence(c.stop ? t(`stop.${c.stop.reason}.short`) : t('container.states.exited')) }}, {{ c.vmId }}, {{ ago(c.since) }}</span></li>
      <li v-if="paused.length > PAUSED"><RouterLink :to="{ path: '/containers', query: { state: 'exited' } }">{{ t('overview.more', paused.length - PAUSED) }}</RouterLink></li>
    </ul>
    <p v-else-if="!count" class="calm panel">
      <CircleCheck :size="24" aria-hidden="true" />
      {{ fleet.pastAlerts.length ? t('overview.calmBody', { vms: fleet.vms.length, n: running, when: ago(fleet.pastAlerts[0].at) }) : t('overview.calmBodyFirst') }}
    </p>

    <section class="panel fleet">
      <table class="table vms" role="table" :aria-label="t('nav.yourVms')">
        <thead role="rowgroup">
          <tr role="row">
            <th v-for="k in ['vm', 'status', 'cpu', 'ram', 'storage', 'containers', 'access']" :key="k" scope="col" role="columnheader">{{ t(`common.${k}`) }}</th>
          </tr>
        </thead>
        <tbody role="rowgroup">
          <tr v-for="vm in fleet.vms" :key="vm.id" role="row">
            <td role="cell" class="who"><div class="pair"><KeyTag :tag="vm.tag" /><div><RouterLink :to="`/vms/${vm.id}`">{{ vm.name }}</RouterLink><small v-if="note(vm)">{{ note(vm) }}</small></div></div></td>
            <td role="cell" class="st">
              <b :class="stateOf(vm).tone">{{ stateOf(vm).text }}</b>
              <small>{{ t(vm.link === 'offline' ? 'vm.lastSeen' : 'vm.fresh', { when: ago(vm.lastSeen) }) }}</small>
            </td>
            <td role="cell" class="use"><span class="cap">{{ t('common.cpu') }}</span><UseMeter v-if="vm.link === 'live'" :label="t('vm.cpuUse')" :text="pct(vm.cpuPct)" :pct="vm.cpuPct" /><span v-else class="mute">{{ t('common.unknown') }}</span></td>
            <td role="cell" class="use"><span class="cap">{{ t('common.ram') }}</span><UseMeter v-if="vm.link === 'live'" :label="t('vm.ramUse')" :text="pair(vm.ramUsedMb, vm.ramTotalMb)" :pct="share(vm.ramUsedMb, vm.ramTotalMb)" /><span v-else class="mute">{{ t('common.unknown') }}</span></td>
            <td role="cell" class="use"><span class="cap">{{ t('common.storage') }}</span><UseMeter v-if="vm.link === 'live'" :label="t('common.storage')" :text="pair(vm.diskUsedMb, vm.diskTotalMb)" :pct="share(vm.diskUsedMb, vm.diskTotalMb)" /><span v-else class="mute">{{ pair(vm.diskUsedMb, vm.diskTotalMb) }}<small>{{ t('common.oldData') }}, {{ time(vm.lastSeen) }}</small></span></td>
            <td role="cell" class="cnt">
              <span v-if="vm.link === 'offline' || vm.dockerDown" class="mute">{{ t('overview.lastSeenCount', { n: fleet.present(vm).length }) }}</span>
              <span v-else>{{ t('overview.running', { n: fleet.runningIn(vm).length }) }}<template v-if="fleet.stoppedIn(vm).length">, {{ t('overview.stopped', { n: fleet.stoppedIn(vm).length }) }}</template></span>
              <small>{{ t('overview.images', vm.images) }}, {{ t('overview.networks', vm.networks.length) }}</small>
            </td>
            <td role="cell" class="acc"><b>{{ t(`access.${access.loanFor(vm.id)?.mode ?? 'monitor'}`) }}</b><small>{{ access.loanFor(vm.id) ? t('access.until', { time: time(access.loanFor(vm.id)!.until) }) : !access.allows(vm, 'control') ? t('access.highest') : vm.link === 'offline' ? t('access.cannotOpen') : t('access.locked') }}</small></td>
          </tr>
        </tbody>
      </table>
    </section>

    <section class="recent">
      <h2>{{ t('overview.recent') }}</h2>
      <ul>
        <li v-for="a in recent" :key="a.id"><time class="mute">{{ moment(a.at) }}</time><span>{{ t(auditText(a), { subject: a.subject }) }}</span><span class="mute">{{ a.vm }}</span></li>
      </ul>
      <RouterLink to="/audit">{{ t('overview.seeAudit') }}</RouterLink>
    </section>
  </div>
</template>

<style scoped>
.find { position: relative; width: 260px; }
.find svg { position: absolute; left: 12px; top: 11px; color: var(--mute); }
.find .input { padding-left: 38px; }
.notice { display: flex; align-items: center; gap: 14px; padding: 14px 20px; color: inherit; text-decoration: none; }
.notice .go { margin-left: auto; color: var(--link); font-weight: 600; text-decoration: underline; text-underline-offset: 0.2em; }
.calm { display: flex; align-items: center; gap: 14px; padding: 18px 20px; font-size: 1.0625rem; }
.paused li { display: flex; align-items: center; gap: 14px; padding: 12px 20px; border-top: 1px solid var(--line); }
.paused li:first-child { border-top: 0; }
.paused svg { color: var(--mute); flex: none; }
.calm svg { color: var(--ok); }
.fleet { container-type: inline-size; }
.vms { table-layout: fixed; }
.vms td { height: 80px; }
.vms th:nth-child(1) { width: 18%; }
.vms th:nth-child(2) { width: 17%; }
.vms th:nth-child(6) { width: 19%; }
.vms small { display: block; font-size: 0.875rem; line-height: 1.43; color: var(--mute); }
.pair { display: flex; align-items: center; gap: 14px; }
.who a { font-size: 1.125rem; font-weight: 700; color: var(--ink); text-decoration: none; overflow-wrap: anywhere; }
.who a::after { content: ''; position: absolute; inset: 0; }
.vms tbody tr { position: relative; }
.vms tbody tr:hover { background: color-mix(in srgb, var(--sunk) 55%, transparent); }
.vms tbody tr:hover .who a { text-decoration: underline; }
.good { color: var(--ok); }
.bad { color: var(--crit); }
.cap { display: none; }
.recent h2 { font-size: 1.0625rem; }
.recent ul { margin: 8px 0 12px; }
.recent li { display: grid; grid-template-columns: 130px minmax(0, 260px) 1fr; gap: 16px; padding: 6px 0; }
.first { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.2fr); border-radius: 12px; overflow: hidden; background: var(--panel); }
.hooks { display: flex; align-items: center; justify-content: space-evenly; background: var(--rail); min-height: 300px; }
.intro { padding: 40px; display: grid; gap: 16px; align-content: center; justify-items: start; }
.lead { font-size: 1.25rem; line-height: 1.5; max-width: 44ch; }
@container (max-width: 859px) {
  .vms, .vms tbody { display: block; }
  thead { position: absolute; clip-path: inset(50%); height: 1px; overflow: hidden; }
  .vms tr { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 3fr) minmax(0, 3fr); gap: 12px 16px; padding: 16px; border-bottom: 1px solid var(--line); }
  .vms tr:last-child { border-bottom: 0; }
  .vms td { padding: 0; border: 0; height: auto; }
  .who { grid-column: 1 / 3; }
  .st { grid-column: 3; text-align: right; }
  .vms tr .cnt { grid-column: 1 / 3; font-size: 0.9375rem; }
  .acc { text-align: right; font-size: 0.9375rem; }
  .cap { display: block; font-size: 0.875rem; color: var(--mute); }
  .use { font-size: 0.9375rem; }
}
@container (max-width: 420px) {
  .vms tr .who, .vms tr .st { grid-column: 1 / -1; }
  .st { display: flex; flex-wrap: wrap; gap: 0 10px; align-items: baseline; text-align: left; }
}
@media (max-width: 859px) {
  .find { display: none; }
  .notice { flex-wrap: wrap; padding: 14px 16px; }
  .notice span:nth-of-type(1) { flex: 1; }
  .notice .go { flex-basis: 100%; margin-left: 36px; }
  .recent li { grid-template-columns: 104px 1fr auto; gap: 10px; }
  .first { grid-template-columns: 1fr; }
  .hooks { min-height: 150px; }
  .intro { padding: 24px 16px; }
  .lead { font-size: 1.125rem; }
}
</style>
