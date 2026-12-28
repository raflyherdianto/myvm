<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useSession } from '@/stores/session'
import { command } from '@/lib/command'
import CommandBox from './CommandBox.vue'
import KeyTag from './KeyTag.vue'
import RunHelp from './RunHelp.vue'

const { t } = useI18n()
const router = useRouter()
const session = useSession()
let timer = 0
async function retry() {
  await session.check()
  if (session.state !== 'unreachable') await router.replace({ path: router.currentRoute.value.fullPath, force: true })
}
onMounted(() => (timer = window.setInterval(retry, 5000)))
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <main class="down">
    <KeyTag :tag="0" :height="64" />
    <div role="alert">
      <h1>{{ t('server.title') }}</h1>
      <p>{{ t('server.body') }}</p>
    </div>
    <CommandBox :text="command.start" :where="t('run.hub')" />
    <RunHelp :vm="t('run.hub')" />
    <p class="mute" role="status">{{ t('server.retry') }}</p>
  </main>
</template>

<style scoped>
.down { min-height: 100dvh; display: grid; gap: 20px; align-content: center; justify-items: start; width: min(560px, 100%); margin: 0 auto; padding: 24px 16px; }
.down p { margin-top: 8px; }
.down .cmd { width: 100%; }
</style>
