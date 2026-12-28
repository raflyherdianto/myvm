<script setup lang="ts">
import { ArrowLeft, Lock, ShieldAlert, X } from '@lucide/vue'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave, useRoute } from 'vue-router'
import { api } from '#api'
import { Refused, type Shell, type ShellEnd, type Why } from '@/api/api'
import CommandBox from '@/components/CommandBox.vue'
import KeyTag from '@/components/KeyTag.vue'
import PageHead from '@/components/PageHead.vue'
import { useRefusal } from '@/lib/refusal'
import { recall, remember } from '@/ssh/memory'
import type { Screen } from '@/ssh/screen'
import { useAccess } from '@/stores/access'
import { useFleet } from '@/stores/fleet'
import NotFoundView from './NotFoundView.vue'

const { t } = useI18n()
const route = useRoute()
const fleet = useFleet()
const access = useAccess()
const because = useRefusal()
const vm = computed(() => fleet.vmById(String(route.params.vm)))
const open = computed(() => !!vm.value && access.has(vm.value.id, 'terminal'))

/** form: who and with which key. dark: the terminal is on the page, connected or just ended. */
const step = ref<'form' | 'dark' | 'changed'>('form')
const state = ref<'connecting' | 'first' | 'on' | 'over'>('connecting')
const user = ref('')
const keyName = ref('')
const keyMissing = ref(false)
const passphrase = ref('')
const locked = ref(false) // the key has a passphrase
const problem = ref('')
const shown = ref('') // the fingerprint of a server that is new or different
const el = ref<HTMLElement>()
const passField = ref<HTMLInputElement>()
const sticky = ref(false)
const area = ref<Record<string, string>>({})

// Not reactive on purpose: the key stays in this one place, and is wiped from it.
let key = new Uint8Array()
let shell: Shell | null = null
let screen: Screen | null = null

const kindFiles: Record<string, string> = { 'ssh-rsa': 'rsa', 'ssh-ed25519': 'ed25519' }
/** Where people keep the keys they use for SSH. The window for choosing a file hides these folders. */
const places = computed(() => [
  { on: 'keyWindows', path: '%USERPROFILE%\\.ssh' },
  { on: 'keyWsl', path: `\\\\wsl.localhost\\Ubuntu\\home\\${t('terminal.you')}\\.ssh` },
  { on: 'keyMac', path: '~/.ssh' },
])
const compare = computed(() => `ssh-keygen -lf /etc/ssh/ssh_host_${kindFiles[shown.value.split(' ')[0]] ?? 'ecdsa'}_key.pub`)
const print = (hostKey: string) => hostKey.split(' ')[1] ?? t('terminal.unknownKey')

async function pick(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  if (!file) return
  setKey(new Uint8Array(await file.slice(0, 65536).arrayBuffer()), file.name)
}
function setKey(bytes: Uint8Array<ArrayBuffer>, name: string) {
  key.fill(0)
  key = bytes
  keyName.value = name
  passphrase.value = problem.value = ''
  keyMissing.value = locked.value = false
}
const sample = () => setKey(new Uint8Array(1), 'sample_ed25519')
function hangUp() {
  shell?.close()
  screen?.close()
  shell = screen = null
}
function back() {
  hangUp()
  step.value = 'form'
}
function forget() {
  back()
  setKey(new Uint8Array(), '')
}

