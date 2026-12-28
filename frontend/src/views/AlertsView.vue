<script setup lang="ts">
import { CircleCheck } from '@lucide/vue'
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '#api'
import type { Alert } from '@/api/types'
import PageHead from '@/components/PageHead.vue'
import { alertIcons } from '@/lib/alert-icons'
import { useFormat } from '@/lib/format'
import { useFleet } from '@/stores/fleet'

const { t } = useI18n()
const fleet = useFleet()
const { ago, date, span } = useFormat()
/** Without Telegram or a webhook, nobody is told about a problem. */
const silent = ref(false)
onMounted(async () => {
  void fleet.refresh()
  const s = await api.settings().catch(() => null)
  silent.value = s !== null && !s.telegramOn && !s.webhookOn
})
const link = (a: Alert) => (a.containerId ? `/vms/${a.vmId}/containers/${a.subject}` : `/vms/${a.vmId}`)
const title = (a: Alert) => t(`alerts.kinds.${a.kind}`, { subject: a.subject, value: Math.round(a.value ?? 0) })
const why = (a: Alert) => [a.reason && t(`stop.${a.reason}.short`), a.note && t(`alerts.${a.note}`), a.containerId && a.vmId].filter(Boolean).join(', ')
</script>

<template>
  <div class="stack">
    <PageHead :title="t('nav.alerts')"><RouterLink class="btn line" to="/settings#alerts">{{ t('alerts.setup') }}</RouterLink></PageHead>
    <p v-if="silent" class="silent">{{ t('alerts.silent') }} <RouterLink to="/settings#alerts">{{ t('alerts.setUp') }}</RouterLink></p>
    <section>
      <h2>{{ t('alerts.active') }}</h2>
      <div v-if="!fleet.activeAlerts.length" class="panel none"><CircleCheck :size="24" aria-hidden="true" /><div><b>{{ t('alerts.noneActive') }}</b><p v-if="!silent" class="mute">{{ t('alerts.noneActiveBody') }}</p></div></div>
      <ul v-else class="hot">
        <li v-for="a in fleet.activeAlerts" :key="a.id" :class="a.kind">
          <component :is="alertIcons[a.kind]" :size="24" aria-hidden="true" />
          <div><RouterLink :to="link(a)">{{ title(a) }}</RouterLink><p>{{ [why(a), ago(a.at)].filter(Boolean).join(', ') }}</p></div>
          <span v-if="a.failedTo.length" class="to bad">{{ t('alerts.failed', { to: a.failedTo.join(', ') }) }}</span>
          <span v-else-if="a.sentTo.length" class="to">{{ t('alerts.sent', { to: a.sentTo.join(', ') }) }}</span>
        </li>
      </ul>
    </section>
    <section>
      <h2>{{ t('alerts.past') }}</h2>
      <p v-if="!fleet.pastAlerts.length" class="mute">{{ t('alerts.nonePast') }}</p>
      <ul v-else class="panel cold">
        <li v-for="a in fleet.pastAlerts" :key="a.id">
          <component :is="alertIcons[a.kind]" :size="20" aria-hidden="true" />
          <div><RouterLink :to="link(a)">{{ title(a) }}</RouterLink><p v-if="why(a)" class="mute">{{ why(a) }}</p></div>
          <span class="mute">{{ date(a.at) }}</span>
          <span class="mute">{{ t('alerts.lasted', { time: span((a.resolvedAt ?? a.at) - a.at) }) }}</span>
        </li>
      </ul>
    </section>
  </div>
</template>

<style scoped>
section h2 { margin-bottom: 12px; }
.none { display: flex; gap: 14px; padding: 20px; }
.none svg { color: var(--ok); }
.hot { display: grid; gap: 12px; }
.hot li { position: relative; display: flex; align-items: flex-start; gap: 16px; padding: 18px 20px; border-radius: 12px; background: var(--panel); border: 1px solid var(--edge); }
.hot li.container-stopped { background: var(--crit-bg); border-color: var(--crit-line); color: var(--crit-ink); }
.hot a { font-size: 1.25rem; font-weight: 700; color: inherit; text-decoration: none; }
.hot a::after, .cold a::after { content: ''; position: absolute; inset: 0; }
.hot li:hover a, .cold li:hover a { text-decoration: underline; }
.to { margin-left: auto; font-size: 0.9375rem; }
.to.bad { font-weight: 600; }
.silent { background: var(--warn-bg); border-radius: 12px; padding: 14px 20px; }
.cold p { font-size: 0.9375rem; }
.cold li { position: relative; display: grid; grid-template-columns: 20px minmax(0, 1.5fr) minmax(0, 1fr) minmax(0, 1fr); align-items: center; gap: 16px; padding: 14px 20px; border-top: 1px solid var(--line); }
.cold li:first-child { border-top: 0; }
.cold svg { color: var(--mute); }
.cold a { font-weight: 600; color: var(--ink); text-decoration: none; }
@media (max-width: 859px) {
  .hot li { flex-wrap: wrap; padding: 16px; gap: 6px 14px; }
  .hot li > div { flex: 1; min-width: 0; }
  .hot a { font-size: 1.125rem; }
  .to { margin-left: 38px; flex-basis: 100%; }
  .cold li { grid-template-columns: 20px 1fr; gap: 2px 12px; padding: 14px 16px; }
  .silent { padding: 14px 16px; }
  .cold li > span { grid-column: 2; font-size: 0.9375rem; }
}
</style>
