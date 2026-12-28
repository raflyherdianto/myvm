<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Alert } from '@/api/types'
import { alertIcons } from '@/lib/alert-icons'
import { useFormat } from '@/lib/format'

/** A problem of a VM itself, in one line. With "to" the line leads to the VM. */
defineProps<{ alert: Alert; to?: string }>()
const { t } = useI18n()
const { ago } = useFormat()
</script>

<template>
  <component :is="to ? 'RouterLink' : 'p'" class="notice panel" :to="to">
    <component :is="alertIcons[alert.kind]" :size="22" aria-hidden="true" />
    <span class="what"><b>{{ t(`alerts.kinds.${alert.kind}`, { subject: alert.subject, value: Math.round(alert.value ?? 0) }) }}</b> <span class="mute">{{ ago(alert.at) }}</span></span>
    <span v-if="to" class="go">{{ t('overview.seeVm') }}</span>
  </component>
</template>

<style scoped>
.notice { display: flex; align-items: center; gap: 14px; padding: 14px 20px; color: inherit; text-decoration: none; }
.go { margin-left: auto; color: var(--link); font-weight: 600; text-decoration: underline; text-underline-offset: 0.2em; }
@media (max-width: 859px) {
  .notice { flex-wrap: wrap; padding: 14px 16px; }
  .what { flex: 1; }
  .go { flex-basis: 100%; margin-left: 36px; }
}
</style>
