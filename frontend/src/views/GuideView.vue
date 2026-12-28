<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import type { AccessMode } from '@/api/types'
import CommandBox from '@/components/CommandBox.vue'
import KeyTag from '@/components/KeyTag.vue'
import PageHead from '@/components/PageHead.vue'
import RunSteps from '@/components/RunSteps.vue'
import { command } from '@/lib/command'
import { useFleet } from '@/stores/fleet'

/** What can only be done on a VM itself. /guide?vm=vm-2&mode=terminal#mode opens one of the tasks. */
interface Task { id: string; steps: { say?: string; run: string; on: string }[]; done?: string }

const { t } = useI18n()
const fleet = useFleet()
const route = useRoute()
const router = useRouter()

const hub = computed(() => fleet.vms.find((v) => v.isHub))
const hubName = computed(() => hub.value?.name ?? t('run.hub'))
const vm = computed(() => fleet.vmById(String(route.query.vm ?? '')) ?? hub.value ?? fleet.vms[0])
const choose = (id: string) => router.replace({ query: { vm: id }, hash: route.hash })

const modes: AccessMode[] = ['monitor', 'control', 'terminal']
const mode = ref<AccessMode>('control')
watch([() => vm.value?.id, () => route.query.mode], () => {
  const asked = modes.find((m) => m === route.query.mode)
  mode.value = asked ?? (vm.value?.ceiling === 'monitor' ? 'control' : 'terminal')
}, { immediate: true })

const forVm = computed<Task[]>(() => {
  if (!vm.value) return []
  const { name, isHub, ceiling } = vm.value
  const list: Task[] = [
    { id: 'update', steps: [{ run: command.update, on: name }], done: 'guide.update.done' },
    { id: 'silent', steps: [{ say: 'guide.silent.list', run: command.list, on: name }, { say: 'guide.silent.restart', run: command.restartAgent, on: name }, { say: 'guide.silent.log', run: command.agentLog, on: name }], done: 'guide.silent.done' },
  ]
  if (ceiling !== 'monitor') list.unshift({ id: 'qr', steps: [{ run: command.newQr, on: name }], done: 'guide.qr.done' })
  if (!isHub) list.push({ id: 'remove', steps: [{ say: 'guide.remove.revoke', run: command.revoke(name), on: hubName.value }, { say: 'guide.remove.agent', run: command.removeAgent, on: name }], done: 'guide.remove.done' })
  return list
})
const forHub = computed<Task[]>(() => (['password', 'username', 'authenticator', 'unban', 'backup'] as const).map((id) => ({ id, steps: [{ run: command[id], on: hubName.value }], done: `guide.${id}.done` })))
const groups = computed(() => [
  ...(vm.value ? [{ title: t('guide.onVm', { vm: vm.value.name }), tasks: forVm.value }] : []),
  { title: hub.value ? t('guide.onHub', { vm: hub.value.name }) : t('guide.onHubUnknown'), tasks: forHub.value },
])
const asked = (id: string) => route.hash === `#${id}`
</script>

