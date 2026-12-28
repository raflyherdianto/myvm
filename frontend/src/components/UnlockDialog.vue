<script setup lang="ts">
import { X } from '@lucide/vue'
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '#api'
import { useAccess, type Loan } from '@/stores/access'
import { useFleet } from '@/stores/fleet'
import { useFormat } from '@/lib/format'
import { useRefusal } from '@/lib/refusal'
import CommandBox from './CommandBox.vue'
import KeyTag from './KeyTag.vue'

const { t } = useI18n()
const { time } = useFormat()
const because = useRefusal()
const access = useAccess()
const fleet = useFleet()
const el = ref<HTMLDialogElement>()
const mode = ref<Loan['mode']>('control')
const code = ref('')
const keyName = ref('')
const failed = ref(false)
const left = ref(0)
const busy = ref(false)
const other = ref('')
const keyMissing = ref(false)
const codeField = ref<HTMLInputElement>()
/** The VM as it is now: it may get its code while this is open. */
const vm = computed(() => access.asking && (fleet.vmById(access.asking.vm.id) ?? access.asking.vm))
watch(() => vm.value?.hasKey, async (has, had) => {
  await nextTick()
  if (has && had === false) codeField.value?.focus()
})
const blocked = computed(() => (vm.value ? access.blockedUntil(vm.value.id) : null))
const modes = api.kinds

watch(() => access.asking, async (ask) => {
  if (!ask) return el.value?.close()
  mode.value = access.allows(ask.vm, ask.mode) ? ask.mode : 'control'
  code.value = ''
  keyName.value = ''
  failed.value = keyMissing.value = false
  other.value = ''
  await nextTick()
  el.value?.showModal()
  codeField.value?.focus()
})

async function submit() {
  if (!vm.value || busy.value) return
  keyMissing.value = mode.value === 'terminal' && !keyName.value
  if (code.value.length !== 6 || keyMissing.value) return
  busy.value = true
  const no = await access.open(vm.value, mode.value, code.value)
  busy.value = false
  failed.value = no?.why === 'wrong'
  other.value = no && !['wrong', 'blocked'].includes(no.why) ? because(no, vm.value?.name ?? '') : ''
  left.value = no?.left ?? 0
  if (no) {
    code.value = ''
    codeField.value?.focus()
  }
}
function pick(e: Event) {
  keyName.value = (e.target as HTMLInputElement).files?.[0]?.name ?? ''
  keyMissing.value = false
}
</script>

