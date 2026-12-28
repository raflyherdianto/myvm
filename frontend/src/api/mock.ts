import { seeded } from '@/lib/random'
import type {
  Alert, AuditEntry, Container, ContainerState, LogLevel, LogLine, Metric, Point, Protection, RangeKey, Stop, StopLog, Vm,
} from './types'
import type { Scenario } from './api'

type StopRecord = Omit<Stop, 'tail'> & Omit<StopLog, 'logError'>
export type SampleContainer = Omit<Container, 'stop'> & { logs: LogLine[]; stops: StopRecord[] }
export type SampleVm = Omit<Vm, 'containers'> & { containers: SampleContainer[] }

export interface Snapshot {
  vms: SampleVm[]
  alerts: Alert[]
  audit: AuditEntry[]
}

const SEC = 1000
const MIN = 60 * SEC
const HOUR = 60 * MIN
const DAY = 24 * HOUR

interface Spec {
  name: string
  image: string
  cpu: number
  ram: number
  limit?: number
  up: number
  net: string[]
  guard?: Protection
}

const LINES: Record<string, [LogLevel, string][]> = {
  web: [
    ['info', 'GET / 200 18ms'], ['info', 'GET /produk 200 42ms'], ['info', 'GET /assets/app.css 304 2ms'],
    ['info', 'POST /keranjang 201 55ms'], ['warn', 'slow upstream response 812ms /produk/kategori'], ['info', 'GET /healthz 200 1ms'],
  ],
  db: [
    ['info', 'LOG:  checkpoint starting: time'], ['info', 'LOG:  checkpoint complete: wrote 214 buffers (1.3%)'],
    ['info', 'LOG:  automatic vacuum of table "public.orders"'], ['warn', 'LOG:  duration: 1204.551 ms  statement: SELECT * FROM orders'],
  ],
  cache: [['info', 'DB saved on disk'], ['info', '100 changes in 300 seconds. Saving...'], ['info', 'Background saving terminated with success']],
  agent: [['info', 'metrics sent to hub (11 containers)'], ['info', 'log buffer: 11 streams, 3.2 MB'], ['info', 'heartbeat acknowledged in 41ms']],
  proxy: [['info', 'GET /v1.52/containers/json allowed'], ['info', 'GET /v1.52/events allowed'], ['warn', 'POST /v1.52/containers/create refused by rule']],
  tunnel: [
    ['info', 'INF Registered tunnel connection connIndex=0 location=sin12 protocol=quic'], ['info', 'INF Registered tunnel connection connIndex=1 location=cgk05 protocol=quic'],
    ['warn', 'WRN Connection terminated, retrying in 1s connIndex=2'], ['info', 'INF Registered tunnel connection connIndex=2 location=sin08 protocol=quic'],
  ],
  site: [['info', 'GET / 200 24ms'], ['info', 'GET /login 200 31ms'], ['info', 'GET /assets/main.css 304 2ms'], ['info', 'GET /status 200 3ms'], ['warn', 'slow response 812ms GET /files']],
  job: [['info', 'job picked up: send-invoice'], ['info', 'job done in 310ms'], ['warn', 'retrying job: resize-image (attempt 2)'], ['info', 'queue empty, waiting']],
}

function linesFor(name: string): [LogLevel, string][] {
  if (/db/.test(name)) return LINES.db
  if (/cache/.test(name)) return LINES.cache
  if (/cloudflared/.test(name)) return LINES.tunnel
  if (/docker-proxy/.test(name)) return LINES.proxy
  if (/agent/.test(name)) return LINES.agent
  if (/worker|mailer|backup|n8n/.test(name)) return LINES.job
  return /toko|staging/.test(name) ? LINES.web : LINES.site
}

function logsFor(name: string, end: number, count = 60): LogLine[] {
  const rnd = seeded(name)
  const pool = linesFor(name)
  const out: LogLine[] = []
  let at = end
  for (let i = 0; i < count; i++) {
    at -= Math.round(2 * SEC + rnd() * 22 * SEC)
    const [level, text] = pool[Math.floor(rnd() * pool.length)]
    out.unshift({ at, level, text })
  }
  return out
}

