<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
const props = defineProps<{ text: string }>()
const { t } = useI18n()
const copied = ref(false)
async function copy() {
  await navigator.clipboard.writeText(props.text)
  copied.value = true
  setTimeout(() => (copied.value = false), 1800)
}
</script>

<template>
  <div class="cmd log">
    <pre>{{ text }}</pre>
    <button @click="copy"><span aria-live="polite">{{ copied ? t('common.copied') : t('common.copy') }}</span></button>
  </div>
</template>
