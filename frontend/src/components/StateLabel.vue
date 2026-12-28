<script setup lang="ts">
import { CircleCheck, CircleDashed, CircleHelp, CirclePause, CircleStop, Trash2, LoaderCircle } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ContainerState } from '@/api/types'

const props = defineProps<{ state: ContainerState; chosen?: boolean }>()
const { t } = useI18n()
const icon = computed(() => ({ created: CircleDashed, paused: CirclePause, running: CircleCheck, exited: CircleStop, restarting: LoaderCircle, unknown: CircleHelp, removed: Trash2 })[props.state])
</script>

<template>
  <span class="state" :class="[state, { chosen }]"><component :is="icon" :size="18" aria-hidden="true" />{{ t(`container.states.${state}`) }}</span>
</template>

<style scoped>
.state { display: inline-flex; align-items: center; gap: 6px; font-weight: 600; white-space: nowrap; }
.running { color: var(--ok); }
.exited { color: var(--crit); }
.exited.chosen, .paused { color: var(--ink); }
.restarting { color: var(--warn); }
.created, .unknown, .removed { color: var(--mute); }
.restarting svg { animation: turn 1s linear infinite; }
@keyframes turn { to { transform: rotate(360deg); } }
</style>