function makeContainer(vmId: string, spec: Spec, now: number, state: ContainerState = 'running'): SampleContainer {
  return {
    id: `${vmId}.${spec.name}`,
    vmId,
    name: spec.name,
    image: spec.image,
    state,
    cpuPct: spec.cpu,
    ramMb: spec.ram,
    ramLimitMb: spec.limit ?? null,
    since: now - spec.up,
    networks: spec.net,
    protectedAs: spec.guard ?? null,
    logs: logsFor(vmId + spec.name, now),
    stops: [],
  }
}

function oomRecord(at: number): StopRecord {
  const line = (before: number, level: LogLevel, text: string): LogLine => ({ at: at - before * SEC, level, text })
  const ram: Point[] = [188, 191, 190, 196, 204, 203, 211, 226, 241, 268, 312, 377, 441, 498, 512].map((v, i, all) => ({
    t: at - (all.length - 1 - i) * 20 * SEC,
    v,
  }))
  return {
    id: 1,
    at,
    reason: 'oom',
    exitCode: 137,
    ram,
    logs: [
      line(41, 'info', 'GET /produk?limit=20 200 38ms'),
      line(33, 'info', 'POST /keranjang 201 61ms'),
      line(26, 'info', 'GET /produk/kategori/sepatu 200 44ms'),
      line(19, 'info', 'GET /produk?limit=100 200 74ms'),
      line(13, 'info', 'GET /keranjang 200 31ms'),
      line(8, 'warn', 'heap 312 MB of 512 MB'),
      line(4, 'info', 'GET /produk?limit=5000 200 1840ms'),
      line(2, 'info', 'cache: loading 48112 product rows'),
      line(1, 'warn', 'heap 498 MB of 512 MB'),
      line(0, 'error', 'FATAL ERROR: Reached heap limit. JavaScript heap out of memory'),
    ],
  }
}

function crashRecord(at: number): StopRecord {
  const line = (before: number, level: LogLevel, text: string): LogLine => ({ at: at - before * SEC, level, text })
  return {
    id: 2,
    at,
    reason: 'crash',
    exitCode: 1,
    ram: [96, 97, 97, 99, 98, 101, 100, 99, 101, 100].map((v, i, all) => ({ t: at - (all.length - 1 - i) * 20 * SEC, v })),
    logs: [
      line(6, 'info', 'invoice-worker 2.3.0 starting'),
      line(5, 'info', 'reading configuration from environment'),
      line(3, 'warn', 'DATABASE_URL is set to [hidden by MyVM]'),
      line(1, 'error', 'connect ECONNREFUSED toko-db:5432'),
      line(0, 'error', 'could not reach the database, exiting with code 1'),
    ],
  }
}

function hub(now: number): SampleVm {
  const specs: Spec[] = [
    { name: 'nextcloud', image: 'nextcloud:32', cpu: 6, ram: 510, limit: 1024, up: 12 * DAY, net: ['proxy', 'nextcloud'] },
    { name: 'nextcloud-db', image: 'mariadb:12', cpu: 3, ram: 290, up: 12 * DAY, net: ['nextcloud'], guard: 'database' },
    { name: 'n8n', image: 'n8nio/n8n:2', cpu: 4, ram: 330, limit: 768, up: 4 * DAY, net: ['proxy'] },
    { name: 'cloudflared', image: 'cloudflare/cloudflared:latest', cpu: 1, ram: 45, up: 31 * DAY, net: ['proxy'], guard: 'tunnel' },
    { name: 'myvm-frontend', image: 'myvm-frontend:0.1.0', cpu: 0, ram: 40, up: 6 * DAY, net: ['proxy'], guard: 'myvm' },
    { name: 'myvm-backend', image: 'myvm-backend:0.1.0', cpu: 1, ram: 180, up: 6 * DAY, net: ['proxy', 'myvm-internal'], guard: 'myvm' },
    { name: 'myvm-db', image: 'postgres:18', cpu: 2, ram: 420, up: 6 * DAY, net: ['myvm-internal'], guard: 'database' },
    { name: 'myvm-agent', image: 'myvm-agent:0.1.0', cpu: 1, ram: 35, up: 6 * DAY, net: ['myvm-internal'], guard: 'agent' },
    { name: 'myvm-docker-proxy', image: 'myvm-docker-proxy:0.1.0', cpu: 0, ram: 20, up: 6 * DAY, net: ['myvm-internal'], guard: 'agent' },
  ]
  return {
    id: 'vm-1', name: 'vm-1', note: '@hub', tag: 0, hasKey: true, dockerDown: false, isHub: true, link: 'live', lastSeen: now - 4 * SEC, ceiling: 'terminal',
    cores: 2, os: 'Ubuntu 24.04', cpuPct: 18, ramUsedMb: 2100, ramTotalMb: 4000, diskUsedMb: 31000, diskTotalMb: 80000, images: 14,
    networks: [
      { name: 'proxy', driver: 'bridge', containers: 5 },
      { name: 'myvm-internal', driver: 'bridge', containers: 4 },
      { name: 'nextcloud', driver: 'bridge', containers: 2 },
    ],
    containers: specs.map((s) => makeContainer('vm-1', s, now)),
  }
}

