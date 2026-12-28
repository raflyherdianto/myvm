<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { api } from '#api'
import { Refused } from '@/api/api'
import CommandBox from '@/components/CommandBox.vue'
import RunHelp from '@/components/RunHelp.vue'
import { command } from '@/lib/command'
import KeyTag from '@/components/KeyTag.vue'
import { setLocale, type Locale } from '@/i18n'
import { useFormat } from '@/lib/format'
import { useFleet } from '@/stores/fleet'
import { useSession } from '@/stores/session'

const { t, locale } = useI18n()
const { time, date } = useFormat()
const router = useRouter()
const session = useSession()
const fleet = useFleet()
const step = ref<'who' | 'code'>('who')
const user = ref('')
const pass = ref('')
const code = ref('')
const left = ref(0)
const busy = ref(false)
const error = ref<'missing' | 'wrong' | 'wrongCode' | 'expired' | 'server' | ''>('')
const blocked = computed(() => !!session.block && (session.block.until === null || session.block.until > fleet.now))
const until = computed(() => {
  const at = session.block?.until ?? 0
  return at - fleet.now > 12 * 3600000 ? date(at) : time(at)
})
const codeField = ref<HTMLInputElement>()
const nameField = ref<HTMLInputElement>()

/** Sends one step. A refusal becomes a sentence on the page. */
async function send(what: () => Promise<void>, wrong: 'wrong' | 'wrongCode'): Promise<boolean> {
  busy.value = true
  error.value = ''
  try {
    await what()
    return true
  } catch (e) {
    const no = e instanceof Refused ? e : new Refused('server')
    left.value = no.left
    if (no.why === 'blocked') session.block = { until: no.until }
    else if (no.why === 'expired') await restart('expired')
    else error.value = no.why === 'wrong' ? wrong : 'server'
    return false
  } finally {
    busy.value = false
  }
}
async function restart(why: 'expired' | '' = '') {
  step.value = 'who'
  code.value = ''
  error.value = why
  await nextTick()
  nameField.value?.focus()
}
async function first() {
  if (busy.value) return
  if (!user.value || !pass.value) return void (error.value = 'missing')
  if (!(await send(() => api.password(user.value, pass.value), 'wrong'))) return
  pass.value = ''
  step.value = 'code'
  await nextTick()
  codeField.value?.focus()
}
async function second() {
  if (busy.value || code.value.length !== 6) return
  if (await send(() => api.code(code.value), 'wrongCode')) {
    session.state = 'in'
    await router.push('/')
    return
  }
  code.value = ''
  codeField.value?.focus()
}
</script>

<template>
  <main class="login">
    <div class="hooks" aria-hidden="true"><KeyTag v-for="n in 4" :key="n" :tag="n - 1" :height="64" hook /></div>
    <div class="card">
      <h1>{{ t('login.title') }}</h1>
      <div v-if="blocked" class="col" role="alert"><h2>{{ t('login.blocked') }}</h2><template v-if="session.block?.until"><p>{{ t('login.blockedBody', { time: until }) }}</p></template><template v-else><p>{{ t('login.blockedForever') }}</p><CommandBox :text="command.unban" :where="t('run.hub')" /><RunHelp :vm="t('run.hub')" /></template></div>
      <form v-else-if="step === 'who'" class="col" novalidate @submit.prevent="first">
        <div class="field"><label for="l-user">{{ t('login.username') }}</label><input id="l-user" ref="nameField" v-model="user" class="input" autocomplete="username" autocapitalize="off" /></div>
        <div class="field"><label for="l-pass">{{ t('login.password') }}</label><input id="l-pass" v-model="pass" class="input" type="password" autocomplete="current-password" :aria-invalid="error === 'wrong'" /></div>
        <p v-if="error" class="error" role="alert">{{ error === 'wrong' ? t('login.wrong', left) : error === 'server' ? t('server.noAnswer') : t(`login.${error}`) }}</p>
        <button class="btn" :disabled="busy">{{ t('login.next') }}</button>
      </form>
      <form v-else class="col" @submit.prevent="second">
        <div class="field"><label for="l-code">{{ t('login.code') }}</label><input id="l-code" ref="codeField" v-model="code" class="input code" inputmode="numeric" autocomplete="one-time-code" maxlength="6" pattern="[0-9]{6}" required :aria-invalid="error === 'wrongCode'" @input="code = code.replace(/\D/g, '')" /><p class="mute small">{{ t('login.codeHelp') }}</p></div>
        <p v-if="error" class="error" role="alert">{{ error === 'server' ? t('server.noAnswer') : t('login.wrongCode', left) }}</p>
        <div class="row"><button class="btn" :disabled="busy">{{ t('login.submit') }}</button><button type="button" class="btn line" @click="restart()">{{ t('common.back') }}</button></div>
      </form>
      <p class="mute small">{{ t('login.after') }}</p>
      <details><summary>{{ t('login.forgot') }}</summary><p class="small">{{ t('login.forgotBody') }} {{ t('guide.password.why') }}</p><CommandBox :text="command.password" :where="t('run.hub')" /><RunHelp :vm="t('run.hub')" /></details>
    </div>
    <footer>
      <p v-if="api.demo">{{ t('demo.loginHint') }}</p>
      <div class="langs"><button v-for="[k, n] in ([['en', 'English'], ['id', 'Bahasa Indonesia']] as [Locale, string][])" :key="k" :lang="k" :aria-pressed="locale === k" @click="setLocale(k)">{{ n }}</button></div>
    </footer>
  </main>
</template>

<style scoped>
.login { min-height: 100dvh; display: grid; justify-items: center; align-content: center; background: var(--rail); color: var(--on-rail); padding: 24px 16px; }
.hooks { display: flex; gap: 40px; justify-content: center; border-top: 4px solid var(--rail-line); width: min(420px, 100%); padding-bottom: 28px; }
.card { width: min(420px, 100%); background: var(--panel); color: var(--ink); border-radius: 16px; padding: 28px; display: grid; gap: 20px; }
.col { display: grid; gap: 16px; }
.col > .btn { width: 100%; min-height: 48px; }
.code { font-size: 1.5rem; font-weight: 600; letter-spacing: 0.28em; max-width: 11ch; min-height: 48px; }
summary { color: var(--link); font-weight: 600; min-height: 32px; }
details p { margin: 8px 0; }
footer { width: min(420px, 100%); margin-top: 20px; display: grid; gap: 12px; font-size: 0.875rem; color: var(--on-rail-mute); }
.langs { display: flex; gap: 4px; margin-left: -10px; }
.langs button { background: none; border: 0; color: var(--on-rail); padding: 8px 10px; min-height: 40px; border-radius: 8px; }
.langs button:hover { background: var(--rail-up); }
.langs button[aria-pressed='true'] { font-weight: 700; text-decoration: underline; text-underline-offset: 0.3em; }
</style>
