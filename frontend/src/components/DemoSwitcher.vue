<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { api } from '#api'
import type { Scenario } from '@/api/api'
import { setLocale, type Locale } from '@/i18n'

const { t, locale } = useI18n()
const router = useRouter()
const scenarios: Scenario[] = ['incident', 'healthy', 'single', 'empty']

function change(e: Event) {
  api.demo?.load((e.target as HTMLSelectElement).value as Scenario)
  router.push('/')
}
</script>

<template>
  <div class="demo">
    <label>
      <span>{{ t('demo.label') }}: {{ t('demo.scenario').toLowerCase() }}</span>
      <select :value="api.demo?.scenario.value" @change="change">
        <option v-for="s in scenarios" :key="s" :value="s">{{ t(`demo.${s}`) }}</option>
      </select>
    </label>
    <label>
      <span class="sr">{{ t('settings.language') }}</span>
      <select :value="locale" @change="setLocale(($event.target as HTMLSelectElement).value as Locale)">
        <option value="en">English</option>
        <option value="id">Bahasa Indonesia</option>
      </select>
    </label>
  </div>
</template>

<style scoped>
.demo { display: grid; gap: 8px; }
span { display: block; font-size: 0.875rem; color: var(--on-rail-mute); padding: 0 0 4px; }
select { width: 100%; min-height: 36px; padding: 4px 8px; border-radius: 8px; border: 1px solid #5d8d80; background: var(--rail); color: var(--on-rail); font-size: 0.9375rem; }
</style>
