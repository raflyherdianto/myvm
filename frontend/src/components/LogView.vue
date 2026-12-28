<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { LogLine } from '@/api/types'
import { useFormat } from '@/lib/format'

const props = withDefaults(defineProps<{ lines: LogLine[]; tools?: boolean; label: string; skipped?: number; loading?: boolean }>(), { tools: false, skipped: 0 })
const { t } = useI18n()
const { clock } = useFormat()
const query = ref('')
const problems = ref(false)
const box = ref<HTMLElement>()
const shown = computed(() => {
  const q = query.value.trim().toLowerCase()
  return props.lines.filter((l) => (!problems.value || l.level !== 'info') && (!q || l.text.toLowerCase().includes(q)))
})
async function toEnd() {
  await nextTick()
  if (box.value) box.value.scrollTop = box.value.scrollHeight
}
onMounted(toEnd)
/** New lines scroll into view, unless someone is reading further up. */
watch(() => props.lines, () => {
  const b = box.value
  if (!b || b.scrollHeight - b.scrollTop - b.clientHeight < 40) toEnd()
})
</script>

<template>
  <div class="view">
    <div v-if="tools && lines.length" class="tools">
      <input v-model="query" class="input" type="search" :placeholder="t('log.search')" :aria-label="t('log.search')" />
      <label class="check"><input v-model="problems" type="checkbox" />{{ t('log.onlyErrors') }}</label>
      <span v-if="skipped" class="small">{{ t('log.skipped', skipped) }}</span>
      <span class="mute small count">{{ t('log.lines', shown.length) }}</span>
    </div>
    <p v-if="loading" class="empty mute" role="status">{{ t('server.loading') }}</p>
    <div v-else-if="!lines.length" class="empty">
      <p><b>{{ t('log.empty') }}</b></p>
      <p class="mute">{{ t('log.emptyHint') }}</p>
    </div>
    <div v-else ref="box" class="log" tabindex="0" role="log" :aria-label="label">
      <p v-if="!shown.length" class="none">{{ t('log.noMatch') }}</p>
      <p v-for="(l, i) in shown" :key="i" class="line" :class="l.level">
        <time>{{ clock(l.at) }}</time>
        <span><span v-if="l.level !== 'info'" class="sr">{{ t(`log.level.${l.level}`) }}: </span>{{ l.text }}</span>
      </p>
    </div>
  </div>
</template>

<style scoped>
.tools { display: flex; align-items: center; gap: 16px; flex-wrap: wrap; margin-bottom: 12px; }
.tools .input { flex: 0 1 300px; }
.check { display: inline-flex; align-items: center; gap: 8px; font-weight: 600; min-height: 40px; }
.check input { width: 18px; height: 18px; accent-color: var(--act); }
.count { margin-left: auto; }
.log { position: relative; background: var(--log); color: var(--log-ink); border-radius: 8px; padding: 16px; font: 400 0.875rem/1.7 var(--mono); overflow: auto; max-height: min(60vh, 560px); scrollbar-color: var(--log-mute) transparent; }
.line { display: grid; grid-template-columns: 8ch 1fr; gap: 14px; overflow-wrap: anywhere; }
time { color: var(--log-mute); }
.warn { color: var(--log-warn); }
.error { color: var(--log-err); font-weight: 600; }
.none { color: var(--log-mute); font-family: var(--sans); }
.empty { padding: 24px; border-radius: 8px; background: var(--sunk); display: grid; gap: 4px; }
@media (max-width: 859px) {
  .tools .input { flex: 1 1 100%; }
  .line { grid-template-columns: 1fr; gap: 0; padding-bottom: 6px; }
  time { font-size: 0.8125rem; line-height: 1.4; }
}
</style>
