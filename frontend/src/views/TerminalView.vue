<script setup lang="ts">
import { ArrowLeft, Lock } from '@lucide/vue'
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import KeyTag from '@/components/KeyTag.vue'
import PageHead from '@/components/PageHead.vue'
import { useAccess } from '@/stores/access'
import { useFleet } from '@/stores/fleet'
import NotFoundView from './NotFoundView.vue'

const { t } = useI18n()
const route = useRoute()
const fleet = useFleet()
const access = useAccess()
const vm = computed(() => fleet.vmById(String(route.params.vm)))
const open = computed(() => !!vm.value && access.has(vm.value.id, 'terminal'))
const out = ref<{ cmd?: string; text?: string }[]>([])
const cmd = ref('')
const past: string[] = []
let at = 0
const screen = ref<HTMLElement>()
const field = ref<HTMLInputElement>()

function reply(line: string): string {
  const v = vm.value!
  const gb = (mb: number) => `${(mb / 1000).toFixed(1)}G`
  if (line === 'help') return 'docker ps\ndf -h\nfree -h\nuptime\nwhoami\nclear\nexit'
  if (line === 'whoami') return 'myvm'
  if (line === 'uptime') return ` up 31 days,  1 user,  load average: ${(v.cpuPct / 50).toFixed(2)}, 0.41, 0.38`
  if (line === 'df -h') return `Filesystem      Size  Used Avail Use% Mounted on\n/dev/sda1        ${gb(v.diskTotalMb)} ${gb(v.diskUsedMb)} ${gb(v.diskTotalMb - v.diskUsedMb)}  ${Math.round((v.diskUsedMb / v.diskTotalMb) * 100)}% /`
  if (line === 'free -h') return `               total        used        free\nMem:            ${gb(v.ramTotalMb)}        ${gb(v.ramUsedMb)}        ${gb(v.ramTotalMb - v.ramUsedMb)}`
  if (line === 'docker ps') return ['NAMES                 IMAGE', ...v.containers.filter((c) => c.state === 'running').map((c) => c.name.padEnd(22) + c.image)].join('\n')
  return `${line.split(' ')[0]}: command not found`
}
async function run() {
  const line = cmd.value.trim()
  cmd.value = ''
  if (!line || !vm.value) return
  past.push(line)
  at = past.length
  if (line === 'clear') out.value = []
  else if (line === 'exit') access.close(vm.value.id)
  else out.value.push({ cmd: line, text: reply(line) })
  await nextTick()
  if (screen.value) screen.value.scrollTop = screen.value.scrollHeight
}
function recall(step: number) {
  at = Math.min(past.length, Math.max(0, at + step))
  cmd.value = past[at] ?? ''
}
</script>

<template>
  <NotFoundView v-if="!vm" />
  <div v-else class="stack">
    <RouterLink class="up" :to="`/vms/${vm.id}`"><ArrowLeft :size="18" aria-hidden="true" />{{ vm.name }}</RouterLink>
    <PageHead :title="t('terminal.title')"><template #before><KeyTag :tag="vm.tag" /></template></PageHead>

    <section v-if="open" class="term log" @click="field?.focus()">
      <p class="sim">{{ t('terminal.simulated') }}</p>
      <div ref="screen" class="screen" role="log" :aria-label="t('terminal.title')">
        <template v-for="(o, i) in out" :key="i"><p><span class="ps">myvm@{{ vm.name }}:~$</span> {{ o.cmd }}</p><pre>{{ o.text }}</pre></template>
        <form @submit.prevent="run">
          <span class="ps">myvm@{{ vm.name }}:~$</span>
          <input ref="field" v-model="cmd" autofocus autocapitalize="off" autocomplete="off" autocorrect="off" spellcheck="false" :aria-label="t('terminal.input')" @keydown.up.prevent="recall(-1)" @keydown.down.prevent="recall(1)" />
        </form>
      </div>
    </section>

    <section v-else class="shut">
      <Lock :size="32" aria-hidden="true" />
      <template v-if="!access.allows(vm, 'terminal')"><h2>{{ t('terminal.notAllowed', { vm: vm.name }) }}</h2><p>{{ t('terminal.notAllowedBody', { mode: t(`access.${vm.ceiling}`) }) }}</p></template>
      <template v-else-if="vm.link === 'offline'"><h2>{{ t('vm.offlineTitle', { name: vm.name }) }}</h2><p>{{ t('container.offlineAct') }}</p></template>
      <template v-else>
        <h2>{{ t('terminal.locked') }}</h2>
        <p>{{ access.loanFor(vm.id) ? t('terminal.needTerminal') : t('terminal.lockedBody') }}</p>
        <button class="btn brass" @click="access.ask(vm, 'terminal')">{{ t('terminal.openTerminal') }}</button>
      </template>
    </section>
  </div>
</template>

<style scoped>
.up { display: inline-flex; align-items: center; gap: 6px; justify-self: start; font-weight: 600; margin-bottom: -16px; min-height: 32px; }
.term { background: var(--log); color: var(--log-ink); border-radius: 12px; overflow: hidden; height: calc(100dvh - 190px); min-height: 340px; display: flex; flex-direction: column; font: 400 0.9375rem/1.6 var(--mono); }
.sim { background: #3a2d28; padding: 8px 20px; font: 600 0.875rem/1.5 var(--sans); }
.screen { flex: 1; overflow: auto; padding: 16px 20px; }
.screen pre { font-size: inherit; overflow-x: auto; margin-bottom: 8px; }
.ps { color: var(--brass); }
form { display: flex; gap: 1ch; }
form input { flex: 1; min-width: 0; background: none; border: 0; outline: 0; padding: 0; color: inherit; font: inherit; caret-color: var(--brass); }
.shut { display: grid; justify-items: center; align-content: center; gap: 12px; text-align: center; min-height: 420px; padding: 32px 16px; border-radius: 12px; background: var(--rail); color: var(--on-rail); }
.shut h2 { font-size: 1.625rem; }
.shut p { max-width: 48ch; color: var(--on-rail-mute); }
.shut .btn { margin-top: 12px; }
@media (max-width: 859px) {
  .up { margin-bottom: -12px; min-height: 44px; }
  .term { height: calc(100dvh - 300px); font-size: 0.875rem; }
  form input { font-size: 1rem; }
  .shut { min-height: 340px; }
}
</style>
