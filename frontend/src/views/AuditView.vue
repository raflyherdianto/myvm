<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import PageHead from '@/components/PageHead.vue'
import { auditText } from '@/lib/audit'
import { useFormat } from '@/lib/format'
import { useFleet } from '@/stores/fleet'
const { t } = useI18n()
const fleet = useFleet()
const { date } = useFormat()
const failed = ref(false)
onMounted(fleet.refresh)
const rows = computed(() => [...fleet.audit].sort((a, b) => b.at - a.at).filter((a) => !failed.value || !a.ok))
</script>

<template>
  <div class="stack">
    <PageHead :title="t('nav.audit')" />
    <div class="top"><p>{{ t('audit.intro') }}</p><label class="check"><input v-model="failed" type="checkbox" />{{ t('audit.onlyFailed') }}</label></div>
    <section class="panel sheet">
      <p v-if="!rows.length" class="none mute">{{ t('audit.empty') }}</p>
      <table v-else class="table" role="table">
        <thead role="rowgroup"><tr role="row"><th scope="col" role="columnheader">{{ t('audit.when') }}</th><th scope="col" role="columnheader">{{ t('audit.what') }}</th><th scope="col" role="columnheader">{{ t('common.vm') }}</th><th scope="col" role="columnheader">{{ t('audit.where') }}</th></tr></thead>
        <tbody role="rowgroup">
          <tr v-for="a in rows" :key="a.id" role="row">
            <td role="cell" class="mute when">{{ date(a.at) }}</td>
            <td role="cell" class="what"><b>{{ t(auditText(a), { subject: a.subject }) }}</b><span v-if="a.unknown" class="open">{{ t('audit.unknown') }}</span><span v-else-if="!a.ok" class="bad">{{ t('audit.failed') }}</span></td>
            <td role="cell">{{ a.vm }}</td>
            <td role="cell" class="mute">{{ a.device }}</td>
          </tr>
        </tbody>
      </table>
    </section>
  </div>
</template>

<style scoped>
.top { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px 24px; }
.check { display: inline-flex; align-items: center; gap: 8px; font-weight: 600; min-height: 40px; }
.check input { width: 18px; height: 18px; accent-color: var(--act); }
.sheet { container-type: inline-size; }
.none { padding: 32px; }
b { font-weight: 600; }
.open { margin-left: 10px; color: var(--mute); font-size: 0.875rem; }
.bad { margin-left: 10px; padding: 2px 8px; border-radius: 6px; background: var(--crit-bg); color: var(--crit-ink); font-size: 0.875rem; font-weight: 600; }
@container (max-width: 719px) {
  table, tbody { display: block; }
  thead { position: absolute; clip-path: inset(50%); height: 1px; overflow: hidden; }
  tbody tr { display: grid; grid-template-columns: 1fr auto; gap: 0 12px; padding: 12px 16px; border-bottom: 1px solid var(--line); }
  .table td { padding: 0; border: 0; font-size: 0.9375rem; }
  .table .what { grid-row: 1; grid-column: 1 / -1; font-size: 1rem; }
  .when { grid-column: 1; }
  td:nth-child(3) { grid-column: 2; text-align: right; font-weight: 600; }
  td:nth-child(4) { grid-column: 1 / -1; }
}
</style>
