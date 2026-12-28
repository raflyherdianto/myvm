<script setup lang="ts">
import { computed } from 'vue'
const props = defineProps<{ label: string; text: string; pct: number; stale?: boolean }>()
const high = computed(() => !props.stale && props.pct >= 85)
</script>

<template>
  <div class="meter">
    <span class="text" :class="{ high, stale }">{{ text }}</span>
    <div class="track" role="meter" :aria-label="label" :aria-valuenow="Math.round(pct)" aria-valuemin="0" aria-valuemax="100" :aria-valuetext="text">
      <i :class="{ high, stale }" :style="{ width: `${Math.min(100, pct)}%` }" />
    </div>
  </div>
</template>

<style scoped>
.text { white-space: nowrap; }
.text.high { font-weight: 700; color: var(--warn); }
.track { height: 8px; margin-top: 6px; border-radius: 4px; background: var(--sunk); overflow: hidden; }
i { display: block; height: 100%; background: var(--fill); border-radius: 0 4px 4px 0; transition: width 400ms var(--ease); }
i.high { background: var(--fill-high); }
.text.stale { font-weight: 400; color: var(--mute); }
i.stale { background: var(--edge); }
</style>