function shop(now: number, broken: boolean): SampleVm {
  const specs: Spec[] = [
    { name: 'toko-api', image: 'toko/api:4.12', cpu: 9, ram: 196, limit: 512, up: 4 * DAY, net: ['toko'] },
    { name: 'toko-web', image: 'toko/web:4.12', cpu: 12, ram: 610, limit: 1024, up: 4 * DAY, net: ['proxy', 'toko'] },
    { name: 'toko-db', image: 'postgres:18', cpu: 21, ram: 1100, up: 31 * DAY, net: ['toko'], guard: 'database' },
    { name: 'toko-cache', image: 'redis:8', cpu: 2, ram: 240, up: 31 * DAY, net: ['toko'], guard: 'database' },
    { name: 'toko-worker', image: 'toko/worker:4.12', cpu: 7, ram: 360, limit: 512, up: 4 * DAY, net: ['toko'] },
    { name: 'imgproxy', image: 'darthsim/imgproxy:v3', cpu: 1, ram: 210, limit: 512, up: 18 * DAY, net: ['toko'] },
    { name: 'umami', image: 'umami:3', cpu: 1, ram: 160, up: 18 * DAY, net: ['proxy'] },
    { name: 'mailer', image: 'toko/mailer:1.8', cpu: 0, ram: 90, up: 4 * DAY, net: ['toko'] },
    { name: 'backup', image: 'offen/docker-volume-backup:v2', cpu: 0, ram: 60, up: 31 * DAY, net: ['toko'] },
    { name: 'caddy', image: 'caddy:2', cpu: 1, ram: 40, up: 31 * DAY, net: ['proxy'] },
    { name: 'myvm-agent', image: 'myvm-agent:0.1.0', cpu: 1, ram: 35, up: 6 * DAY, net: ['myvm-internal'], guard: 'agent' },
    { name: 'myvm-docker-proxy', image: 'myvm-docker-proxy:0.1.0', cpu: 0, ram: 20, up: 6 * DAY, net: ['myvm-internal'], guard: 'agent' },
  ]
  const containers = specs.map((s) => makeContainer('vm-2', s, now))
  const removed = makeContainer('vm-2', { name: 'invoice-worker', image: 'toko/invoice:2.3', cpu: 0, ram: 0, up: 26 * HOUR, net: [] }, now, 'removed')
  const invoice = crashRecord(now - 26 * HOUR)
  removed.stops = [invoice]
  removed.logs = invoice.logs
  containers.push(removed)
  if (broken) {
    const died = oomRecord(now - 6 * MIN)
    Object.assign(containers[0], { state: 'exited', cpuPct: 0, ramMb: 0, since: died.at, stops: [died], logs: died.logs })
  }
  return {
    id: 'vm-2', name: 'vm-2', note: '@shop', tag: 1, hasKey: true, dockerDown: false, isHub: false, link: 'live', lastSeen: now - 2 * SEC, ceiling: 'control',
    cores: 2, os: 'Debian 13', cpuPct: broken ? 46 : 38, ramUsedMb: broken ? 3100 : 3300, ramTotalMb: 4000, diskUsedMb: 58000, diskTotalMb: 80000, images: 22,
    networks: [
      { name: 'toko', driver: 'bridge', containers: 8 },
      { name: 'proxy', driver: 'bridge', containers: 3 },
      { name: 'myvm-internal', driver: 'bridge', containers: 2 },
      { name: 'legacy', driver: 'bridge', containers: 0 },
    ],
    containers,
  }
}

