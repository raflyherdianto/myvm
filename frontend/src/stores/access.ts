import { defineStore } from 'pinia'
import { computed, reactive, ref, watch } from 'vue'
import { api } from '#api'
import { Refused, type Loan as Mode } from '@/api/api'
import type { AccessMode, Vm } from '@/api/types'
import { withTagTransition } from '@/lib/transition'
import { useFleet } from './fleet'

export interface Loan {
  vmId: string
  mode: Mode
  until: number
}

const RANK: Record<AccessMode, number> = { monitor: 0, control: 1, terminal: 2 }

/** Access to a VM is a key on loan: opened with a code the VM checks, returned after 30 minutes. */
export const useAccess = defineStore('access', () => {
  const fleet = useFleet()
  const loans = ref<Loan[]>([])
  const blocked = reactive<Record<string, number>>({})
  const asking = ref<{ vm: Vm; mode: Mode } | null>(null)
  /** Loans whose tag is on its way back, so one expiry is never handled twice. */
  const returning = new Set<string>()
  const notice = ref<{ key: 'closed' | 'expired'; vm: string } | null>(null)

  const loanFor = (vmId: string) => loans.value.find((l) => l.vmId === vmId)
  const allows = (vm: Vm, mode: AccessMode) => RANK[vm.ceiling] >= RANK[mode]
  /** Permission ends at the deadline itself, never after the return animation. */
  const has = (vmId: string, mode: AccessMode) => {
    const loan = loanFor(vmId)
    return mode === 'monitor' || (!!loan && loan.until > fleet.now && RANK[loan.mode] >= RANK[mode])
  }
  const blockedUntil = (vmId: string) => ((blocked[vmId] ?? 0) > fleet.now ? blocked[vmId] : null)

  let changes = 0
  /** Shows what this browser has open: after loading the page, and after using another tab. */
  async function restore() {
    const before = changes
    const open = await api.access().catch(() => null)
    if (!open || before !== changes) return
    loans.value = open.filter((l) => l.until > fleet.now && fleet.vmById(l.vm)).map((l) => ({ vmId: l.vm, mode: l.mode, until: l.until }))
  }
  watch(() => fleet.state, (state) => state === 'live' && void restore())
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden && fleet.state === 'live') void restore()
  })

  function ask(vm: Vm, mode: Mode = 'control') {
    if (!allows(vm, 'control')) return
    asking.value = { vm, mode }
  }

  /** The agent on the VM checks the code. Returns why it did not open, or null when it did. */
  async function open(vm: Vm, mode: Mode, code: string): Promise<Refused | null> {
    if (!allows(vm, mode)) return new Refused('mode')
    let until: number
    try {
      until = await api.unlock(vm.id, mode, code)
    } catch (e) {
      const no = e instanceof Refused ? e : new Refused('server')
      if (no.why === 'blocked' && no.until) blocked[vm.id] = no.until
      return no
    }
    asking.value = null
    changes++
    withTagTransition(() => {
      loans.value = [...loans.value.filter((l) => l.vmId !== vm.id), { vmId: vm.id, mode, until }]
    })
    void fleet.refresh()
    return null
  }

  function close(vmId: string, why: 'closed' | 'expired' = 'closed') {
    if (!loanFor(vmId) || returning.has(vmId)) return
    returning.add(vmId)
    changes++
    // Without an answer the access still ends on the VM itself, at the time that was shown.
    void api.lock(vmId).then(fleet.refresh, () => {})
    withTagTransition(() => {
      loans.value = loans.value.filter((l) => l.vmId !== vmId)
      returning.delete(vmId)
    })
    notice.value = { key: why, vm: vmId }
    setTimeout(() => (notice.value = null), 5000)
  }
  function forget() {
    changes++
    loans.value = []
    asking.value = notice.value = null
  }

  watch(() => fleet.now, (now) => {
    for (const l of loans.value) if (l.until <= now) close(l.vmId, 'expired')
  })
  if (api.demo) watch(api.demo.scenario, forget)

  const anyOpen = computed(() => loans.value.length > 0)
  return { loans, asking, notice, anyOpen, loanFor, allows, has, blockedUntil, ask, open, close, forget }
})
