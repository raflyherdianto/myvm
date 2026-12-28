<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '#api'
import { Refused, type Settings } from '@/api/api'
import { useFormat } from '@/lib/format'
import { useFleet } from '@/stores/fleet'

const props = defineProps<{ saved: Settings }>()
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const { ago } = useFormat()
const fleet = useFleet()
const url = ref('')
const busy = ref(false)
const error = ref('')
const done = ref(false)
const beat = computed(() => props.saved.heartbeat)

async function save(address: string) {
  busy.value = true
  error.value = ''
  done.value = false
  try {
    await api.saveHeartbeat(address)
    url.value = ''
    done.value = true
    emit('changed')
  } catch (e) {
    error.value = t((e as Refused).why === 'field' ? 'settings.wrong.heartbeatUrl' : 'server.noAnswer')
  }
  busy.value = false
}
</script>

<template>
  <form class="col" novalidate @submit.prevent="save(url)">
    <p v-if="!saved.heartbeatHost" class="warn">{{ t('settings.heartbeatOff', { vm: fleet.vms.find((v) => v.isHub)?.name ?? 'MyVM' }) }}</p>
    <p v-else-if="beat.at && beat.why" class="warn">{{ t('settings.heartbeatBad', { host: saved.heartbeatHost, why: t(`settings.results.${beat.why}`) }) }}</p>
    <p v-else>{{ t('settings.heartbeatOn', { host: saved.heartbeatHost }) }} <span v-if="beat.at" class="mute">{{ t('settings.heartbeatLast', { when: ago(beat.at) }) }}</span></p>
    <div class="field">
      <label for="s-beat">{{ t('settings.heartbeatUrl') }}</label>
      <input id="s-beat" v-model="url" class="input" type="url" placeholder="https://hc-ping.com/..." autocomplete="off" :aria-describedby="error ? 's-beat-error' : undefined" :aria-invalid="error !== ''" />
      <p v-if="error" id="s-beat-error" class="error small" role="alert">{{ error }}</p>
      <p v-else-if="saved.heartbeatHost" class="mute small">{{ t('settings.heartbeatKept') }}</p>
    </div>
    <div class="row">
      <button class="btn" type="submit" :disabled="!url || busy">{{ t('common.save') }}</button>
      <button v-if="saved.heartbeatHost" class="btn line" type="button" :disabled="busy" @click="save('')">{{ t('settings.heartbeatStop') }}</button>
      <span role="status" class="said">{{ done ? t('common.saved') : '' }}</span>
    </div>
  </form>
</template>

<style scoped>
.col { display: grid; gap: 16px; }
.warn { background: var(--warn-bg); border-radius: 8px; padding: 10px 14px; }
.said { color: var(--ok); font-weight: 600; }
</style>
