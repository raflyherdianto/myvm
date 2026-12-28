<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useAccess } from '@/stores/access'
import { useFleet } from '@/stores/fleet'
import { useFormat } from '@/lib/format'
import KeyTag from './KeyTag.vue'

const { t } = useI18n()
const access = useAccess()
const fleet = useFleet()
const { countdown } = useFormat()
</script>

<template>
  <ul v-if="access.loans.length" class="loans">
    <li v-for="l in access.loans" :key="l.vmId">
      <KeyTag :tag="fleet.vmById(l.vmId)?.tag ?? 0" :height="30" :style="{ viewTransitionName: `tag-${l.vmId}` }" />
      <RouterLink :to="`/vms/${l.vmId}`">{{ t('access.isOpen', { vm: l.vmId }) }}</RouterLink>
      <span class="left" :class="{ soon: l.until - fleet.now < 120000 }">
        <span class="sr">{{ t('access.timeLeft', { time: '' }) }}</span>{{ countdown(l.until - fleet.now) }}
      </span>
      <button v-if="l.until - fleet.now < 120000 && fleet.vmById(l.vmId)" @click="access.ask(fleet.vmById(l.vmId)!, l.mode)">{{ t('access.extend') }}</button>
      <button @click="access.close(l.vmId)">{{ t('access.lock') }}</button>
    </li>
  </ul>
</template>

<style scoped>
.loans { display: flex; flex-wrap: wrap; gap: 8px; justify-content: flex-end; }
li { display: flex; align-items: center; gap: 10px; min-height: 40px; padding: 4px 5px 4px 12px; background: var(--brass); color: var(--on-brass); border-radius: 8px; }
a { color: inherit; font-weight: 600; text-decoration: none; }
a:hover { text-decoration: underline; }
.left { font-weight: 700; font-size: 1.125rem; min-width: 3.4em; text-align: right; }
.left.soon { text-decoration: underline 3px; text-underline-offset: 0.2em; }
button { background: #10231e; color: #fff; border: 0; border-radius: 6px; min-height: 30px; padding: 3px 11px; font-size: 0.875rem; font-weight: 600; }
button:hover { background: #28463d; }
@media (max-width: 859px) {
  .loans { position: sticky; top: 8px; z-index: 5; display: grid; justify-content: stretch; }
  li { box-shadow: 0 4px 14px rgb(16 35 30 / 0.2); }
  .left { margin-left: auto; }
  button { min-height: 36px; }
}
</style>
