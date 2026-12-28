<script setup lang="ts">
import { ShieldCheck } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import type { Container } from '@/api/types'
import { useFormat } from '@/lib/format'
import { useSince } from '@/lib/since'
import { stoppedOnPurpose } from '@/lib/vm-state'
import { useFleet } from '@/stores/fleet'
import KeyTag from './KeyTag.vue'
import StateLabel from './StateLabel.vue'

defineProps<{ rows: Container[]; showVm?: boolean }>()
const { t } = useI18n()
const { pct, size } = useFormat()
const since = useSince()
const fleet = useFleet()
const live = (c: Container) => c.state === 'running'
</script>

<template>
  <div class="hold">
  <table class="table list" role="table" :class="{ wide: showVm }">
    <thead role="rowgroup">
      <tr role="row">
        <th scope="col" role="columnheader">{{ t('common.container') }}</th>
        <th v-if="showVm" scope="col" role="columnheader">{{ t('common.vm') }}</th>
        <th scope="col" role="columnheader">{{ t('common.status') }}</th>
        <th scope="col" role="columnheader" class="num">{{ t('common.cpu') }}</th>
        <th scope="col" role="columnheader">{{ t('common.ram') }}</th>
      </tr>
    </thead>
    <tbody role="rowgroup">
      <tr v-for="c in rows" :key="c.id" role="row" :class="[c.state, { chosen: stoppedOnPurpose(c) }]">
        <td role="cell" class="name">
          <div class="title">
          <RouterLink :to="`/vms/${c.vmId}/containers/${c.name}`">{{ c.name }}</RouterLink>
          <span v-if="c.protectedAs" class="guard"><ShieldCheck :size="16" aria-hidden="true" />{{ t('container.protected') }}</span>
          </div>
          <small>{{ c.image }}</small>
        </td>
        <td v-if="showVm" role="cell" class="vm"><span><KeyTag :tag="fleet.vmById(c.vmId)?.tag ?? 0" :height="26" />{{ c.vmId }}</span></td>
        <td role="cell" class="state"><StateLabel :state="c.state" :chosen="stoppedOnPurpose(c)" /><small>{{ [c.stop && t(`stop.${c.stop.reason}.short`), since(c)].filter(Boolean).join(', ') }}</small></td>
        <td role="cell" class="num cpu"><span class="cap">{{ t('common.cpu') }}</span>{{ live(c) ? pct(c.cpuPct) : '' }}</td>
        <td role="cell" class="ram"><template v-if="live(c)"><span class="cap">{{ t('common.ram') }}</span>{{ size(c.ramMb) }}<small>{{ c.ramLimitMb ? t('container.limit', { v: size(c.ramLimitMb) }) : t('container.noLimit') }}</small></template></td>
      </tr>
    </tbody>
  </table>
  </div>
</template>

<style scoped>
.hold { container-type: inline-size; }
.list { table-layout: fixed; }
.list th:first-child { width: 36%; }
.list.wide th:first-child { width: 32%; }
small { display: block; font-size: 0.875rem; line-height: 1.43; color: var(--mute); overflow-wrap: anywhere; }
.name a { font-weight: 700; color: var(--ink); text-decoration: none; }
.name a:hover { text-decoration: underline; }
.title { display: flex; flex-wrap: wrap; align-items: baseline; gap: 0 10px; }
.title a { overflow-wrap: anywhere; }
.guard { display: inline-flex; align-items: baseline; gap: 4px; font-size: 0.875rem; color: var(--mute); white-space: nowrap; }
.vm span { white-space: nowrap; display: inline-flex; align-items: center; gap: 8px; font-weight: 600; }
tbody tr { position: relative; }
tbody tr:hover { background: color-mix(in srgb, var(--sunk) 55%, transparent); }
tr.exited:not(.chosen) { background: color-mix(in srgb, var(--crit-bg) 60%, transparent); }
.guard svg { align-self: center; }
.name a::after { content: ''; position: absolute; inset: 0; }
.cap { display: none; }
@container (max-width: 719px) {
  .list, .list tbody { display: block; }
  thead { position: absolute; clip-path: inset(50%); height: 1px; overflow: hidden; }
  .list tr { display: grid; grid-template-columns: 1fr auto; gap: 2px 12px; padding: 14px 16px; border-bottom: 1px solid var(--line); }
  .list tr:last-child { border-bottom: 0; }
  .list td { padding: 0; border: 0; }
  .name { grid-column: 1; }
  .state { grid-column: 2; grid-row: 1; text-align: right; }
  .vm { grid-column: 1; font-size: 0.9375rem; margin-top: 4px; }
  .cpu, .ram { display: none; }
  .running .ram { display: block; grid-column: 2; text-align: right; font-size: 0.9375rem; align-self: center; }
  .running .ram small { display: none; }
  .ram .cap { display: inline; color: var(--mute); margin-right: 6px; }
}
</style>