function staging(now: number, offline: boolean): SampleVm {
  const names: Spec[] = [
    { name: 'api-staging', image: 'toko/api:4.13-rc1', cpu: 3, ram: 210, limit: 512, up: 2 * DAY, net: ['staging'] },
    { name: 'web-staging', image: 'toko/web:4.13-rc1', cpu: 2, ram: 320, limit: 1024, up: 2 * DAY, net: ['staging'] },
    { name: 'db-staging', image: 'postgres:18', cpu: 2, ram: 260, up: 9 * DAY, net: ['staging'], guard: 'database' },
    { name: 'myvm-agent', image: 'myvm-agent:0.1.0', cpu: 1, ram: 35, up: 6 * DAY, net: ['myvm-internal'], guard: 'agent' },
    { name: 'myvm-docker-proxy', image: 'myvm-docker-proxy:0.1.0', cpu: 0, ram: 20, up: 6 * DAY, net: ['myvm-internal'], guard: 'agent' },
  ]
  const seen = offline ? now - 12 * MIN : now - 3 * SEC
  return {
    id: 'staging', name: 'staging', note: '@staging', tag: 2, hasKey: true, dockerDown: false, isHub: false, link: offline ? 'offline' : 'live', lastSeen: seen, ceiling: 'terminal',
    cores: 1, os: 'Debian 13', cpuPct: 9, ramUsedMb: 1010, ramTotalMb: 2000, diskUsedMb: 22000, diskTotalMb: 40000, images: 8,
    networks: [
      { name: 'staging', driver: 'bridge', containers: 3 },
      { name: 'myvm-internal', driver: 'bridge', containers: 2 },
    ],
    containers: names.map((s) => {
      const c = makeContainer('staging', s, seen, offline ? 'unknown' : 'running')
      c.since = now - s.up
      return c
    }),
  }
}

const CHROME = 'Chrome, Windows'
const PHONE = 'Safari, iPhone'

