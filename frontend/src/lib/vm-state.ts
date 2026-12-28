import { useI18n } from 'vue-i18n'
import type { Container, ContainerState, StopReason, Vm } from '@/api/types'
import { useFleet } from '@/stores/fleet'

const order: Record<ContainerState, number> = { exited: 2, restarting: 1, paused: 3, running: 4, created: 5, unknown: 6, removed: 7 }

export const isProblem = (reason?: StopReason) => reason === 'oom' || reason === 'crash'

/** Not running, but nothing went wrong: it finished, or someone stopped it. */
export const stoppedOnPurpose = (c: Container) => c.state === 'exited' && !isProblem(c.stop?.reason)

/** Stopped by a person. Unlike a job that has finished, it is worth a mention. */
export const switchedOff = (c: Container) => stoppedOnPurpose(c) && c.stop?.reason !== 'done'

/** Sorts what needs attention first. */
export const byAttention = (a: Container, b: Container) => rank(a) - rank(b)
const rank = (c: Container) => (c.state === 'exited' && !stoppedOnPurpose(c) ? 0 : order[c.state])

/** One sentence and one tone per VM, the same on every screen. */
export function useVmState() {
  const { t } = useI18n()
  const fleet = useFleet()
  return (vm: Vm): { text: string; tone: 'good' | 'bad' | 'still' | 'mute' } => {
    if (vm.link === 'offline') return { text: t('vm.offline'), tone: 'mute' }
    const stopped = fleet.stoppedIn(vm)
    const failed = stopped.filter((c) => !stoppedOnPurpose(c))
    if (failed.length) return { text: t('vm.stoppedCount', failed.length), tone: 'bad' }
    const own = fleet.vmAlerts.find((a) => a.vmId === vm.id)
    if (own) return { text: t(`vm.over.${own.kind}`), tone: 'bad' }
    const off = stopped.filter(switchedOff).length
    return off ? { text: t('vm.pausedCount', off), tone: 'still' } : { text: t('vm.healthy'), tone: 'good' }
  }
}

/** What the owner wrote about a VM. Sample data has a text per language instead. */
export function useNote() {
  const { t, te } = useI18n()
  return (vm: Vm) => {
    const key = `demo.notes.${vm.note.slice(1)}`
    if (vm.note.startsWith('@') && te(key)) return t(key)
    return vm.note || (vm.isHub ? t('vm.hubNote') : '')
  }
}
