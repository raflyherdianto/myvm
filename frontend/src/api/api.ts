import type { Component, Ref } from 'vue'
import type { Locale } from '@/i18n'
import type { AccessMode, Alert, AuditEntry, Device, LogLine, Point, RangeKey, Stop, StopLog, Vm } from './types'

export type Why =
  | 'wrong' | 'blocked' | 'expired' | 'out' | 'input' | 'name' | 'taken' | 'agent-address' | 'missing' | 'offline' | 'origin' | 'server' | 'field'
  | 'locked' | 'mode' | 'no-key' | 'no-offer' | 'protected' | 'gone' | 'docker' | 'failed' | 'slow'
  | SendProblem

/** Why a message or a heartbeat did not arrive. */
export type SendProblem = 'token' | 'chat' | 'blocked' | 'busy' | 'address' | 'refused' | 'unreachable'
export type Field = 'telegramToken' | 'telegramChat' | 'webhookUrl' | 'heartbeatUrl' | 'limitDisk' | 'limitRam' | 'limitCpu' | 'lang'

/** The hub understood the request and said no, or it could not be reached ("server"). */
export class Refused extends Error {
  constructor(readonly why: Why, readonly left = 0, readonly until: number | null = null, readonly field: Field | null = null, readonly detail = '') {
    super(why)
  }
}

export interface Live {
  /** Everything, at the start and when a VM is added or removed. */
  fleet(vms: Vm[], now: number): void
  vm(vm: Vm): void
  /** The list of alerts is different now. */
  alerts(): void
  connected(ok: boolean): void
  /** The login has ended. */
  out(): void
}

export interface LogFeed {
  lines(lines: LogLine[], skipped: number): void
  end(): void
}

/** What the admin fills in. An empty token or address keeps the stored one. */
export interface AlertChoice {
  lang: Locale
  telegramOn: boolean
  telegramToken: string
  telegramChat: string
  webhookOn: boolean
  webhookUrl: string
  limitDisk: number
  limitRam: number
  limitCpu: number
}

/** The stored settings. The hub never sends a token or a whole address back. */
export interface Settings extends Omit<AlertChoice, 'telegramToken' | 'webhookUrl'> {
  telegramSaved: boolean
  webhookHost: string
  logDays: number
  heartbeatHost: string
  heartbeat: { at: number; why: SendProblem | '' }
}

export interface Chat {
  id: string
  title: string
}

export type Loan = Exclude<AccessMode, 'monitor'>
export interface OpenAccess {
  vm: string
  mode: Loan
  until: number
}
export type Action = 'start' | 'stop' | 'restart'
export type Scenario = 'incident' | 'healthy' | 'single' | 'empty'

/** Why a terminal ended. Empty means that the shell ended by itself, for example with "exit". */
export type ShellEnd =
  | '' | 'key' | 'passphrase' | 'wrong-passphrase' | 'user' | 'host-key' | 'untrusted' | 'ssh' | 'lost' | 'server' | 'out'
  | 'locked' | 'mode' | 'offline' | 'slow' | 'busy' | 'failed'

export interface ShellLogin {
  user: string
  /** The content of the key file. It stays in the browser. */
  key: Uint8Array<ArrayBuffer>
  passphrase: string
  /** What the server showed last time, or empty. */
  hostKey: string
  cols: number
  rows: number
}
export interface ShellFeed {
  /** The next output comes after shown was called, so that nothing piles up. */
  output(bytes: Uint8Array, shown: () => void): void
  /** This browser has not seen the server before. Go on with trust() or close(). */
  first(hostKey: string): void
  ready(): void
  /** hostKey is set when the server showed another one than last time. */
  ended(why: ShellEnd, hostKey: string): void
}
export interface Shell {
  write(bytes: Uint8Array<ArrayBuffer>): void
  resize(cols: number, rows: number): void
  trust(): void
  close(): void
}

/** What only the version with sample data has. */
export interface Demo {
  Switcher: Component
  scenario: Ref<Scenario>
  load(next: Scenario): void
  connect(name: string, ceiling: AccessMode): void
}

/** There are two of these: http.ts talks to the hub, demo.ts invents everything. */
export interface Api {
  demo: Demo | null
  /** The kinds of access that can be opened. */
  kinds: Loan[]
  /** True when logged in. Refused with "blocked" when this network may not try. */
  session(): Promise<boolean>
  password(username: string, password: string): Promise<void>
  code(code: string): Promise<void>
  logout(): Promise<void>
  live(on: Live): () => void
  alerts(): Promise<Alert[]>
  settings(): Promise<Settings>
  saveAlerts(choice: AlertChoice): Promise<void>
  /** Sends a message with these settings, without saving them. Empty means that it worked. */
  testAlerts(choice: AlertChoice): Promise<Record<string, SendProblem | ''>>
  /** Who wrote to the bot lately. */
  chats(token: string): Promise<Chat[]>
  /** An empty address turns the heartbeat off. */
  saveHeartbeat(url: string): Promise<void>
  saveLogDays(days: number): Promise<void>
  audit(): Promise<AuditEntry[]>
  stops(vm: string, container: string): Promise<Stop[]>
  stopLog(id: number): Promise<StopLog>
  log(vm: string, container: string, on: LogFeed): () => void
  usage(vm: string, range: RangeKey): Promise<{ cpu: Point[]; ram: Point[] }>
  enrol(name: string): Promise<{ token: string; hub: string; until: number }>
  devices(): Promise<Device[]>
  forget(id: string): Promise<void>
  /** The key for the authenticator app. Only the page that added the VM can ask, with its token. */
  newKey(vm: string, token: string): Promise<{ secret: string; uri: string }>
  /** The key counts from here on. */
  confirmKey(vm: string, token: string, code: string): Promise<void>
  /** What this browser has open, also from before the page was loaded. */
  access(): Promise<OpenAccess[]>
  /** Returns when the access ends. */
  unlock(vm: string, mode: Loan, code: string): Promise<number>
  lock(vm: string): Promise<void>
  /** Logs in to the VM with SSH. The hub passes on what it cannot read. */
  shell(vm: string, login: ShellLogin, on: ShellFeed): Shell
  /** Returns when Docker is done. */
  act(vm: string, container: string, action: Action): Promise<void>
}
