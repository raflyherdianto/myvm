<script setup lang="ts">
import { Lock, LockOpen, SquareTerminal } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Vm } from '@/api/types'
import { useFormat } from '@/lib/format'
import { useAccess } from '@/stores/access'

const props = defineProps<{ vm: Vm }>()
const { t } = useI18n()
const { time } = useFormat()
const access = useAccess()
const loan = computed(() => access.loanFor(props.vm.id))
const fixed = computed(() => !access.allows(props.vm, 'control'))
</script>

<template>
  <div class="access" :class="{ open: loan }">
    <div>
      <h2><component :is="loan ? LockOpen : Lock" :size="18" aria-hidden="true" />{{ loan ? t('access.openTitle', { mode: t(`access.${loan.mode}`) }) : t(fixed ? 'access.monitorOnly' : 'access.monitor') }}</h2>
      <p class="small">{{ loan ? t('access.until', { time: time(loan.until) }) : fixed ? t('access.monitorOnlyHelp') : vm.link === 'offline' ? t('access.cannotOpen') : t('access.lockedPanel') }}</p>
    </div>
    <RouterLink v-if="fixed" class="allow" :to="{ path: '/guide', query: { vm: vm.id }, hash: '#mode' }">{{ t('access.allow') }}</RouterLink>
    <div v-if="vm.link === 'live' && !fixed" class="row">
      <button v-if="!loan" class="btn" @click="access.ask(vm)">{{ t('access.open') }}</button>
      <RouterLink v-if="access.allows(vm, 'terminal')" class="btn" :class="{ line: !loan }" :to="`/vms/${vm.id}/terminal`"><SquareTerminal :size="18" aria-hidden="true" />{{ t('terminal.openTerminal') }}</RouterLink>
    </div>
  </div>
</template>

<style scoped>
.access { display: grid; gap: 12px; align-content: space-between; padding: 20px 24px; background: var(--sunk); }
.access.open { background: var(--brass); color: var(--on-brass); }
h2 { font-size: 1.0625rem; display: flex; align-items: center; gap: 8px; }
p { margin-top: 4px; max-width: 44ch; }
.row { gap: 8px; }
.allow { justify-self: start; font-weight: 600; }
.open .btn { background: #10231e; color: #fff; }
@media (max-width: 859px) { .access { padding: 16px; } }
</style>
