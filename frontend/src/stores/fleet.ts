import { defineStore } from 'pinia'
import { computed, reactive, ref, watch } from 'vue'
import { api } from '#api'
import type { Action } from '@/api/api'
import type { Alert, AuditEntry, Container, Vm } from '@/api/types'

/** Everything known about the VMs, kept up to date by the hub. */
export const useFleet = defineStore('fleet', () => {
  /** The hub's clock, because the clock of a phone or laptop can be wrong. */
  const now = ref(Date.now())
  let skew = 0
  setInterval(() => (now.value = Date.now() + skew), 1000)

  const vms = ref<Vm[]>([])
  const alerts = ref<Alert[]>([])
  const audit = ref<AuditEntry[]>([])
  const state = ref<'loading' | 'live' | 'lost'>('loading')
  let stop: (() => void) | null = null

  function open(out: () => void) {
    close()
    stop = api.live({
      fleet(list, at) {
        skew = Math.abs(at - Date.now()) > 3000 ? at - Date.now() : 0
        now.value = Date.now() + skew
        vms.value = list
        state.value = 'live'
        void refresh()
      },
      vm(vm) {
        vms.value = vms.value.map((v) => (v.id === vm.id ? vm : v))
        now.value = Date.now() + skew
      },
      alerts: () => void refresh(),
      connected(ok) {
        if (!ok && state.value === 'live') state.value = 'lost'
      },
      out,
    })
  }
  function close() {
    stop?.()
    stop = null
    state.value = 'loading'
    vms.value = []
    alerts.value = []
    audit.value = []
  }
  /** Alerts and the audit log do not come with the live updates. */
  async function refresh() {
    try {
      const [a, b] = await Promise.all([api.alerts(), api.audit()])
      alerts.value = a
      audit.value = b
    } catch {
      // The live connection shows when the hub is away.
    }
  }

  const vmById = (id: string) => vms.value.find((v) => v.id === id)
  const containerById = (id: string) => vms.value.flatMap((v) => v.containers).find((c) => c.id === id)
  const present = (vm: Vm) => vm.containers.filter((c) => c.state !== 'removed')
  const stoppedIn = (vm: Vm) => vm.containers.filter((c) => c.state === 'exited')
  const runningIn = (vm: Vm) => vm.containers.filter((c) => c.state === 'running' || c.state === 'restarting')
  const activeAlerts = computed(() => alerts.value.filter((a) => a.resolvedAt === null))
  const pastAlerts = computed(() => alerts.value.filter((a) => a.resolvedAt !== null).sort((a, b) => b.at - a.at))

  /** Problems of a VM itself. What a disconnected VM last said about itself is old. */
  const vmAlerts = computed(() => activeAlerts.value.filter((a) => a.kind !== 'container-stopped' && a.kind !== 'vm-offline' && vmById(a.vmId)?.link === 'live'))

  /** What each container is doing right now because someone asked for it here. */
  const working = reactive<Record<string, Action>>({})
  async function act(c: Container, action: Action) {
    working[c.id] = action
    try {
      await api.act(c.vmId, c.name, action)
      await changed(c)
    } finally {
      delete working[c.id]
      void refresh()
    }
  }
  /** The new state arrives a moment after the answer. Until then the page would show the old one. */
  const changed = (old: Container) => new Promise<void>((done) => {
    const over = () => {
      clearTimeout(late)
      unwatch()
      done()
    }
    const late = setTimeout(over, 5000)
    const unwatch = watch(() => containerById(old.id), (c) => {
      if (c?.state !== old.state || c.since !== old.since) over()
    })
  })

  return { now, state, vms, alerts, audit, activeAlerts, pastAlerts, vmAlerts, open, close, refresh, vmById, containerById, present, stoppedIn, runningIn, working, act }
})
