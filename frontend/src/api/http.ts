import type { FromWorker, ToWorker } from '../ssh/worker'
import { Refused, type Api, type Field, type ShellEnd, type Why } from './api'
import type { Vm } from './types'

async function call<T>(method: string, path: string, body?: unknown, patience = 15000, keepalive = false): Promise<T> {
  let res: Response
  try {
    res = await fetch(`/api${path}`, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: AbortSignal.timeout(patience),
      keepalive,
    })
    if (res.ok) return (res.status === 204 ? undefined : await res.json()) as T
  } catch {
    throw new Refused('server')
  }
  const why = (await res.json().catch(() => ({}))) as { error?: Why; left?: number; until?: number; field?: Field; detail?: string }
  throw new Refused(why.error ?? 'server', why.left, why.until ?? null, why.field ?? null, why.detail)
}

const at = (vm: string, container?: string) => `/vms/${encodeURIComponent(vm)}${container ? `/containers/${encodeURIComponent(container)}` : ''}`

const HIDDEN_FOR = 60000

/** For what people do right before they close the page. The browser finishes it without the page. */
const leave = (method: string, path: string) => call<void>(method, path, undefined, 15000, true)

export const api: Api = {
  demo: null,
  kinds: ['control', 'terminal'],
  session: async () => (await call<{ in: boolean }>('GET', '/session')).in,
  password: (username, password) => call('POST', '/login/password', { username, password }),
  code: (code) => call('POST', '/login/code', { code }),
  logout: () => leave('POST', '/logout'),

  live(on) {
    let source: EventSource | null = null
    let again = 0
    let hidden = 0
    let wait = 1000
    const shut = () => {
      source?.close()
      source = null
      clearTimeout(again)
    }
    const open = () => {
      shut()
      source = new EventSource('/api/live')
      source.addEventListener('fleet', (e) => {
        wait = 1000
        const { vms, now } = JSON.parse(e.data) as { vms: Vm[]; now: number }
        on.connected(true)
        on.fleet(vms, now)
      })
      source.addEventListener('vm', (e) => on.vm(JSON.parse(e.data) as Vm))
      source.addEventListener('alerts', () => on.alerts())
      source.addEventListener('out', () => {
        shut()
        on.out()
      })
      source.onerror = async () => {
        shut()
        on.connected(false)
        // An event stream does not say why it was refused, so ask.
        const still = await api.session().catch((e: Refused) => e.why !== 'blocked')
        if (!still) return on.out()
        clearTimeout(again)
        again = window.setTimeout(open, wait)
        wait = Math.min(wait * 2, 15000)
      }
    }
    // A page in the background does not need news. This saves battery and data on a phone.
    const seen = () => {
      clearTimeout(hidden)
      if (document.hidden) hidden = window.setTimeout(shut, HIDDEN_FOR)
      else if (!source) open()
    }
    document.addEventListener('visibilitychange', seen)
    open()
    return () => {
      document.removeEventListener('visibilitychange', seen)
      clearTimeout(hidden)
      shut()
    }
  },

  alerts: () => call('GET', '/alerts'),
  settings: () => call('GET', '/settings'),
  saveAlerts: (choice) => call('PUT', '/settings', choice),
  testAlerts: (choice) => call('POST', '/settings/test', choice, 40000),
  chats: (token) => call('POST', '/settings/chats', { token }, 25000),
  saveHeartbeat: (url) => call('PUT', '/settings/heartbeat', { url }, 25000),
  saveLogDays: (days) => call('PUT', '/settings/log-days', { days }),
  audit: () => call('GET', '/audit'),
  stops: (vm, container) => call('GET', `${at(vm, container)}/stops`),
  stopLog: (id) => call('GET', `/stops/${id}`),
  log(vm, container, on) {
    const source = new EventSource(`/api${at(vm, container)}/log`)
    const end = () => {
      source.close()
      on.end()
    }
    source.addEventListener('lines', (e) => {
      const { lines, skipped } = JSON.parse(e.data)
      on.lines(lines ?? [], skipped)
    })
    source.addEventListener('end', end)
    source.addEventListener('out', end)
    // Reconnecting would repeat the same lines, so whoever listens decides what to do.
    source.onerror = end
    return () => source.close()
  },
  usage: (vm, range) => call('GET', `${at(vm)}/usage?range=${range}`),
  enrol: (name) => call('POST', '/enrolments', { name }),
  devices: () => call('GET', '/devices'),
  forget: (id) => call('DELETE', `/devices/${encodeURIComponent(id)}`),
  newKey: (vm, token) => call('POST', `${at(vm)}/key`, { token }, 20000),
  confirmKey: (vm, token, code) => call('POST', `${at(vm)}/key/confirm`, { token, code }, 20000),
  access: () => call('GET', '/access'),
  unlock: async (vm, mode, code) => (await call<{ until: number }>('POST', `${at(vm)}/access`, { mode, code }, 20000)).until,
  lock: (vm) => leave('DELETE', `${at(vm)}/access`),
  shell(vm, login, on) {
    // A worker of its own: ending it wipes the key, and heavy arithmetic does not freeze the page.
    const worker = new Worker(new URL('../ssh/worker.ts', import.meta.url), { type: 'module' })
    const tell = (m: ToWorker, give: ArrayBuffer[] = []) => worker.postMessage(m, give)
    const end = (why: ShellEnd, hostKey = '') => {
      worker.terminate()
      on.ended(why, hostKey)
    }
    worker.onerror = () => end('server')
    worker.onmessage = ({ data }: MessageEvent<FromWorker>) => {
      if (data.is === 'output') on.output(data.bytes, () => tell({ do: 'shown' }))
      else if (data.is === 'first') on.first(data.hostKey)
      else if (data.is === 'ready') on.ready()
      else end(data.why, data.hostKey)
    }
    const url = new URL(`/api${at(vm)}/terminal`, location.href)
    url.protocol = url.protocol.replace('http', 'ws')
    const key = login.key.slice()
    tell({ do: 'open', url: url.href, login: { ...login, key } }, [key.buffer])
    return {
      write: (bytes) => tell({ do: 'write', bytes }, [bytes.buffer]),
      resize: (cols, rows) => tell({ do: 'resize', cols, rows }),
      trust: () => tell({ do: 'trust' }),
      close: () => worker.terminate(),
    }
  },
  act: (vm, container, action) => call('POST', `${at(vm, container)}/${action}`, undefined, 95000),
}
