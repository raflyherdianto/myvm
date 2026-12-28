<script setup lang="ts">
import { LoaderCircle, Lock, Play, RotateCw, Square } from '@lucide/vue'
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Container, Vm } from '@/api/types'
import { Refused, type Action } from '@/api/api'
import { useRefusal } from '@/lib/refusal'
import { stoppedOnPurpose } from '@/lib/vm-state'
import { useAccess } from '@/stores/access'
import { useFleet } from '@/stores/fleet'

const props = defineProps<{ vm: Vm; container: Container; compact?: boolean; primary?: boolean }>()
const { t } = useI18n()
const because = useRefusal()
const access = useAccess()
const fleet = useFleet()
const root = ref<HTMLElement>()
const confirming = ref<'restart' | 'stop' | null>(null)
const failed = ref('')
const open = computed(() => access.has(props.vm.id, 'control'))
const fixed = computed(() => !access.allows(props.vm, 'control'))
const working = computed(() => fleet.working[props.container.id])
const still = computed(() => props.container.state === 'exited' || props.container.state === 'created')
/** Bringing back what broke is a restart to most people. Docker calls both a start. */
const again = computed(() => props.container.state === 'exited' && !stoppedOnPurpose(props.container))

/** The button that was pressed is gone afterwards, so the keyboard continues at what replaced it. */
async function follow() {
  await nextTick()
  root.value?.querySelector<HTMLElement>('[data-next], button')?.focus()
}
function confirm(what: 'restart' | 'stop' | null) {
  confirming.value = what
  failed.value = ''
  void follow()
}
async function run(action: Action) {
  confirming.value = null
  failed.value = ''
  const done = fleet.act(props.container, action)
  void follow()
  try {
    await done
  } catch (e) {
    failed.value = because(e, props.vm.name)
    if (e instanceof Refused && e.why === 'locked') access.close(props.vm.id, 'expired')
  }
  if (root.value?.contains(document.activeElement) || document.activeElement === document.body) void follow()
}
</script>

<template>
  <div ref="root" class="actions">
    <p v-if="working" class="working" role="status" tabindex="-1" data-next><LoaderCircle :size="18" aria-hidden="true" />{{ t(`container.working.${working === 'start' && again ? 'restart' : working}`, { name: container.name }) }}</p>
    <p v-else-if="vm.link === 'offline'" class="mute small">{{ t('container.offlineAct') }}</p>
    <p v-else-if="vm.dockerDown" class="mute small">{{ t('container.dockerAct') }}</p>
    <!-- Restarting the agent or its proxy would cut the very connection that carries the command. -->
    <p v-else-if="container.protectedAs === 'agent'" class="small">{{ t('container.agentAct') }}</p>
    <p v-else-if="fixed" class="small">{{ t('access.monitorOnly') }}. {{ t('access.monitorOnlyHelp') }} <RouterLink :to="{ path: '/guide', query: { vm: vm.id }, hash: '#mode' }">{{ t('access.allow') }}</RouterLink></p>
    <template v-else-if="!open">
      <button class="btn" :class="{ line: !primary }" @click="access.ask(vm, 'control')"><Lock :size="16" aria-hidden="true" />{{ t(still && !again ? 'container.openToStart' : 'container.openToAct') }}</button>
    </template>
    <div v-else-if="confirming" class="confirm" role="group" :aria-label="t(confirming === 'restart' ? 'container.restart' : 'container.stop')" tabindex="-1" data-next>
      <p>{{ t(confirming === 'restart' ? 'container.confirmRestart' : 'container.confirmStop', { name: container.name }) }}</p>
      <div class="row">
        <button class="btn" :class="{ danger: confirming === 'stop' }" @click="run(confirming)">{{ t(confirming === 'restart' ? 'container.yesRestart' : 'container.yesStop') }}</button>
        <button class="btn line" @click="confirm(null)">{{ t('common.cancel') }}</button>
      </div>
    </div>
    <div v-else class="row">
      <button v-if="still" class="btn" @click="run('start')">
        <component :is="again ? RotateCw : Play" :size="16" aria-hidden="true" />{{ t(again ? 'container.restart' : 'container.start') }}
      </button>
      <template v-else>
        <button class="btn line" @click="confirm('restart')"><RotateCw :size="16" aria-hidden="true" />{{ t('container.restart') }}</button>
        <button v-if="!compact" class="btn line" :disabled="!!container.protectedAs" @click="confirm('stop')"><Square :size="16" aria-hidden="true" />{{ t('container.stop') }}</button>
      </template>
    </div>
    <p v-if="failed" class="error" role="alert">{{ failed }}</p>
  </div>
</template>

<style scoped>
.actions { display: grid; gap: 8px; justify-items: start; min-width: 0; }
.actions > p { max-width: 46ch; overflow-wrap: anywhere; }
.confirm { display: grid; gap: 12px; max-width: 46ch; }
.confirm:focus, .working:focus { outline: none; }
.working { display: flex; align-items: center; gap: 10px; min-height: 40px; font-weight: 600; }
.working svg { flex: none; animation: turn 1.2s linear infinite; }
@keyframes turn { to { transform: rotate(360deg); } }
</style>
