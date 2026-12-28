<script setup lang="ts">
import { Bell, Box, Ellipsis, LayoutList } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { useFleet } from '@/stores/fleet'
const { t } = useI18n()
const fleet = useFleet()
const items = [
  { to: '/', key: 'overview', icon: LayoutList },
  { to: '/containers', key: 'containers', icon: Box },
  { to: '/alerts', key: 'alerts', icon: Bell },
  { to: '/more', key: 'more', icon: Ellipsis },
] as const
</script>

<template>
  <nav class="bottom rail" :aria-label="t('nav.main')">
    <RouterLink v-for="i in items" :key="i.key" :to="i.to" :class="{ home: i.to === '/' }">
      <span class="ico"><component :is="i.icon" :size="22" aria-hidden="true" /><b v-if="i.key === 'alerts' && fleet.activeAlerts.length">{{ fleet.activeAlerts.length }}</b></span>
      {{ t(`nav.${i.key}`) }}
    </RouterLink>
  </nav>
</template>

<style scoped>
.bottom { position: fixed; inset: auto 0 0; z-index: 10; display: grid; grid-template-columns: repeat(4, 1fr); background: var(--rail); padding: 6px 8px calc(6px + env(safe-area-inset-bottom)); }
a { display: grid; justify-items: center; gap: 2px; padding: 6px 2px; border-radius: 8px; color: var(--on-rail-mute); font-size: 0.8125rem; font-weight: 600; line-height: 1.3; text-decoration: none; }
a.router-link-active { color: #fff; background: var(--rail-up); }
a.home.router-link-active:not(.router-link-exact-active) { color: var(--on-rail-mute); background: none; }
.ico { position: relative; }
b { position: absolute; top: -6px; left: 14px; min-width: 18px; height: 18px; padding: 0 5px; border-radius: 9px; background: #b92a18; color: #fff; font-size: 0.75rem; line-height: 18px; text-align: center; }
</style>
