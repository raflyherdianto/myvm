<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
const props = defineProps<{ text: string }>()
const { t } = useI18n()
const copied = ref(false)
const shown = ref<HTMLElement>()
async function copy() {
  try {
    await navigator.clipboard.writeText(props.text)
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
    <pre ref="shown">{{ text }}</pre>
    <button @click="copy"><span aria-live="polite">{{ copied ? t('common.copied') : t('common.copy') }}</span></button>
  </div>
</template>