<template>
  <dialog ref="el" aria-labelledby="unlock-title" @close="access.asking = null" @click.self="el?.close()">
    <form v-if="vm" class="sheet" @submit.prevent="submit">
      <header>
        <KeyTag :tag="vm.tag" :height="48" />
        <h2 id="unlock-title">{{ t('access.title', { vm: vm.name }) }}</h2>
        <button type="button" class="x" :aria-label="t('common.close')" @click="el?.close()"><X :size="20" aria-hidden="true" /></button>
      </header>
      <fieldset v-if="modes.length > 1">
        <legend class="legend">{{ t('access.choose') }}</legend>
        <label v-for="m in modes" :key="m" class="choice" :class="{ on: mode === m, off: !access.allows(vm, m) }">
          <input v-model="mode" type="radio" name="mode" :value="m" :disabled="!access.allows(vm, m)" />
          <span><b>{{ t(`access.${m}`) }}</b><small>{{ access.allows(vm, m) ? t(`access.${m}Help`) : t('access.ceiling') }}</small></span>
        </label>
      </fieldset>
      <p v-if="blocked" class="error" role="alert">{{ t('access.blocked', { vm: vm.name, time: time(blocked) }) }}</p>
      <div v-else-if="!vm.hasKey" class="field">
        <p>{{ t('access.noKey', { vm: vm.name }) }}</p>
        <CommandBox text="docker exec -it myvm-agent agent new-qr" />
      </div>
      <template v-else>
        <div class="field">
          <label for="unlock-code">{{ t('access.code', { vm: vm.name }) }}</label>
          <input id="unlock-code" ref="codeField" v-model="code" class="input code" inputmode="numeric" autocomplete="one-time-code" maxlength="6" pattern="[0-9]{6}" required :aria-invalid="failed" aria-describedby="unlock-help" @input="code = code.replace(/\D/g, '')" />
          <p v-if="failed" class="error" role="alert">{{ t('access.wrong', left) }} {{ t('access.wrongHelp') }}</p>
          <p v-if="other" class="error" role="alert">{{ other }}</p>
          <p id="unlock-help" class="mute small">{{ t('access.codeHelp', { vm: vm.name }) }}</p>
        </div>
        <div v-if="mode === 'terminal'" class="field">
          <span class="legend">{{ t('access.key') }}</span>
          <div class="row">
            <label class="btn line pick">{{ keyName || t('access.chooseKey') }}<input class="sr" type="file" @change="pick" /></label>
            <button v-if="api.demo" type="button" class="plain" @click="keyName = 'sample_ed25519'; keyMissing = false">{{ t('access.sampleKey') }}</button>
          </div>
          <p v-if="keyMissing" class="error" role="alert">{{ t('access.keyMissing') }}</p>
          <p class="mute small">{{ t('access.keyHelp') }}</p>
          <p v-if="api.demo" class="small note">{{ t('access.sampleKeyNote') }}</p>
        </div>
        <button class="btn brass" type="submit" :disabled="busy">{{ t('access.submit', { vm: vm.name }) }}</button>
        <p v-if="api.demo" class="mute small">{{ t('demo.codeHint') }}</p>
      </template>
    </form>
  </dialog>
</template>

<style scoped>
dialog { margin: auto; padding: 0; border: 0; border-radius: 16px; width: min(480px, calc(100vw - 32px)); max-height: calc(100dvh - 32px); background: var(--panel); color: var(--ink); box-shadow: 0 24px 64px rgb(6 20 16 / 0.35); }
dialog::backdrop { background: rgb(8 28 23 / 0.55); }
dialog[open] { animation: rise 220ms var(--ease); }
@keyframes rise { from { transform: translateY(12px); } }
.sheet { display: grid; gap: 20px; padding: 24px; }
header { display: grid; grid-template-columns: auto 1fr auto; align-items: center; gap: 16px; }
h2 { font-size: 1.375rem; }
.x { background: none; border: 0; border-radius: 8px; width: 40px; height: 40px; display: grid; place-items: center; align-self: start; margin: -8px -8px 0 0; }
.x:hover { background: var(--sunk); }
fieldset { border: 0; padding: 0; display: grid; gap: 8px; }
legend { margin-bottom: 8px; }
.choice { display: grid; grid-template-columns: 20px 1fr; gap: 12px; align-items: start; padding: 12px; border: 1px solid var(--edge); border-radius: 8px; cursor: pointer; }
.choice.on { border-color: var(--act); box-shadow: inset 0 0 0 1px var(--act); background: color-mix(in srgb, var(--act) 6%, transparent); }
.choice.off { cursor: not-allowed; border-color: var(--line); background: var(--sunk); }
.choice input { width: 20px; height: 20px; margin-top: 2px; accent-color: var(--act); }
.choice small { display: block; font-size: 0.875rem; color: var(--mute); }
.code { font-size: 1.5rem; font-weight: 600; letter-spacing: 0.28em; max-width: 11ch; min-height: 48px; }
.pick { cursor: pointer; max-width: 100%; }
.pick:focus-within { outline: 3px solid var(--focus); outline-offset: 2px; }
.note { background: var(--warn-bg); border-radius: 8px; padding: 8px 12px; }
.btn.brass { min-height: 48px; }
@media (max-width: 859px) {
  dialog { margin: auto auto 0; width: 100vw; max-width: 100vw; border-radius: 16px 16px 0 0; }
  .sheet { padding: 20px 16px calc(20px + env(safe-area-inset-bottom)); }
}
</style>