<template>
  <div class="stack">
    <PageHead :title="t('nav.guide')" />
    <section class="panel how">
      <div><h2>{{ t('guide.how') }}</h2><p class="mute">{{ t('guide.why') }}</p></div>
      <RunSteps :vm="vm?.name ?? t('run.hub')" />
    </section>

    <div v-if="fleet.vms.length > 1" class="which">
      <h2 id="which">{{ t('guide.which') }}</h2>
      <div class="vms" role="group" aria-labelledby="which">
        <button v-for="v in fleet.vms" :key="v.id" :aria-pressed="v.id === vm?.id" @click="choose(v.id)"><KeyTag :tag="v.tag" :height="28" />{{ v.name }}</button>
      </div>
    </div>

    <section v-for="(g, i) in groups" :key="i" class="group">
      <h2>{{ g.title }}</h2>
      <div class="panel">
        <details v-if="vm && i === 0" id="mode" :key="`mode-${vm.id}`" :open="asked('mode')">
          <summary><span><b>{{ t('guide.mode.title') }}</b><small>{{ t('guide.mode.now', { vm: vm.name, mode: t(`access.${vm.ceiling}`) }) }}</small></span></summary>
          <div class="body">
            <p>{{ t('guide.mode.why') }}</p>
            <div class="field">
              <span class="legend">{{ t('guide.mode.choose', { vm: vm.name }) }}</span>
              <div class="seg" role="group" :aria-label="t('guide.mode.choose', { vm: vm.name })"><button v-for="m in modes" :key="m" :aria-pressed="mode === m" @click="mode = m">{{ t(`access.${m}`) }}</button></div>
              <p class="mute small">{{ t(`access.${mode}Help`) }}</p>
            </div>
            <ol>
              <li v-if="mode !== vm.ceiling"><p>{{ t('guide.mode.run') }}</p><CommandBox :text="command.mode(mode)" :where="vm.name" /></li>
              <li v-else class="ok"><p role="status"><b>{{ t('guide.mode.set', { vm: vm.name, mode: t(`access.${mode}`) }) }}</b></p></li>
              <template v-if="mode !== 'monitor'">
                <li v-if="!vm.hasKey"><p>{{ t('guide.mode.qr') }}</p><CommandBox :text="command.newQr" :where="vm.name" /></li>
                <li><p>{{ t('guide.mode.open', { vm: vm.name }) }} <RouterLink :to="`/vms/${vm.id}`">{{ t('add.toVm', { name: vm.name }) }}</RouterLink></p></li>
              </template>
            </ol>
          </div>
        </details>
        <details v-for="task in g.tasks" :id="task.id" :key="`${task.id}-${i ? '' : vm?.id}`" :open="asked(task.id)">
          <summary><span><b>{{ t(`guide.${task.id}.title`) }}</b><small>{{ t(`guide.${task.id}.when`) }}</small></span></summary>
          <div class="body">
            <p>{{ t(`guide.${task.id}.why`) }}</p>
            <ol v-if="task.steps.length > 1"><li v-for="s in task.steps" :key="s.run"><p>{{ t(s.say!, { vm: vm?.name }) }}</p><CommandBox :text="s.run" :where="s.on" /></li></ol>
            <CommandBox v-else :text="task.steps[0].run" :where="task.steps[0].on" />
            <p v-if="task.done"><b>{{ t('guide.worked') }}</b> {{ t(task.done, { vm: vm?.name }) }}</p>
          </div>
        </details>
      </div>
    </section>
  </div>
</template>

<style scoped>
.how { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.5fr); gap: 16px 48px; padding: 24px; align-items: start; }
.how h2 + p { margin-top: 6px; max-width: 46ch; }
.which, .group { display: grid; gap: 12px; }
.group { margin-top: 8px; }
.vms { display: flex; flex-wrap: wrap; gap: 8px; }
.vms button { display: flex; align-items: center; gap: 10px; min-height: 48px; padding: 6px 16px 6px 12px; border: 1px solid var(--edge); border-radius: 8px; background: var(--panel); font-weight: 600; overflow-wrap: anywhere; }
.vms button:hover { border-color: var(--ink); }
.vms button[aria-pressed='true'] { border-color: var(--act); box-shadow: inset 0 0 0 1px var(--act); background: color-mix(in srgb, var(--act) 6%, var(--panel)); }
details { border-top: 1px solid var(--line); }
details:first-child { border-top: 0; }
summary { flex-wrap: nowrap; padding: 14px 24px; min-height: 64px; border-radius: 12px; }
summary::before { flex: none; }
summary:hover b { text-decoration: underline; text-decoration-thickness: 1px; text-underline-offset: 0.2em; }
summary b, summary small { display: block; }
summary b { font-size: 1.0625rem; line-height: 1.35; }
summary small { font-size: 0.875rem; line-height: 1.43; color: var(--mute); }
.body { display: grid; gap: 16px; padding: 4px 24px 24px 52px; max-width: 860px; }
.body p { max-width: 62ch; }
.body ol { display: grid; gap: 16px; padding-left: 24px; list-style: decimal; }
.body li > * + * { margin-top: 8px; }
.body li::marker { font-weight: 700; }
.ok b { color: var(--ok); }
.seg { justify-self: start; }
@media (max-width: 859px) {
  .how { grid-template-columns: minmax(0, 1fr); padding: 20px 16px; }
  summary { padding: 12px 16px; }
  .body { padding: 4px 16px 20px; }
}
</style>
