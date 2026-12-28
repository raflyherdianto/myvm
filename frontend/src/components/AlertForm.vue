<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '#api'
import { Refused, type AlertChoice, type Chat, type Field, type Settings } from '@/api/api'
import { locales, type Locale } from '@/i18n'

const props = defineProps<{ saved: Settings }>()
const emit = defineEmits<{ changed: [] }>()
const { t, locale } = useI18n()

const s = props.saved
/** Before anything was set up, the messages follow the language of the page. */
const fresh = !s.telegramSaved && !s.webhookHost
const form = reactive<AlertChoice>({
  lang: fresh ? (locale.value as Locale) : s.lang, telegramOn: s.telegramOn, telegramToken: '', telegramChat: s.telegramChat, webhookOn: s.webhookOn, webhookUrl: '',
  limitDisk: s.limitDisk, limitRam: s.limitRam, limitCpu: s.limitCpu,
})
const limits = ['limitDisk', 'limitRam', 'limitCpu'] as const
const busy = ref<'' | 'save' | 'test' | 'chats'>('')
const done = ref(false)
const lost = ref(false)
const wrong = ref<Field | null>(null)
const sent = ref<{ channel: string; ok: boolean; text: string }[]>([])
const chats = ref<Chat[] | null>(null)
const chatError = ref('')
const canFind = computed(() => props.saved.telegramSaved || form.telegramToken !== '')

/** Runs one request at a time and shows which field was refused. */
async function run(what: 'save' | 'test' | 'chats', work: () => Promise<void>) {
  if (busy.value) return
  busy.value = what
  done.value = lost.value = false
  wrong.value = null
  sent.value = []
  chatError.value = ''
  try {
    await work()
  } catch (e) {
    const r = e as Refused
    if (r.why === 'field') wrong.value = r.field
    else if (what === 'chats' && r.why !== 'server') chatError.value = t(`settings.results.${r.why}`)
    else lost.value = true
  }
  busy.value = ''
}
const save = () => run('save', async () => {
  await api.saveAlerts({ ...form })
  form.telegramToken = form.webhookUrl = ''
  done.value = true
  emit('changed')
})
const test = () => run('test', async () => {
  const out = await api.testAlerts({ ...form })
  sent.value = Object.entries(out).map(([channel, why]) => ({ channel, ok: !why, text: t(`settings.results.${why || 'ok'}`) }))
})
const find = () => run('chats', async () => {
  chats.value = null
  chats.value = await api.chats(form.telegramToken)
})
function pick(c: Chat) {
  form.telegramChat = c.id
  chats.value = null
}
</script>

