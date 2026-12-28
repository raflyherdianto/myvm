<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Container, Vm } from '@/api/types'
import { useFormat } from '@/lib/format'
import ContainerActions from './ContainerActions.vue'

const props = defineProps<{ vm: Vm; container: Container }>()
const { t } = useI18n()
const { size, time, ago, clock } = useFormat()
const stop = computed(() => props.container.stop)
const last = computed(() => stop.value?.tail ?? [])
</script>

<template>
  <section v-if="stop" class="incident" :aria-label="t(`stop.${stop.reason}.title`, { name: container.name })">
    <div class="why">
      <h2>{{ t(`stop.${stop.reason}.title`, { name: container.name }) }}</h2>
      <p>{{ stop.reason === 'oom' && !container.ramLimitMb ? t('stop.oom.bodyVm') : t(`stop.${stop.reason}.body`, { limit: size(container.ramLimitMb ?? 0) }) }}</p>
      <dl>
        <div><dt>{{ t('common.vm') }}</dt><dd>{{ vm.name }}</dd></div>
        <div><dt>{{ t('stop.stoppedSince') }}</dt><dd>{{ time(stop.at) }}, {{ ago(stop.at) }}</dd></div>
        <div><dt>{{ t('stop.exitCode') }}</dt><dd>{{ stop.exitCode }}</dd></div>
      </dl>
      <div class="acts">
        <RouterLink class="btn" :to="`/vms/${vm.id}/containers/${container.name}`">{{ t('stop.seeWhy') }}</RouterLink>
        <ContainerActions :vm="vm" :container="container" compact />
      </div>
    </div>
    <div class="log">
      <h3>{{ t('log.last') }}</h3>
      <p v-for="(l, i) in last" :key="i" :class="l.level"><time>{{ clock(l.at) }}</time><span>{{ l.text }}</span></p>
      <p v-if="!last.length" class="kept">{{ t('log.empty') }}</p>
      <p v-else class="kept">{{ t('log.kept') }}</p>
    </div>
  </section>
</template>

<style scoped>
.incident { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); border-radius: 12px; overflow: hidden; border: 1px solid var(--crit-line); background: var(--crit-bg); }
.why { padding: 24px; display: flex; flex-direction: column; }
h2 { font-size: 2rem; line-height: 1.22; letter-spacing: -0.015em; color: var(--crit-ink); }
.why > p { margin-top: 12px; max-width: 48ch; }
dl { display: flex; flex-wrap: wrap; gap: 12px 32px; margin-top: 16px; }
dt { font-size: 0.9375rem; color: var(--crit-mute); }
dd { font-size: 1.0625rem; font-weight: 700; }
.acts { display: flex; flex-wrap: wrap; gap: 12px; margin-top: 24px; }
.log { background: var(--log); color: var(--log-ink); padding: 24px; font: 400 0.875rem/1.7 var(--mono); min-width: 0; }
.log h3 { font: 600 0.9375rem/1.5 var(--sans); color: #d9bdb4; margin-bottom: 8px; }
.log p { display: grid; grid-template-columns: 8ch 1fr; gap: 14px; overflow-wrap: anywhere; }
time { color: var(--log-mute); }
.warn { color: var(--log-warn); }
.error { color: var(--log-err); font-weight: 600; }
.log .kept { display: block; font: 400 0.875rem/1.5 var(--sans); color: #d9bdb4; margin-top: 12px; }
@media (max-width: 1099px) { .incident { grid-template-columns: 1fr; } }
@media (max-width: 859px) {
  .why, .log { padding: 20px 16px; }
  h2 { font-size: 1.625rem; }
  dl { gap: 10px 24px; }
  .acts { display: grid; }
  .acts :deep(.btn) { width: 100%; }
  .log p { grid-template-columns: 1fr; gap: 0; padding-bottom: 4px; }
  time { font-size: 0.8125rem; line-height: 1.4; }
  .log p:nth-last-of-type(n + 6) { display: none; }
}
</style>
