<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { api } from '#api'
import { useMediaQuery } from '@/lib/media'
import LoanChips from './LoanChips.vue'
defineProps<{ title: string }>()
const { t } = useI18n()
const narrow = useMediaQuery('(max-width: 859px)')
</script>

<template>
  <header class="head">
    <div class="titles">
      <slot name="before" />
      <h1>{{ title }}</h1>
      <slot name="after" />
    </div>
    <slot />
    <RouterLink v-if="api.demo && narrow && $route.path !== '/more'" class="sample" to="/more">{{ t('demo.label') }}</RouterLink>
    <LoanChips v-if="!narrow" />
  </header>
  <LoanChips v-if="narrow" />
</template>

<style scoped>
.head { display: flex; align-items: center; justify-content: flex-end; gap: 16px; min-height: 40px; flex-wrap: wrap; }
.titles { flex: 1 1 240px; min-width: 0; display: flex; align-items: center; gap: 6px 14px; flex-wrap: wrap; }
.sample { font-size: 0.875rem; }
.titles h1 { overflow-wrap: anywhere; }
@media (max-width: 859px) { .head { gap: 4px 16px; } .titles { flex-basis: 200px; } .sample { align-self: flex-start; padding: 9px 0; } }
</style>
