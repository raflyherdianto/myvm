<script setup lang="ts">
import { Bell, BookOpen, Box, LayoutList, Plus, ScrollText, Settings } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { api } from '#api'
import { useAccess } from '@/stores/access'
import { useFleet } from '@/stores/fleet'
import { useFormat } from '@/lib/format'
import { useVmState } from '@/lib/vm-state'
import type { Vm } from '@/api/types'
import KeyTag from './KeyTag.vue'

const { t } = useI18n()
const fleet = useFleet()
const access = useAccess()
const { time } = useFormat()
const stateOf = useVmState()
const links = [
  { to: '/', key: 'overview', icon: LayoutList },
  { to: '/containers', key: 'containers', icon: Box },
  { to: '/alerts', key: 'alerts', icon: Bell },
  { to: '/audit', key: 'audit', icon: ScrollText },
  { to: '/guide', key: 'guide', icon: BookOpen },
  { to: '/settings', key: 'settings', icon: Settings },
] as const

function line(vm: Vm) {
  const loan = access.loanFor(vm.id)
  return loan ? t('access.openUntil', { time: time(loan.until) }) : stateOf(vm).text
}
</script>

<template>
  <aside class="rail">
    <RouterLink to="/" class="logo">MyVM</RouterLink>
    <nav :aria-label="t('nav.main')">
      <RouterLink v-for="l in links" :key="l.key" :to="l.to" class="link">
        <component :is="l.icon" :size="18" :stroke-width="2" aria-hidden="true" />
        <span>{{ t(`nav.${l.key}`) }}</span>
        <b v-if="l.key === 'alerts' && fleet.activeAlerts.length">{{ fleet.activeAlerts.length }}</b>
      </RouterLink>
    </nav>
    <section v-if="fleet.vms.length" class="board">
      <h2>{{ t('nav.yourVms') }}</h2>
      <ul>
        <li v-for="vm in fleet.vms" :key="vm.id">
          <RouterLink :to="`/vms/${vm.id}`" class="hook" :class="{ out: access.loanFor(vm.id) }">
            <span class="peg">
              <KeyTag v-if="access.loanFor(vm.id)" :tag="vm.tag" out />
              <KeyTag v-else :tag="vm.tag" hook :style="{ viewTransitionName: `tag-${vm.id}` }" />
            </span>
            <span class="who"><strong>{{ vm.name }}</strong><small>{{ line(vm) }}</small></span>
          </RouterLink>
        </li>
      </ul>
    </section>
    <RouterLink to="/vms/new" class="add"><Plus :size="18" aria-hidden="true" />{{ t('nav.addVm') }}</RouterLink>
    <component :is="api.demo.Switcher" v-if="api.demo" class="demo" />
  </aside>
</template>

<style scoped>
.rail { background: var(--rail); color: var(--on-rail); padding: 24px 16px 16px; display: flex; flex-direction: column; position: sticky; top: 0; height: 100dvh; overflow-y: auto; scrollbar-width: thin; scrollbar-color: var(--rail-line) transparent; }
.logo { color: inherit; text-decoration: none; font-size: 1.5rem; font-weight: 700; letter-spacing: -0.01em; line-height: 1; padding: 0 12px 24px; }
nav { display: grid; gap: 2px; }
.link { display: flex; align-items: center; gap: 12px; min-height: 40px; padding: 8px 12px; border-radius: 8px; color: var(--on-rail); font-weight: 500; text-decoration: none; }
.link:hover, .hook:hover { background: color-mix(in srgb, var(--rail-up) 60%, transparent); }
.link.router-link-active { background: var(--rail-up); font-weight: 700; }
.link[href='/'].router-link-active:not(.router-link-exact-active) { background: none; font-weight: 500; }
.link b { margin-left: auto; min-width: 24px; text-align: center; background: #b92a18; color: #fff; border-radius: 12px; padding: 0 8px; font-size: 0.875rem; line-height: 24px; }
.board { margin-top: 32px; }
.board h2 { font-size: 0.9375rem; font-weight: 600; color: var(--on-rail-mute); padding: 0 12px 8px; letter-spacing: 0; }
.board li { border-top: 1px solid var(--rail-line); }
.board li:last-child { border-bottom: 1px solid var(--rail-line); }
.hook { display: grid; grid-template-columns: 32px 1fr; gap: 14px; align-items: center; min-height: 64px; padding: 8px 12px; color: inherit; text-decoration: none; }
.hook.router-link-active { background: var(--rail-up); }
.who { min-width: 0; }
.who strong { display: block; font-size: 1.0625rem; line-height: 1.3; overflow: hidden; text-overflow: ellipsis; }
.who small { display: block; font-size: 0.875rem; line-height: 1.4; color: var(--on-rail-mute); }
.hook.out small { color: var(--brass); }
.add { display: flex; align-items: center; justify-content: center; gap: 8px; margin-top: 16px; min-height: 40px; border: 1px solid #5d8d80; border-radius: 8px; color: inherit; font-weight: 600; text-decoration: none; }
.add:hover { background: var(--rail-up); }
.demo { margin-top: auto; padding-top: 24px; }
</style>
