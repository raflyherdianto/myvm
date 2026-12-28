<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import PageHead from '@/components/PageHead.vue'
const { t } = useI18n()
</script>

<template>
  <div class="stack">
    <PageHead :title="t('notFound.title')" />
    <p>{{ t('notFound.body') }}</p>
    <p><RouterLink class="btn" to="/">{{ t('notFound.home') }}</RouterLink></p>
  </div>
</template>
