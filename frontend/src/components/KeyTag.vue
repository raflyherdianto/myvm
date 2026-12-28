<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(defineProps<{ tag: number; height?: number; out?: boolean; hook?: boolean; idle?: boolean }>(), { height: 40, out: false, hook: false, idle: false })
const SHAPES = [
  'M12 9h8l6 7v18a4 4 0 0 1-4 4H10a4 4 0 0 1-4-4V16z',
  'M16 9a10 10 0 0 1 10 10v9a10 10 0 0 1-20 0v-9A10 10 0 0 1 16 9z',
  'M10 9h12a4 4 0 0 1 4 4v15l-10 10L6 28V13a4 4 0 0 1 4-4z',
  'M11 9h10l5 5v19l-5 5H11l-5-5V14z',
]
const shape = computed(() => SHAPES[(props.tag + Math.floor(props.tag / 4)) % 4])
const colour = computed(() => `var(--tag-${props.tag % 4})`)
</script>

<template>
  <svg :height="height" :width="(height * 32) / 40" viewBox="0 0 32 40" aria-hidden="true">
    <template v-if="out">
      <path d="M16 4v13a5.5 5.5 0 1 0 5.5 5.5" fill="none" :stroke="idle ? 'var(--peg)' : 'var(--brass)'" stroke-width="3" stroke-linecap="round" />
      <circle cx="16" cy="4" r="3.5" :fill="idle ? 'var(--peg)' : 'var(--brass)'" />
    </template>
    <template v-else>
      <path :d="shape" :fill="colour" />
      <path :d="shape" fill="none" stroke="#fff" stroke-opacity=".28" />
      <circle cx="16" cy="14" :r="hook ? 3.4 : 2.2" :fill="hook ? 'var(--rail)' : '#fff'" fill-opacity=".92" />
      <rect x="10.5" y="20" width="11" height="8" rx="1.5" fill="#fff" fill-opacity=".92" />
      <g v-if="hook">
        <path d="M16 4v10a2.8 2.8 0 0 0 5.6 0" fill="none" stroke="var(--peg)" stroke-width="2.6" stroke-linecap="round" />
        <circle cx="16" cy="4" r="3.5" fill="var(--peg)" />
      </g>
    </template>
  </svg>
</template>
