<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '#api'
import type { Settings } from '@/api/api'
import type { Device } from '@/api/types'
import AlertForm from '@/components/AlertForm.vue'
import CommandBox from '@/components/CommandBox.vue'
import HeartbeatForm from '@/components/HeartbeatForm.vue'
import PageHead from '@/components/PageHead.vue'
import { locales, setLocale } from '@/i18n'
import { useFormat } from '@/lib/format'
import { usePrefs, type Look } from '@/stores/prefs'
import { useSession } from '@/stores/session'

const { t, locale } = useI18n()
const prefs = usePrefs()
const session = useSession()
const { ago } = useFormat()
const looks: Look[] = ['light', 'dark', 'device']
const devices = ref<Device[]>([])
const failed = ref(false)
async function loadDevices(first?: () => Promise<void>) {
  failed.value = false
  try {
    await first?.()
    devices.value = await api.devices()
  } catch {
    failed.value = true
  }
}
const saved = ref<Settings | null>(null)
const lost = ref(false)
async function load() {
  try {
    saved.value = await api.settings()
  } catch {
    lost.value = true
  }
}
onMounted(() => Promise.all([load(), loadDevices()]))
const keepFailed = ref(false)
async function keep(days: number) {
  try {
    await api.saveLogDays(days)
    keepFailed.value = false
    await load()
  } catch {
    keepFailed.value = true
  }
}
</script>

<template>
  <div class="stack">
    <PageHead :title="t('nav.settings')" />
    <div class="panel sets">
      <section>
        <h2>{{ t('settings.language') }}</h2>
        <div class="seg" role="group" :aria-label="t('settings.language')"><button v-for="[k, name] in locales" :key="k" :lang="k" :aria-pressed="locale === k" @click="setLocale(k)">{{ name }}</button></div>
      </section>
      <section>
        <h2>{{ t('settings.look') }}</h2>
        <div class="seg" role="group" :aria-label="t('settings.look')"><button v-for="l in looks" :key="l" :aria-pressed="prefs.look === l" @click="prefs.look = l">{{ t(`settings.${l}`) }}</button></div>
      </section>
      <section id="alerts">
        <div><h2>{{ t('settings.notify') }}</h2><p class="mute">{{ t('settings.notifyHelp') }}</p></div>
        <AlertForm v-if="saved" :saved="saved" @changed="load" />
        <p v-else-if="lost" class="error" role="alert">{{ t('server.noAnswer') }}</p>
      </section>
      <section>
        <div><h2>{{ t('settings.heartbeat') }}</h2><p class="mute">{{ t('settings.heartbeatHelp') }}</p></div>
        <HeartbeatForm v-if="saved" :saved="saved" @changed="load" />
      </section>
      <section>
        <div><h2>{{ t('settings.logs') }}</h2><p class="mute">{{ t('settings.logsHelp') }}</p></div>
        <div v-if="saved" class="col">
          <div class="seg" role="group" :aria-label="t('settings.logs')"><button v-for="d in [3, 7, 14, 30]" :key="d" :aria-pressed="saved.logDays === d" @click="keep(d)">{{ t('settings.days', d) }}</button></div>
          <p v-if="keepFailed" class="error" role="alert">{{ t('server.noAnswer') }}</p>
        </div>
      </section>
      <section>
        <div><h2>{{ t('settings.devices') }}</h2><p class="mute">{{ t('settings.devicesHelp') }}</p></div>
        <div class="col">
          <ul class="col devs"><li v-for="d in devices" :key="d.id"><span><b>{{ d.label }}</b><small>{{ d.current ? t('settings.thisDevice') : t('settings.lastUsed', { when: ago(d.lastUsed) }) }}</small></span><button v-if="!d.current" class="btn line" @click="loadDevices(() => api.forget(d.id))">{{ t('settings.forget') }}</button></li></ul>
          <p v-if="failed" class="error" role="alert">{{ t('server.noAnswer') }}</p>
        </div>
      </section>
      <section>
        <div><h2>{{ t('settings.account') }}</h2><p class="mute">{{ t('settings.accountHelp') }}</p></div>
        <div class="col">
          <div class="field"><span class="legend">{{ t('settings.resetPassword') }}</span><CommandBox text="docker exec -it myvm-backend myvm reset-password" /></div>
          <div class="field"><span class="legend">{{ t('settings.resetUser') }}</span><CommandBox text="docker exec -it myvm-backend myvm reset-username" /></div>
          <div class="field"><span class="legend">{{ t('settings.resetApp') }}</span><CommandBox text="docker exec -it myvm-backend myvm reset-authenticator" /></div>
          <div class="field"><span class="legend">{{ t('settings.unban') }}</span><CommandBox text="docker exec -it myvm-backend myvm unban 203.0.113.24" /></div>
          <button class="btn line out" @click="session.logout()">{{ t('nav.logout') }}</button>
        </div>
      </section>
    </div>
    <p class="mute small">{{ t('settings.about') }}</p>
  </div>
</template>

<style scoped>
.sets section { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.5fr); gap: 16px 48px; padding: 28px 24px; border-top: 1px solid var(--line); align-items: start; }
.sets section:first-child { border-top: 0; }
.sets h2 { font-size: 1.125rem; }
.sets h2 + p { margin-top: 6px; max-width: 46ch; }
.seg { justify-self: start; }
.col { display: grid; gap: 16px; }
.devs { gap: 0; }
.devs li { display: flex; align-items: center; justify-content: space-between; gap: 16px; min-height: 64px; border-top: 1px solid var(--line); }
.devs li:first-child { border-top: 0; margin-top: -12px; }
.devs small { display: block; font-size: 0.875rem; color: var(--mute); }
.out { justify-self: start; }
@media (max-width: 859px) {
  .sets section { grid-template-columns: minmax(0, 1fr); padding: 20px 16px; }
  .seg { max-width: 100%; flex-wrap: wrap; }
}
</style>