<template>
  <form class="col" novalidate @submit.prevent="save">
    <label class="check"><input v-model="form.telegramOn" type="checkbox" />{{ t('settings.telegram') }}</label>
    <div v-if="form.telegramOn" class="two">
      <div class="field">
        <label for="s-token">{{ t('settings.telegramToken') }}</label>
        <input id="s-token" v-model="form.telegramToken" class="input" type="password" autocomplete="off" aria-describedby="s-token-help" :aria-invalid="wrong === 'telegramToken'" />
        <p id="s-token-help" :class="wrong === 'telegramToken' ? 'error' : 'mute'" class="small">{{ t(wrong === 'telegramToken' ? 'settings.wrong.telegramToken' : saved.telegramSaved ? 'settings.tokenSaved' : 'settings.tokenHelp') }}</p>
      </div>
      <div class="field">
        <label for="s-chat">{{ t('settings.telegramChat') }}</label>
        <div class="with"><input id="s-chat" v-model="form.telegramChat" class="input" autocomplete="off" aria-describedby="s-chat-help" :aria-invalid="wrong === 'telegramChat'" /><button class="btn line" type="button" :disabled="!canFind || busy !== ''" @click="find">{{ t('settings.findChat') }}</button></div>
        <p id="s-chat-help" :class="wrong === 'telegramChat' ? 'error' : 'mute'" class="small">{{ t(wrong === 'telegramChat' ? 'settings.wrong.telegramChat' : 'settings.chatHelp') }}</p>
        <div role="status">
          <p v-if="chatError" class="error small">{{ chatError }}</p>
          <p v-else-if="chats && !chats.length" class="small">{{ t('settings.noChats') }}</p>
          <ul v-else-if="chats" class="chats" :aria-label="t('settings.pickChat')"><li v-for="c in chats" :key="c.id"><button type="button" class="btn line" @click="pick(c)">{{ c.title || c.id }}</button></li></ul>
        </div>
      </div>
    </div>
    <p v-if="form.telegramOn && api.demo" class="small warn">{{ t('settings.sampleNote') }}</p>
    <label class="check"><input v-model="form.webhookOn" type="checkbox" />{{ t('settings.webhook') }}</label>
    <div v-if="form.webhookOn" class="field">
      <label for="s-hook">{{ t('settings.webhookUrl') }}</label>
      <input id="s-hook" v-model="form.webhookUrl" class="input" type="url" placeholder="https://" autocomplete="off" aria-describedby="s-hook-help" :aria-invalid="wrong === 'webhookUrl'" />
      <p id="s-hook-help" :class="wrong === 'webhookUrl' ? 'error' : 'mute'" class="small">{{ wrong === 'webhookUrl' ? t('settings.wrong.webhookUrl') : saved.webhookHost ? t('settings.webhookSaved', { host: saved.webhookHost }) : t('settings.webhookHelp') }}</p>
    </div>
    <fieldset v-if="form.telegramOn || form.webhookOn">
      <legend class="legend">{{ t('settings.messageLang') }}</legend>
      <div class="seg"><button v-for="[k, name] in locales" :key="k" type="button" :lang="k" :aria-pressed="form.lang === k" @click="form.lang = k">{{ name }}</button></div>
    </fieldset>
    <fieldset>
      <legend class="legend">{{ t('settings.limits') }}</legend>
      <div v-for="k in limits" :key="k" class="limit"><label :for="`s-${k}`">{{ t(`settings.${k}`) }}</label><input :id="`s-${k}`" v-model.number="form[k]" type="range" min="50" max="99" /><output :for="`s-${k}`">{{ form[k] }}%</output></div>
      <p class="mute small">{{ t('settings.limitsHelp') }}</p>
    </fieldset>
    <div class="row">
      <button class="btn" type="submit" :disabled="busy !== ''">{{ t('common.save') }}</button>
      <button class="btn line" type="button" :disabled="busy !== '' || (!form.telegramOn && !form.webhookOn)" @click="test">{{ t(busy === 'test' ? 'settings.sending' : 'settings.test') }}</button>
      <span role="status" class="said">{{ done ? t('common.saved') : '' }}</span>
    </div>
    <div role="status">
      <p v-if="lost" class="error">{{ t('server.noAnswer') }}</p>
      <ul v-if="sent.length" class="sent"><li v-for="r in sent" :key="r.channel" :class="r.ok ? 'said' : 'error'">{{ r.channel }}: {{ r.text }}</li></ul>
    </div>
  </form>
</template>

<style scoped>
.col { display: grid; gap: 16px; }
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; align-items: start; }
.check { display: inline-flex; align-items: center; gap: 10px; font-weight: 600; min-height: 32px; justify-self: start; }
.check input { width: 20px; height: 20px; accent-color: var(--act); }
.with { display: flex; gap: 8px; }
.with .input { flex: 1; min-width: 0; }
.chats { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 4px; }
.chats .btn { max-width: 100%; overflow-wrap: anywhere; }
.sent { display: grid; gap: 4px; }
fieldset { border: 0; padding: 0; min-width: 0; display: grid; gap: 4px; margin-top: 8px; }
fieldset .seg { justify-self: start; max-width: 100%; flex-wrap: wrap; margin-top: 2px; }
.limit { display: grid; grid-template-columns: 160px 1fr 48px; gap: 16px; align-items: center; min-height: 40px; }
.limit input { accent-color: var(--act); width: 100%; }
.limit output { text-align: right; font-weight: 700; }
.warn { background: var(--warn-bg); border-radius: 8px; padding: 10px 14px; }
.said { color: var(--ok); font-weight: 600; }
@media (max-width: 1099px) { .two { grid-template-columns: 1fr; } }
@media (max-width: 859px) {
  .limit { grid-template-columns: 1fr auto; gap: 0 12px; padding: 6px 0; }
  .limit input { grid-column: 1 / -1; grid-row: 2; height: 32px; }
}
</style>
