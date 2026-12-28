<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import type { ContainerState } from '@/api/types'
import ContainerTable from '@/components/ContainerTable.vue'
import PageHead from '@/components/PageHead.vue'
import { byAttention } from '@/lib/vm-state'
import { useFleet } from '@/stores/fleet'

const { t } = useI18n()
const fleet = useFleet()
const route = useRoute()
const query = ref(String(route.query.q ?? ''))
const vm = ref('')
const state = ref<ContainerState | ''>((route.query.state as ContainerState | undefined) ?? '')
const states: ContainerState[] = ['running', 'exited', 'paused', 'created', 'unknown', 'removed']
const rows = computed(() => {
  const q = query.value.trim().toLowerCase()
  return fleet.vms
    .flatMap((v) => v.containers)
    .filter((c) => (!vm.value || c.vmId === vm.value) && (!state.value || c.state === state.value) && (!q || c.name.toLowerCase().includes(q) || c.image.toLowerCase().includes(q)))
    .sort(byAttention)
})
function clear() {
  query.value = vm.value = state.value = ''
}
</script>

<template>
  <div class="stack">
    <PageHead :title="t('nav.containers')" />
    <div class="filters">
      <div class="field grow"><label for="f-q">{{ t('common.search') }}</label><input id="f-q" v-model="query" class="input" type="search" :placeholder="t('overview.findPlaceholder')" /></div>
      <div v-if="fleet.vms.length > 1" class="field"><label for="f-vm">{{ t('container.filterVm') }}</label><select id="f-vm" v-model="vm" class="input"><option value="">{{ t('common.all') }}</option><option v-for="v in fleet.vms" :key="v.id">{{ v.id }}</option></select></div>
      <div class="field"><label for="f-st">{{ t('container.filterState') }}</label><select id="f-st" v-model="state" class="input"><option value="">{{ t('common.all') }}</option><option v-for="s in states" :key="s" :value="s">{{ t(`container.states.${s}`) }}</option></select></div>
      <p class="mute" aria-live="polite">{{ t('container.count', rows.length) }}</p>
    </div>
    <section class="panel">
      <ContainerTable v-if="rows.length" :rows="rows" :show-vm="fleet.vms.length > 1" />
      <div v-else class="none"><p>{{ t('container.noMatch') }}</p><button class="btn line" @click="clear">{{ t('container.clear') }}</button></div>
    </section>
  </div>
</template>

<style scoped>
.filters { display: flex; align-items: flex-end; flex-wrap: wrap; gap: 16px; }
.filters .field { min-width: 160px; }
.grow { flex: 0 1 320px; }
.filters p { margin-left: auto; padding-bottom: 8px; }
.none { padding: 48px 24px; display: grid; gap: 16px; justify-items: center; text-align: center; }
@media (max-width: 859px) {
  .filters { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
  .filters .field { min-width: 0; }
  .grow, .filters p { grid-column: 1 / -1; }
  .filters p { margin: 0; padding: 0; }
}
</style>
