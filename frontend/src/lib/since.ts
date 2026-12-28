import { useI18n } from 'vue-i18n'
import type { Container } from '@/api/types'
import { useFleet } from '@/stores/fleet'
import { useFormat } from './format'

/** The time that matters for a container depends on its state. */
export function useSince() {
  const { t } = useI18n()
  const fleet = useFleet()
  const { ago, span } = useFormat()
  return (c: Container) => {
    if (c.state === 'running') return t('container.runningFor', { time: span(fleet.now - c.since) })
    if (c.state === 'unknown') return t('vm.lastSeen', { when: ago(fleet.vmById(c.vmId)?.lastSeen ?? c.since) })
    if (c.state === 'restarting') return ''
    return ago(c.since)
  }
}
