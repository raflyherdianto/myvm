import { useI18n } from 'vue-i18n'
import { Refused, type Why } from '@/api/api'

const known: Partial<Record<Why, string>> = {
  locked: 'refused.locked', mode: 'access.monitorOnly', 'no-key': 'refused.noKey', protected: 'refused.protected', gone: 'refused.gone',
  busy: 'refused.busy', failed: 'refused.failed', slow: 'refused.slow', offline: 'container.offlineAct',
}

/** Says in one sentence why a VM did not do what was asked. */
export function useRefusal() {
  const { t } = useI18n()
  return (e: unknown, vm: string) => {
    if (!(e instanceof Refused)) return t('server.noAnswer')
    if (e.why === 'docker') return t('refused.docker', { detail: e.detail })
    return t(known[e.why] ?? 'server.noAnswer', { vm })
  }
}