export function buildSnapshot(scenario: Scenario, now: number): Snapshot {
  if (scenario === 'empty') {
    return { vms: [], alerts: [], audit: [{ id: 1, at: now - 2 * MIN, action: 'login', subject: '', vm: null, device: CHROME, ok: true }] }
  }
  const audit: AuditEntry[] = [
    { id: 1, at: now - 48 * MIN, action: 'login', subject: '', vm: null, device: CHROME, ok: true },
    { id: 2, at: now - 3 * HOUR, action: 'restart', subject: 'nextcloud', vm: 'vm-1', device: PHONE, ok: true },
    { id: 3, at: now - 3 * HOUR - 2 * MIN, action: 'open-control', subject: '', vm: 'vm-1', device: PHONE, ok: true },
    { id: 4, at: now - 5 * HOUR, action: 'lock', subject: '', vm: 'vm-1', device: CHROME, ok: true },
    { id: 5, at: now - 5 * HOUR - 30 * MIN, action: 'open-terminal', subject: '', vm: 'vm-1', device: CHROME, ok: true },
    { id: 6, at: now - 9 * HOUR, action: 'login-failed', subject: '203.0.113.24', vm: null, device: 'Firefox, Linux', ok: false },
    { id: 7, at: now - 9 * HOUR - 1 * MIN, action: 'login-failed', subject: '203.0.113.24', vm: null, device: 'Firefox, Linux', ok: false },
  ]
  if (scenario === 'single') return { vms: [hub(now)], alerts: [], audit }

  audit.push(
    { id: 8, at: now - 22 * HOUR, action: 'code-failed', subject: '', vm: 'vm-2', device: PHONE, ok: false },
    { id: 9, at: now - 6 * DAY, action: 'vm-added', subject: '', vm: 'staging', device: CHROME, ok: true },
    { id: 10, at: now - 6 * DAY - 20 * MIN, action: 'vm-added', subject: '', vm: 'vm-2', device: CHROME, ok: true },
  )
  const past: Alert[] = [
    { id: 1, reason: 'crash', note: '', failedTo: [], kind: 'container-stopped', vmId: 'vm-2', containerId: 'vm-2.invoice-worker', subject: 'invoice-worker', value: 1, at: now - 26 * HOUR, resolvedAt: now - 25 * HOUR, sentTo: ['Telegram'] },
    { id: 2, reason: '', note: '', failedTo: [], kind: 'ram-high', vmId: 'vm-2', containerId: null, subject: 'vm-2', value: 91, at: now - 2 * DAY, resolvedAt: now - 2 * DAY + 14 * MIN, sentTo: ['Telegram'] },
    { id: 3, reason: '', note: '', failedTo: [], kind: 'disk-high', vmId: 'staging', containerId: null, subject: 'staging', value: 87, at: now - 5 * DAY, resolvedAt: now - 5 * DAY + 3 * HOUR, sentTo: ['Telegram', 'Webhook'] },
  ]
  const broken = scenario === 'incident'
  const alerts: Alert[] = broken
    ? [
        { id: 4, reason: 'oom', note: '', failedTo: [], kind: 'container-stopped', vmId: 'vm-2', containerId: 'vm-2.toko-api', subject: 'toko-api', value: 137, at: now - 6 * MIN, resolvedAt: null, sentTo: ['Telegram'] },
        { id: 5, reason: '', note: '', failedTo: [], kind: 'vm-offline', vmId: 'staging', containerId: null, subject: 'staging', value: null, at: now - 10.5 * MIN, resolvedAt: null, sentTo: ['Telegram'] },
        ...past,
      ]
    : past
  return { vms: [hub(now), shop(now, broken), staging(now, broken)], alerts, audit }
}

const SPAN: Record<RangeKey, number> = { '1h': HOUR, '24h': DAY, '7d': 7 * DAY, '90d': 90 * DAY }

export function buildSeries(vm: SampleVm, metric: Metric, range: RangeKey, now: number): Point[] {
  const rnd = seeded(`${vm.id}-${metric}-${range}`)
  const count = 72
  const step = SPAN[range] / (count - 1)
  const end = metric === 'cpu' ? vm.cpuPct : (vm.ramUsedMb / vm.ramTotalMb) * 100
  const wobble = metric === 'cpu' ? 9 : 2.4
  const died = vm.containers.find((c) => c.state === 'exited' && c.stops[0]?.reason !== 'manual')?.since
  let drift = 0
  return Array.from({ length: count }, (_, i) => {
    const at = now - (count - 1 - i) * step
    if (vm.link === 'offline' && at > vm.lastSeen) return { t: at, v: null }
    // The last reading before a disconnect carries the moment the VM was last seen.
    const t = vm.link === 'offline' && at + step > vm.lastSeen ? vm.lastSeen : at
    drift = drift * 0.75 + (rnd() - 0.5) * wobble
    let v = end + drift + (metric === 'cpu' ? Math.sin(i / 5) * 3 : 0)
    if (died) {
      const before = died - t
      const near = range === '1h' ? 5 * MIN : range === '24h' ? 40 * MIN : range === '7d' ? 3 * HOUR : 2 * DAY
      if (metric === 'ram') v += before > 0 ? 5 + Math.max(0, 1 - before / near) * 8 : 0
      else if (before > 0 && before < near) v += (1 - before / near) * 34
    }
    return { t, v: i === count - 1 ? end : Math.min(98, Math.max(2, v)) }
  })
}

/** Stand-in for a sign-in secret; a real one is created by the agent on the VM. */
export function sampleKey(vmName: string) {
  const secret = 'SAMPLEONLYNOTREAL234567'
  return { secret, uri: `otpauth://totp/MyVM:${encodeURIComponent(vmName)}?secret=${secret}&issuer=MyVM` }
}
