<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { usePrefs } from '@/stores/prefs'
/** How to run a command, for people who never did. vm: where it has to run. */
defineProps<{ vm: string }>()
const { t } = useI18n()
const prefs = usePrefs()
</script>

<template>
  <div class="steps">
    <ol>
      <li><b>{{ t('run.open') }}</b><p>{{ t('run.openHelp') }}</p></li>
      <li><b>{{ t('run.login', { vm }) }}</b><p>{{ t('run.loginHelp') }} <code>{{ t('run.loginExample') }}</code></p><p>{{ t('run.console') }}</p></li>
      <li><b>{{ t('run.paste') }}</b><p>{{ t('run.pasteHelp') }}</p></li>
    </ol>
    <label class="sudo"><input v-model="prefs.sudo" type="checkbox" /><span><b>{{ t('run.sudo') }}</b><small>{{ t('run.sudoHelp') }}</small></span></label>
    <p class="small mute">{{ t('run.notHere') }}</p>
  </div>
</template>

<style scoped>
.steps { display: grid; gap: 16px; max-width: 62ch; }
ol { display: grid; gap: 12px; padding-left: 24px; list-style: decimal; }
li::marker { font-weight: 700; }
li p { margin-top: 2px; }
code { display: inline-block; font: 400 0.875rem/1.7 var(--mono); background: var(--sunk); border-radius: 6px; padding: 2px 6px; overflow-wrap: anywhere; }
.sudo { display: flex; align-items: flex-start; gap: 12px; padding: 12px 16px; border: 1px solid var(--line); border-radius: 8px; cursor: pointer; }
.sudo:hover { border-color: var(--edge); }
.sudo input { flex: none; width: 20px; height: 20px; margin-top: 2px; accent-color: var(--act); }
.sudo b, .sudo small { display: block; }
.sudo small { font-size: 0.875rem; line-height: 1.43; color: var(--mute); }
</style>
