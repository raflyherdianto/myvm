import { ref } from 'vue'
import { Refused, type Api, type Live, type OpenAccess, type Scenario, type Settings } from './api'
import { pretendShell } from './demo-shell'
import DemoSwitcher from '@/components/DemoSwitcher.vue'
import { buildSeries, buildSnapshot, sampleKey, type SampleContainer, type SampleVm } from './mock'
import type { AuditAction, Device, LogLine, Stop, Vm } from './types'

const asked = new URLSearchParams(location.search).get('state') as Scenario | null
const scenario = ref<Scenario>(asked && ['incident', 'healthy', 'single', 'empty'].includes(asked) ? asked : 'incident')
let snap = buildSnapshot(scenario.value, Date.now())
let on: Live | null = null
let ids = 1000
const DEVICE = 'Chrome, Windows'
let open: OpenAccess[] = []
let devices: Device[] = [
  { id: '1', label: DEVICE, lastUsed: Date.now(), current: true },
  { id: '2', label: 'Safari, iPhone', lastUsed: Date.now() - 3 * 3600000, current: false },
]

let settings: Settings = {
  lang: 'en', telegramOn: true, telegramSaved: true, telegramChat: '100200300', webhookOn: false, webhookHost: '',
  limitDisk: 85, limitRam: 90, limitCpu: 90, logDays: 7, heartbeatHost: '', heartbeat: { at: 0, why: '' },
}
const host = (url: string) => (URL.canParse(url) ? new URL(url).hostname : '')

const brief = (s: SampleContainer['stops'][number]): Stop => ({ id: s.id, at: s.at, reason: s.reason, exitCode: s.exitCode, tail: s.logs.slice(-8) })
const show = (vm: SampleVm): Vm => ({
  ...vm,
  containers: vm.containers.map(({ logs: _, stops, ...c }) => ({ ...c, stop: ['exited', 'removed'].includes(c.state) && stops[0] ? brief(stops[0]) : null })),
})
const find = (vm: string, name: string) => snap.vms.find((v) => v.id === vm)?.containers.find((c) => c.name === name)
const record = (action: AuditAction, vm: string | null, subject = '', ok = true) =>
  snap.audit.unshift({ id: ++ids, at: Date.now(), action, subject, vm, device: DEVICE, ok })
const all = () => on?.fleet(snap.vms.map(show), Date.now())
const news = (id: string) => {
  const vm = snap.vms.find((v) => v.id === id)
  if (vm) on?.vm(show(vm))
}

function failing() {
  let fails = 0
  return (left = 5) => {
    fails++
    const until = fails >= left ? Date.now() + 15 * 60000 : null
    if (until) fails = 0
    return until ? new Refused('blocked', 0, until) : new Refused('wrong', left - fails)
  }
}
const failLogin = failing()
const failCode: Record<string, ReturnType<typeof failing>> = {}

