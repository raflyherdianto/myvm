<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import RunSteps from './RunSteps.vue'
defineProps<{ vm: string }>()
const { t } = useI18n()
</script>

<template>
  <details class="help"><summary>{{ t('run.how') }}</summary><RunSteps :vm="vm" /></details>
</template>

<style scoped>
.help { width: 100%; text-align: left; }
.help[open] > summary { margin-bottom: 12px; }
summary { min-height: 40px; font-weight: 600; }
</style>
