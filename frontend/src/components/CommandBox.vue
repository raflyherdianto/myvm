<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { withSudo } from '@/lib/command'
import { usePrefs } from '@/stores/prefs'
/** where: the VM on which people have to run it. */
const props = defineProps<{ text: string; where?: string }>()
const { t } = useI18n()
const prefs = usePrefs()
const command = computed(() => (prefs.sudo ? withSudo(props.text) : props.text))
const copied = ref(false)
const shown = ref<HTMLElement>()
async function copy() {
  try {
    await navigator.clipboard.writeText(command.value)
  } catch {
    // The browser does not allow it. With the text selected, copying by hand is one step.
    if (shown.value) getSelection()?.selectAllChildren(shown.value)
    return
  }
  copied.value = true
  setTimeout(() => (copied.value = false), 1800)
}
</script>

<template>
  <div class="cmd log">
    <p v-if="where">{{ t('run.where', { vm: where }) }}</p>
    <pre ref="shown">{{ command }}</pre>
    <button type="button" @click="copy"><span aria-live="polite">{{ copied ? t('common.copied') : t('common.copy') }}</span></button>
  </div>
</template>

<style scoped>
.cmd { flex-wrap: wrap; }
.cmd p { flex: 1 0 100%; margin: 0; font: 600 0.875rem/1.4 var(--sans); color: var(--log-mute); }
</style>