async function connect() {
  if (!vm.value) return
  keyMissing.value = !key.length
  if (keyMissing.value) return
  const { id } = vm.value
  hangUp()
  problem.value = ''
  user.value = user.value.trim()
  step.value = 'dark'
  state.value = 'connecting'
  sticky.value = false
  const { openScreen } = await import('@/ssh/screen')
  await nextTick()
  if (!el.value) return
  const mine = await openScreen(el.value, { typed: (b) => state.value === 'on' && shell?.write(b), size: (cols, rows) => state.value === 'on' && shell?.resize(cols, rows) })
  if (!el.value || step.value !== 'dark') return mine.close()
  screen = mine
  mine.onCtrl((on) => (sticky.value = on))
  const { hostKey } = recall(id)
  shell = api.shell(id, { user: user.value, key, passphrase: passphrase.value, hostKey, cols: mine.cols, rows: mine.rows }, {
    output: (bytes, done) => mine.write(bytes, done),
    first(now) {
      shown.value = now
      state.value = 'first'
    },
    ready() {
      remember(id, { user: user.value, hostKey: hostKey || shown.value })
      state.value = 'on'
      shell?.resize(mine.cols, mine.rows)
      mine.focus()
    },
    ended: (why, now) => void ended(why, now),
  })
}
function trust() {
  state.value = 'connecting'
  shell?.trust()
}
async function ended(why: ShellEnd, now: string) {
  shell = null
  if (!vm.value) return
  if (why === 'locked') return access.close(vm.value.id, 'expired')
  problem.value = explain(why)
  if (state.value === 'on') {
    state.value = 'over'
    return screen?.stop()
  }
  hangUp()
  if (why === 'host-key') {
    shown.value = now
    step.value = 'changed'
    return
  }
  step.value = 'form'
  if (why !== 'passphrase' && why !== 'wrong-passphrase') return
  locked.value = true
  passphrase.value = ''
  await nextTick()
  passField.value?.focus()
}
function explain(why: ShellEnd) {
  const names = { vm: vm.value?.name ?? '', user: user.value }
  if (why === '') return ''
  if (['passphrase', 'wrong-passphrase', 'key', 'user', 'ssh', 'lost'].includes(why)) return t(`terminal.why.${why}`, names)
  return because(new Refused(why as Why), names.vm)
}
/** The admin compared the fingerprint. Without one, the next connection asks like the first. */
function accept() {
  if (vm.value) remember(vm.value.id, { user: user.value, hostKey: shown.value })
  void connect()
}
async function paste() {
  const s = await navigator.clipboard.readText().catch(() => '')
  if (s) screen?.paste(s)
  screen?.focus()
}

/** On a phone the terminal fills what the keyboard leaves free. */
function fill() {
  const v = window.visualViewport
  if (v) area.value = { '--top': `${v.offsetTop}px`, '--tall': `${v.height}px` }
}
fill()
window.visualViewport?.addEventListener('resize', fill)
window.visualViewport?.addEventListener('scroll', fill)

const live = () => step.value === 'dark' && state.value === 'on'
const warn = (e: BeforeUnloadEvent) => live() && e.preventDefault()
window.addEventListener('beforeunload', warn)
onBeforeRouteLeave(() => !live() || !open.value || window.confirm(t('terminal.leave')))
watch(() => vm.value?.id, (id) => (user.value = id ? recall(id).user : ''), { immediate: true })
watch(open, (is) => !is && forget())
onBeforeUnmount(() => {
  forget()
  window.removeEventListener('beforeunload', warn)
  window.visualViewport?.removeEventListener('resize', fill)
  window.visualViewport?.removeEventListener('scroll', fill)
})
</script>

