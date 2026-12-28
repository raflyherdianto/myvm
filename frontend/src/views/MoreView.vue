<script setup lang="ts">
import { BookOpen, ChevronRight, LogOut, Plus, ScrollText, Settings } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { api } from '#api'
import KeyTag from '@/components/KeyTag.vue'
import PageHead from '@/components/PageHead.vue'
import { useFormat } from '@/lib/format'
import { useVmState } from '@/lib/vm-state'
import { useAccess } from '@/stores/access'
import { useFleet } from '@/stores/fleet'
import { useSession } from '@/stores/session'
const { t } = useI18n()
const fleet = useFleet()
const session = useSession()
const access = useAccess()
const stateOf = useVmState()
const { time } = useFormat()
</script>

<template>
  <div class="stack">
    <PageHead :title="t('nav.more')" />
    <ul class="panel menu">
      <li v-for="vm in fleet.vms" :key="vm.id"><RouterLink :to="`/vms/${vm.id}`"><KeyTag :tag="vm.tag" :height="30" /><span class="who">{{ vm.name }}<small>{{ access.loanFor(vm.id) ? t('access.openUntil', { time: time(access.loanFor(vm.id)!.until) }) : stateOf(vm).text }}</small></span><ChevronRight :size="18" aria-hidden="true" /></RouterLink></li>
      <li><RouterLink to="/vms/new"><span class="ic"><Plus :size="22" aria-hidden="true" /></span>{{ t('nav.addVm') }}<ChevronRight :size="18" aria-hidden="true" /></RouterLink></li>
    </ul>
    <ul class="panel menu">
      <li><RouterLink to="/audit"><span class="ic"><ScrollText :size="20" aria-hidden="true" /></span>{{ t('nav.audit') }}<ChevronRight :size="18" aria-hidden="true" /></RouterLink></li>
      <li><RouterLink to="/guide"><span class="ic"><BookOpen :size="20" aria-hidden="true" /></span>{{ t('nav.guide') }}<ChevronRight :size="18" aria-hidden="true" /></RouterLink></li>
      <li><RouterLink to="/settings"><span class="ic"><Settings :size="20" aria-hidden="true" /></span>{{ t('nav.settings') }}<ChevronRight :size="18" aria-hidden="true" /></RouterLink></li>
      <li><button @click="session.logout()"><span class="ic"><LogOut :size="20" aria-hidden="true" /></span>{{ t('nav.logout') }}</button></li>
    </ul>
    <div v-if="api.demo" class="situation"><component :is="api.demo.Switcher" /></div>
  </div>
</template>

<style scoped>
.menu li { border-top: 1px solid var(--line); }
.menu li:first-child { border-top: 0; }
.menu a, .menu button { display: flex; align-items: center; gap: 14px; width: 100%; min-height: 56px; padding: 8px 16px; background: none; border: 0; color: var(--ink); font-weight: 600; text-decoration: none; text-align: left; }
.menu svg:last-child:not(:first-child) { margin-left: auto; color: var(--mute); }
.ic { width: 24px; display: grid; place-items: center; }
.who small { display: block; font-size: 0.875rem; font-weight: 400; color: var(--mute); }
.situation { background: var(--rail); border-radius: 12px; padding: 16px; }
</style>
