<script setup lang="ts">
import { Check, LoaderCircle } from '@lucide/vue'
import { renderSVG } from 'uqr'
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { api } from '#api'
import { Refused } from '@/api/api'
import type { AccessMode } from '@/api/types'
import CommandBox from '@/components/CommandBox.vue'
import KeyTag from '@/components/KeyTag.vue'
import PageHead from '@/components/PageHead.vue'
import { useFormat } from '@/lib/format'
import { useRefusal } from '@/lib/refusal'
import { useFleet } from '@/stores/fleet'

const { t } = useI18n()
const fleet = useFleet()
const router = useRouter()
const { time } = useFormat()
const because = useRefusal()
const step = ref(0)
const names = computed(() => (ceiling.value === 'monitor' ? (['name', 'run'] as const) : (['name', 'run', 'scan'] as const)))
const name = ref(freeName())
const ceiling = ref<AccessMode>('monitor')
const modes: AccessMode[] = ['monitor', ...api.kinds]
const checked = ref(false)
const problem = computed(() => (!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(name.value) || name.value.length > 40 ? 'add.nameBad' : step.value === 0 && fleet.vmById(name.value) ? 'add.nameTaken' : ''))
const refused = ref('')
const busy = ref(false)
const ticket = ref({ token: '', hub: '', until: 0 })
const expired = computed(() => ticket.value.until <= fleet.now)
/** The settings stay in .env, so that "docker compose up -d" also works after an update. */
const command = computed(() => `mkdir -p ~/myvm-agent && cd ~/myvm-agent
curl -fsSL ${location.origin}/agent.yml -o compose.yml
cat > .env <<END
MYVM_HUB=${ticket.value.hub}
MYVM_TOKEN=${ticket.value.token}
MYVM_MODE=${ceiling.value}
END
docker compose up -d`)
/** The key for the authenticator app. It is only kept on this page, and only until it is left. */
const key = ref<{ secret: string; uri: string } | null>(null)
const qr = computed(() => (key.value ? renderSVG(key.value.uri, { border: 2, whiteColor: '#ffffff', blackColor: '#10231e' }) : ''))
const gone = ref(false)
const trouble = ref('')
const code = ref('')
const wrong = ref(false)
const heading = ref<HTMLElement>()

function freeName() {
  let n = fleet.vms.length + 1
  while (fleet.vmById(`vm-${n}`)) n++
  return `vm-${n}`
}
async function go(n: number) {
  step.value = n
  await nextTick()
  heading.value?.focus()
}
async function create() {
  checked.value = true
  refused.value = ''
  if (problem.value || busy.value) return
  busy.value = true
  try {
    ticket.value = await api.enrol(name.value)
    await go(1)
  } catch (e) {
    const why = e instanceof Refused ? e.why : 'server'
    refused.value = why === 'taken' ? 'add.nameTaken' : why === 'name' ? 'add.nameBad' : why === 'agent-address' ? 'add.noAddress' : 'server.noAnswer'
  } finally {
    busy.value = false
  }
}
/** The page moves on by itself when the agent has connected. The mode set on the VM counts. */
watch(() => fleet.vmById(name.value), async (vm) => {
  if (vm?.link !== 'live' || step.value !== 1) return
  if (vm.ceiling === 'monitor' || vm.hasKey) return finish()
  await go(2)
  await show()
})
async function show() {
  trouble.value = ''
  busy.value = true
  try {
    key.value = await api.newKey(name.value, ticket.value.token)
  } catch (e) {
    fail(e)
  } finally {
    busy.value = false
  }
}
async function confirm() {
  if (busy.value || code.value.length !== 6) return
  wrong.value = false
  trouble.value = ''
  busy.value = true
  try {
    await api.confirmKey(name.value, ticket.value.token, code.value)
    finish()
  } catch (e) {
    code.value = ''
    if (e instanceof Refused && e.why === 'wrong') wrong.value = true
    else fail(e)
  } finally {
    busy.value = false
  }
}
/** A key is shown once, during the first connection. After that only the VM itself can make one. */
function fail(e: unknown) {
  if (e instanceof Refused && e.why === 'no-offer') {
    key.value = null
    gone.value = true
  } else trouble.value = because(e, name.value)
}
function finish() {
  step.value = names.value.length
  key.value = null
  router.push(`/vms/${name.value}`)
}
</script>