<template>
  <NotFoundView v-if="!vm" />
  <div v-else class="stack">
    <RouterLink class="up" :to="`/vms/${vm.id}`"><ArrowLeft :size="18" aria-hidden="true" />{{ vm.name }}</RouterLink>
    <PageHead :title="t('terminal.title')"><template #before><KeyTag :tag="vm.tag" /></template></PageHead>

    <section v-if="open && step === 'dark'" class="term log" :class="{ busy: state !== 'over' }" :style="area" :aria-label="t('terminal.screen', { vm: vm.name })">
      <div class="bar">
        <b>{{ user }}@{{ vm.name }}</b>
        <button type="button" @click="back"><X :size="18" aria-hidden="true" />{{ t('terminal.close') }}</button>
      </div>
      <div class="screen"><div ref="el" class="fit" /></div>
      <div v-if="state === 'on'" class="keys" role="group" :aria-label="t('terminal.keys')" @mousedown.prevent>
        <button type="button" @click="screen?.press('esc')">Esc</button>
        <button type="button" @click="screen?.press('tab')">Tab</button>
        <button type="button" :aria-pressed="sticky" @click="screen?.ctrl()">Ctrl</button>
        <button type="button" :aria-label="t('terminal.up')" @click="screen?.press('up')">↑</button>
        <button type="button" :aria-label="t('terminal.down')" @click="screen?.press('down')">↓</button>
        <button type="button" :aria-label="t('terminal.left')" @click="screen?.press('left')">←</button>
        <button type="button" :aria-label="t('terminal.right')" @click="screen?.press('right')">→</button>
        <button type="button" @click="paste">{{ t('terminal.paste') }}</button>
      </div>
      <div v-if="state === 'connecting'" class="over" role="status">{{ t('terminal.connecting', { vm: vm.name }) }}</div>
      <div v-else-if="state === 'first'" class="over">
        <h2>{{ t('terminal.firstTitle', { vm: vm.name }) }}</h2>
        <p>{{ t('terminal.firstBody') }}</p>
        <p class="print">{{ print(shown) }}</p>
        <p>{{ t('terminal.firstCheck') }}</p>
        <CommandBox :text="compare" :where="vm.name" />
        <div class="row">
          <button class="btn brass" @click="trust">{{ t('terminal.trust') }}</button>
          <button class="btn quiet" @click="back">{{ t('terminal.cancel') }}</button>
        </div>
      </div>
      <div v-else-if="state === 'over'" class="done" role="status">
        <span>{{ problem || t('terminal.ended') }}</span>
        <button class="btn brass" @click="connect">{{ t('terminal.again') }}</button>
      </div>
    </section>

    <section v-else-if="open && step === 'changed'" class="card" role="alert">
      <h2 class="danger"><ShieldAlert :size="24" aria-hidden="true" />{{ t('terminal.changedTitle', { vm: vm.name }) }}</h2>
      <p>{{ t('terminal.changedBody') }}</p>
      <dl><dt>{{ t('terminal.before') }}</dt><dd class="print">{{ print(recall(vm.id).hostKey) }}</dd><dt>{{ t('terminal.now') }}</dt><dd class="print">{{ print(shown) }}</dd></dl>
      <CommandBox v-if="shown" :text="compare" :where="vm.name" />
      <div class="row">
        <button class="btn" @click="step = 'form'">{{ t('terminal.cancel') }}</button>
        <button class="plain" @click="accept">{{ t('terminal.trustNew') }}</button>
      </div>
    </section>

    <form v-else-if="open" class="card" @submit.prevent="connect">
      <h2>{{ t('terminal.loginTitle', { vm: vm.name }) }}</h2>
      <div class="field">
        <label for="ssh-user">{{ t('terminal.user') }}</label>
        <input id="ssh-user" v-model="user" class="input" required maxlength="64" pattern="\s*[^\s]+\s*" autocapitalize="off" autocomplete="off" autocorrect="off" spellcheck="false" aria-describedby="ssh-user-help" />
        <p id="ssh-user-help" class="mute small">{{ t('terminal.userHelp') }}</p>
      </div>
      <div class="field">
        <span class="legend">{{ t('terminal.key') }}</span>
        <div class="row">
          <label class="btn line pick">{{ keyName || t('terminal.chooseKey') }}<input class="sr" type="file" :aria-label="t('terminal.key')" @change="pick" /></label>
          <button v-if="api.demo" type="button" class="plain" @click="sample">{{ t('terminal.sampleKey') }}</button>
        </div>
        <p v-if="keyMissing" class="error" role="alert">{{ t('terminal.keyMissing') }}</p>
        <p class="mute small">{{ t('terminal.keyHelp') }}</p>
        <details class="where"><summary>{{ t('terminal.whereKey') }}</summary>
          <p>{{ t('terminal.whereKeyHelp') }}</p>
          <dl><template v-for="p in places" :key="p.on"><dt>{{ t(`terminal.${p.on}`) }}</dt><dd><CommandBox :text="p.path" /></dd></template></dl>
        </details>
        <p v-if="api.demo" class="small note">{{ t('terminal.sampleKeyNote') }}</p>
      </div>
      <div v-if="locked" class="field">
        <label for="ssh-pass">{{ t('terminal.passphrase') }}</label>
        <input id="ssh-pass" ref="passField" v-model="passphrase" class="input" type="password" required autocomplete="off" />
      </div>
      <p v-if="problem" class="error" role="alert">{{ problem }}</p>
      <button class="btn brass" type="submit">{{ t('terminal.connect') }}</button>
    </form>

    <section v-else class="shut">
      <Lock :size="32" aria-hidden="true" />
      <template v-if="!access.allows(vm, 'terminal')"><h2>{{ t('terminal.notAllowed', { vm: vm.name }) }}</h2><p>{{ t('terminal.notAllowedBody', { mode: t(`access.${vm.ceiling}`) }) }}</p><RouterLink class="btn brass" :to="{ path: '/guide', query: { vm: vm.id, mode: 'terminal' }, hash: '#mode' }">{{ t('access.allow') }}</RouterLink></template>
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
.card { display: grid; gap: 20px; justify-items: start; max-width: 560px; }
.card > .field, .card > .cmd, .card > dl { width: 100%; }
.where dl { display: grid; grid-template-columns: minmax(0, 1fr); gap: 4px; }
.where dt { margin-top: 8px; font-size: 0.875rem; }
.where p { margin: 8px 0 4px; }
.card h2 { font-size: 1.375rem; }
.danger { display: flex; gap: 10px; align-items: center; color: var(--crit); }
.pick { cursor: pointer; max-width: 100%; }
.pick:focus-within { outline: 3px solid var(--focus); outline-offset: 2px; }
.note { background: var(--warn-bg); border-radius: 8px; padding: 8px 12px; }
.print { font-family: var(--mono); overflow-wrap: anywhere; }
dl { display: grid; grid-template-columns: auto 1fr; gap: 4px 16px; }
dt { color: var(--mute); }