/** Any password and any code work, so that everything can be tried without a server. */
export const api: Api = {
  kinds: ['control', 'terminal'],
  demo: {
    Switcher: DemoSwitcher,
    scenario,
    load(next) {
      scenario.value = next
      snap = buildSnapshot(next, Date.now())
      open = []
      all()
    },
    connect(name, ceiling) {
      const at = Date.now()
      snap.vms.push({
        id: name, name, note: '@new', tag: snap.vms.length, isHub: !snap.vms.length, link: 'live', lastSeen: at, ceiling, hasKey: false, dockerDown: false,
        cores: 2, os: 'Ubuntu 24.04', cpuPct: 4, ramUsedMb: 620, ramTotalMb: 4000, diskUsedMb: 6000, diskTotalMb: 40000, images: 2,
        networks: [{ name: 'myvm-internal', driver: 'bridge', containers: 2 }],
        containers: ['myvm-agent', 'myvm-docker-proxy'].map((n) => ({
          id: `${name}.${n}`, vmId: name, name: n, image: `${n}:0.1.0`, state: 'running', cpuPct: 1, ramMb: 30, ramLimitMb: null,
          since: at, networks: ['myvm-internal'], protectedAs: 'agent', logs: [], stops: [],
        })),
      })
      record('vm-added', name)
      all()
    },
  },
  session: async () => sessionStorage.getItem('myvm.out') !== '1',
  async password(_, password) {
    if (password !== 'wrong') return
    record('login-failed', null, '198.51.100.7', false)
    throw failLogin()
  },
  async code(code) {
    if (code === '000000') {
      record('login-failed', null, '198.51.100.7', false)
      throw failLogin()
    }
    sessionStorage.removeItem('myvm.out')
    record('login', null)
  },
  async logout() {
    open = []
    sessionStorage.setItem('myvm.out', '1')
  },
  live(handlers) {
    on = handlers
    on.connected(true)
    all()
    const beat = setInterval(() => {
      for (const v of snap.vms) {
        if (v.link !== 'live') continue
        v.lastSeen = Date.now()
        news(v.id)
      }
    }, 5000)
    return () => {
      clearInterval(beat)
      on = null
    }
  },
  alerts: async () => snap.alerts.map((a) => ({ ...a })),
  settings: async () => ({ ...settings }),
  async saveAlerts({ telegramToken, webhookUrl, ...rest }) {
    if (rest.webhookOn && !webhookUrl && !settings.webhookHost) throw new Refused('field', 0, null, 'webhookUrl')
    settings = { ...settings, ...rest, telegramSaved: settings.telegramSaved || telegramToken !== '', webhookHost: host(webhookUrl) || settings.webhookHost }
    record('change-alerts', null)
  },
  testAlerts: async (c) => ({ ...(c.telegramOn && { Telegram: '' as const }), ...(c.webhookOn && { Webhook: '' as const }) }),
  chats: async () => [{ id: '100200300', title: 'Ayu' }, { id: '-100200301', title: 'Server alerts' }],
  async saveHeartbeat(url) {
    if (url && !url.startsWith('https://')) throw new Refused('field', 0, null, 'heartbeatUrl')
    settings = { ...settings, heartbeatHost: host(url), heartbeat: { at: url ? Date.now() : 0, why: '' } }
    record('change-heartbeat', null)
  },
  async saveLogDays(days) {
    settings = { ...settings, logDays: days }
    record('change-logs', null)
  },
  audit: async () => [...snap.audit],
  stops: async (vm, name) => (find(vm, name)?.stops ?? []).map(brief),
  async stopLog(id) {
    const s = snap.vms.flatMap((v) => v.containers).flatMap((c) => c.stops).find((x) => x.id === id)
    if (!s) throw new Refused('missing')
    return { logs: s.logs, ram: s.ram, logError: '' }
  },
  log(vm, name, feed) {
    const c = find(vm, name)
    const past: LogLine[] = c?.logs ?? []
    queueMicrotask(() => feed.lines(past, 0))
    const timer = setInterval(() => {
      if (c?.state !== 'running' || !past.length) return
      const line = { ...past[Math.floor(Math.random() * past.length)], at: Date.now() }
      feed.lines([line], 0)
    }, 4000)
    return () => clearInterval(timer)
  },
  async usage(id, range) {
    const vm = snap.vms.find((v) => v.id === id)
    if (!vm) throw new Refused('missing')
    return { cpu: buildSeries(vm, 'cpu', range, Date.now()), ram: buildSeries(vm, 'ram', range, Date.now()) }
  },
  enrol: async () => ({ token: 'sample-7f3k-92qd-x1mv', hub: 'wss://myvm-agent.example.com', until: Date.now() + 600000 }),
  devices: async () => [...devices],
  async forget(id) {
    record('forget-device', null, devices.find((d) => d.id === id)?.label)
    devices = devices.filter((d) => d.id !== id)
  },
  async newKey(vm) {
    record('show-key', vm)
    return sampleKey(vm)
  },
  async confirmKey(id, _, code) {
    if (code === '000000') throw new Refused('wrong')
    const vm = snap.vms.find((v) => v.id === id)
    if (vm) vm.hasKey = true
    news(id)
  },
  access: async () => open.filter((l) => l.until > Date.now()),
  async unlock(vm, mode, code) {
    if (code === '000000') {
      record('code-failed', vm, '', false)
      throw (failCode[vm] ??= failing())()
    }
    record(mode === 'terminal' ? 'open-terminal' : 'open-control', vm)
    const until = Date.now() + 30 * 60000
    open = [...open.filter((l) => l.vm !== vm), { vm, mode, until }]
    return until
  },
  async lock(vm) {
    open = open.filter((l) => l.vm !== vm)
    record('lock', vm)
  },
  shell: (vm, login, on) => pretendShell(snap.vms.find((v) => v.id === vm)!, login, on),
  async act(vm, name, action) {
    if (!open.some((l) => l.vm === vm && l.until > Date.now())) throw new Refused('locked')
    const c = find(vm, name)
    if (!c) throw new Refused('gone')
    if (c.protectedAs === 'agent' || (action === 'stop' && c.protectedAs)) throw new Refused('protected')
    record(action, vm, name)
    await new Promise((done) => setTimeout(done, 1600))
    const at = Date.now()
    if (action === 'stop') {
      c.stops.unshift({ id: ++ids, at, reason: 'manual', exitCode: 0, logs: c.logs.slice(-12), ram: [] })
      Object.assign(c, { state: 'exited', since: at, cpuPct: 0, ramMb: 0 })
      return news(vm)
    }
    Object.assign(c, { state: 'running', since: at, ramMb: Math.max(c.ramMb, 186), cpuPct: Math.max(c.cpuPct, 4) })
    c.logs = [...c.logs, { at, level: 'info', text: `${c.name} started, listening for requests` }]
    for (const a of snap.alerts) if (a.containerId === c.id && a.resolvedAt === null) a.resolvedAt = at
    news(vm)
  },
}