<template>
  <div class="stack">
    <PageHead :title="fleet.vms.length ? t('add.title') : t('add.firstTitle')"><template #before><KeyTag :tag="fleet.vmById(name)?.tag ?? fleet.vms.length" /></template></PageHead>
    <ol class="steps">
      <li v-for="(s, i) in names" :key="s" :class="{ on: step === i, past: step > i }" :aria-current="step === i ? 'step' : undefined"><span><Check v-if="step > i" :size="16" aria-hidden="true" /><template v-else>{{ i + 1 }}</template></span>{{ t(`add.steps.${s}`) }}</li>
    </ol>

    <form v-if="step === 0" class="panel box" novalidate @submit.prevent="create">
      <div class="field">
        <label for="a-name">{{ t('add.name') }}</label>
        <input id="a-name" v-model="name" class="input" autocomplete="off" autocapitalize="off" spellcheck="false" :aria-invalid="checked && !!problem" aria-describedby="a-help" />
        <p v-if="checked && problem" class="error" role="alert">{{ t(problem) }}</p>
        <p id="a-help" class="mute small">{{ t('add.nameHelp') }}</p>
      </div>
      <fieldset>
        <legend class="legend">{{ t('add.ceiling') }}</legend>
        <label v-for="m in modes" :key="m" class="choice" :class="{ on: ceiling === m }"><input v-model="ceiling" type="radio" name="ceiling" :value="m" /><span><b>{{ t(`access.${m}`) }}</b><small>{{ t(`access.${m}Help`) }}</small></span></label>
        <p class="mute small">{{ t('add.ceilingHelp') }}</p>
      </fieldset>
      <p v-if="refused" class="error" role="alert">{{ t(refused) }}</p>
      <button class="btn" type="submit" :disabled="busy">{{ t('add.next') }}</button>
    </form>

    <section v-else-if="step === 1" class="panel box wide">
      <h2 ref="heading" tabindex="-1">{{ t('add.run', { name }) }}</h2>
      <p>{{ t('add.runHelp') }}</p>
      <CommandBox :text="command" />
      <details><summary>{{ t('add.denied') }}</summary><p class="small">{{ t('add.deniedHelp') }}</p><CommandBox text="cd ~/myvm-agent && sudo docker compose up -d" /></details>
      <p v-if="expired" class="error" role="alert">{{ t('add.expired') }}</p>
      <p v-else class="wait" role="status"><LoaderCircle :size="20" aria-hidden="true" />{{ t('add.waiting', { name }) }}</p>
      <p v-if="!expired" class="mute small">{{ t('add.until', { time: time(ticket.until) }) }}</p>
      <div class="row">
        <button v-if="api.demo" class="btn" @click="api.demo.connect(name, ceiling)">{{ t('add.simulate') }}</button>
        <button v-if="expired" class="btn" :disabled="busy" @click="create">{{ t('add.again') }}</button>
        <button class="btn line" @click="go(0)">{{ t('common.back') }}</button>
        <span v-if="api.demo" class="mute small">{{ t('demo.label') }}</span>
      </div>
    </section>

    <section v-else-if="step === 2 && !key" class="panel box wide">
      <h2 ref="heading" tabindex="-1">{{ t('add.scan') }}</h2>
      <template v-if="gone">
        <p>{{ t('add.noQr', { name }) }}</p>
        <CommandBox text="docker exec -it myvm-agent agent new-qr" />
        <RouterLink class="btn" :to="`/vms/${name}`">{{ t('add.toVm', { name }) }}</RouterLink>
      </template>
      <template v-else-if="trouble">
        <p class="error" role="alert">{{ trouble }}</p>
        <button class="btn" :disabled="busy" @click="show">{{ t('common.retry') }}</button>
      </template>
      <p v-else class="wait" role="status"><LoaderCircle :size="20" aria-hidden="true" />{{ t('add.making') }}</p>
    </section>

    <form v-else-if="step === 2 && key" class="panel box scan" @submit.prevent="confirm">
      <div class="qr" role="img" :aria-label="t('add.qrAlt')" v-html="qr" />
      <div class="col">
        <h2 ref="heading" tabindex="-1">{{ t('add.scan') }}</h2>
        <p>{{ t('add.scanHelp') }}</p>
        <a class="btn line here" :href="key.uri">{{ t('add.onPhone') }}</a>
        <details><summary>{{ t('add.byHand') }}</summary><p class="small">{{ t('add.byHandHelp', { name }) }}</p><CommandBox :text="key.secret" /></details>
        <div class="field">
          <label for="a-code">{{ t('add.confirm') }}</label>
          <input id="a-code" v-model="code" class="input code" inputmode="numeric" autocomplete="one-time-code" maxlength="6" pattern="[0-9]{6}" required :aria-invalid="wrong" @input="code = code.replace(/\D/g, '')" />
          <p v-if="wrong" class="error" role="alert">{{ t('access.wrongHelp') }}</p>
          <p v-if="trouble" class="error" role="alert">{{ trouble }}</p>
          <p v-if="api.demo" class="mute small">{{ t('demo.codeHint') }}</p>
        </div>
        <button class="btn" type="submit" :disabled="busy">{{ t('add.finish') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.steps { display: flex; flex-wrap: wrap; gap: 8px 32px; }
.steps li { display: flex; align-items: center; gap: 10px; color: var(--mute); font-weight: 600; }
.steps span { width: 28px; height: 28px; border-radius: 50%; display: grid; place-items: center; border: 1px solid var(--edge); font-size: 0.875rem; }
.steps .on { color: var(--ink); }
.steps .on span, .steps .past span { background: var(--act); color: var(--on-act); border-color: transparent; }
.box { padding: 28px; display: grid; gap: 24px; justify-items: start; max-width: 640px; }
.box.wide { max-width: 820px; }
.box .field, .box fieldset, .box .cmd { width: 100%; }
h2:focus { outline: none; }
fieldset { border: 0; padding: 0; display: grid; gap: 8px; }
legend { margin-bottom: 8px; }
.choice { display: grid; grid-template-columns: 20px 1fr; gap: 12px; padding: 12px; border: 1px solid var(--edge); border-radius: 8px; cursor: pointer; }
.choice.on { border-color: var(--act); box-shadow: inset 0 0 0 1px var(--act); background: color-mix(in srgb, var(--act) 6%, transparent); }
.choice input { width: 20px; height: 20px; margin-top: 2px; accent-color: var(--act); }
.choice small { display: block; font-size: 0.875rem; color: var(--mute); }
.wait { display: flex; align-items: center; gap: 10px; font-weight: 600; }
.wait svg { animation: turn 1.2s linear infinite; color: var(--link); }
@keyframes turn { to { transform: rotate(360deg); } }
.scan { grid-template-columns: 240px 1fr; gap: 32px; max-width: 820px; align-items: start; }
.qr { width: 240px; border-radius: 8px; overflow: hidden; border: 1px solid var(--line); }
.qr :deep(svg) { width: 100%; height: auto; }
.col { display: grid; gap: 16px; justify-items: start; }
.code { font-size: 1.5rem; font-weight: 600; letter-spacing: 0.28em; max-width: 11ch; min-height: 48px; }
details { width: 100%; display: grid; gap: 8px; }
details[open] > summary { margin-bottom: 8px; }
/** Only a phone can open the app that sits on the same device. */
.here { display: none; }
@media (hover: none) and (pointer: coarse) { .here { display: inline-flex; } }
@media (max-width: 859px) {
  .box { padding: 20px 16px; }
  .steps { gap: 8px 18px; font-size: 0.9375rem; }
  .scan { grid-template-columns: 1fr; justify-items: center; }
  .col { width: 100%; }
}
</style>