.term { position: relative; background: var(--log); color: var(--log-ink); border-radius: 12px; overflow: hidden; height: calc(100dvh - 190px); min-height: 340px; display: flex; flex-direction: column; }
.bar { display: flex; align-items: center; justify-content: space-between; min-height: 40px; background: #3a2d28; padding: 0 8px 0 20px; font-size: 0.875rem; }
.bar button, .keys button { background: none; border: 0; border-radius: 6px; color: inherit; font-weight: 600; min-height: 32px; padding: 0 10px; display: inline-flex; align-items: center; justify-content: center; gap: 6px; }
.bar button:hover { background: #55443d; }
.screen { flex: 1; min-height: 0; padding: 12px 8px 8px 20px; }
.fit { height: 100%; overflow: hidden; font: 400 0.9375rem/1 var(--mono); }
.keys { display: none; }
.over { position: absolute; inset: 40px 0 0; overflow: auto; background: var(--log); display: grid; gap: 14px; justify-items: start; align-content: start; padding: 24px 20px; }
.over h2 { font-size: 1.375rem; }
.over p { max-width: 62ch; }
.over .cmd { background: #2a201c; max-width: 100%; }
.quiet { background: transparent; border-color: var(--log-mute); color: var(--log-ink); }
.done { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 12px; background: #3a2d28; padding: 10px 12px 10px 20px; }

.shut { display: grid; justify-items: center; align-content: center; gap: 12px; text-align: center; min-height: 420px; padding: 32px 16px; border-radius: 12px; background: var(--rail); color: var(--on-rail); }
.shut h2 { font-size: 1.625rem; }
.shut p { max-width: 48ch; color: var(--on-rail-mute); }
.shut .btn { margin-top: 12px; }
@media (pointer: coarse) {
  .keys { display: flex; background: #3a2d28; padding: 2px 4px; }
  .keys button { flex: 1 1 auto; min-height: 44px; min-width: 0; padding: 0 4px; font-size: 0.8125rem; }
  .keys button[aria-pressed='true'] { background: var(--brass); color: var(--on-brass); }
  .bar button { min-height: 44px; }
}
@media (max-width: 859px) {
  .up { margin-bottom: -12px; min-height: 44px; }
  .term { height: calc(100dvh - 300px); }
  .term.busy { position: fixed; z-index: 15; inset: var(--top, 0) 0 auto; height: var(--tall, 100dvh); min-height: 0; border-radius: 0; padding: env(safe-area-inset-top) 0 env(safe-area-inset-bottom); }
  .screen { padding: 8px 4px 4px 8px; }
  .fit { font-size: 0.8125rem; }
  .shut { min-height: 340px; }
}
</style>
