<script setup lang="ts">
import { Unplug } from '@lucide/vue'
import { useMediaQuery } from '@/lib/media'
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import AppRail from '@/components/AppRail.vue'
import BottomNav from '@/components/BottomNav.vue'
import ServerDown from '@/components/ServerDown.vue'
import UnlockDialog from '@/components/UnlockDialog.vue'
import { useAccess } from '@/stores/access'
import { useFleet } from '@/stores/fleet'
import { usePrefs } from '@/stores/prefs'
import { useSession } from '@/stores/session'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const access = useAccess()
const fleet = useFleet()
const session = useSession()
usePrefs() // applies light or dark to every page
const narrow = useMediaQuery('(max-width: 859px)')
const bare = computed(() => route.meta.bare === true)

watch(() => session.state, (state) => {
  if (state === 'in') fleet.open(() => session.check())
  if (state !== 'out') return
  fleet.close()
  access.forget()
  if (route.name !== 'login') void router.push('/login')
}, { immediate: true })
</script>

<template>
  <ServerDown v-if="session.state === 'unreachable'" />
  <RouterView v-else-if="bare" />
  <div v-else class="shell" :class="{ narrow }">
    <a class="skip" href="#main">{{ t('nav.skip') }}</a>
    <AppRail v-if="!narrow" />
    <main id="main" tabindex="-1">
      <p v-if="fleet.state === 'lost'" class="lost" role="status"><Unplug :size="20" aria-hidden="true" />{{ t('server.lost') }}</p>
      <p v-if="fleet.state === 'loading'" class="wait mute" role="status">{{ t('server.loading') }}</p>
      <RouterView v-else :key="route.path" />
    </main>
    <BottomNav v-if="narrow" />
    <UnlockDialog />
    <div class="toast" role="status"><p v-if="access.notice">{{ t(`access.${access.notice.key}`, { vm: access.notice.vm }) }}</p></div>
  </div>
</template>

<style scoped>
.shell { display: grid; grid-template-columns: 264px minmax(0, 1fr); min-height: 100dvh; }
.shell.narrow { grid-template-columns: minmax(0, 1fr); }
main { position: relative; padding: 24px 32px 64px; outline: none; display: grid; gap: 24px; align-content: start; grid-template-columns: minmax(0, 1fr); max-width: 1440px; }
.narrow main { padding: 16px 16px calc(96px + env(safe-area-inset-bottom)); gap: 16px; }
.lost { display: flex; align-items: center; gap: 12px; background: var(--warn-bg); color: var(--ink); border-radius: 12px; padding: 12px 16px; font-weight: 600; }
.lost svg { color: var(--warn); }
/* Usually the data is there before anyone can read this. */
.wait { animation: appear 1ms 400ms both; }
@keyframes appear { from { visibility: hidden; } }
.skip { position: fixed; top: 8px; left: 8px; z-index: 30; background: var(--ink); color: var(--floor); padding: 10px 16px; border-radius: 8px; font-weight: 600; transform: translateY(-200%); }
.skip:focus { transform: none; }
.toast { position: fixed; left: 50%; bottom: 24px; transform: translateX(-50%); z-index: 20; }
.narrow .toast { bottom: calc(88px + env(safe-area-inset-bottom)); width: max-content; max-width: calc(100vw - 32px); }
.toast p { background: var(--ink); color: var(--floor); padding: 10px 18px; border-radius: 8px; font-weight: 600; box-shadow: 0 8px 24px rgb(6 20 16 / 0.3); }
</style>
