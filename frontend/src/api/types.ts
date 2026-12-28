/**
 * Data contract between the frontend and the Go backend.
 * The hub's side of it is backend/internal/hub/live.go. The sample data in ./mock.ts uses it too.
 * All times are Unix milliseconds. All sizes are megabytes.
 */
export type AccessMode = 'monitor' | 'control' | 'terminal'
export type VmLink = 'live' | 'offline'
export type ContainerState = 'created' | 'running' | 'paused' | 'restarting' | 'exited' | 'unknown' | 'removed'
/** done: finished without an error. outside: stopped on the VM. manual: stopped from MyVM. */
export type StopReason = 'oom' | 'crash' | 'done' | 'outside' | 'manual'
export type Protection = 'myvm' | 'agent' | 'tunnel' | 'database' | 'owner'
export type LogLevel = 'info' | 'warn' | 'error'
export type RangeKey = '1h' | '24h' | '7d' | '90d'
export type Metric = 'cpu' | 'ram'

export interface LogLine {
  at: number
  level: LogLevel
  text: string
}

/** Black box record: captured by the agent when a container stops, kept after removal. */
export interface Stop {
  id: number
  at: number
  reason: StopReason
  exitCode: number
  /** The last lines, only sent with the container itself. */
  tail?: LogLine[]
}

export interface StopLog {
  logs: LogLine[]
  ram: Point[]
  logError: string
}

export interface Container {
  id: string
  vmId: string
  name: string
  image: string
  state: ContainerState
  cpuPct: number
  ramMb: number
  ramLimitMb: number | null
  since: number
  networks: string[]
  protectedAs: Protection | null
  /** Why it is not running, when known. */
  stop: Stop | null
}

export interface DockerNetwork {
  name: string
  driver: string
  containers: number
}

export interface Vm {
  id: string
  name: string
  note: string
  tag: number
  isHub: boolean
  link: VmLink
  lastSeen: number
  /** Docker on this VM does not answer, so the containers are not known. */
  dockerDown: boolean
  /** Highest mode allowed. Set on the VM when the agent is installed; the web app cannot raise it. */
  ceiling: AccessMode
  /** This VM has a code of its own in the authenticator app. Without one, access cannot be opened. */
  hasKey: boolean
  cores: number
  os: string
  cpuPct: number
  ramUsedMb: number
  ramTotalMb: number
  diskUsedMb: number
  diskTotalMb: number
  images: number
  networks: DockerNetwork[]
  containers: Container[]
}

/** v is null when the agent sent nothing, so charts show a gap instead of a guess. */
export interface Point {
  t: number
  v: number | null
}

export type AlertKind = 'container-stopped' | 'vm-offline' | 'disk-high' | 'ram-high' | 'cpu-high' | 'docker-down'

export interface Alert {
  id: number
  kind: AlertKind
  vmId: string
  containerId: string | null
  subject: string
  /** Why the container stopped. */
  reason: StopReason | ''
  value: number | null
  /** The container did not stay down: Docker started it again, or it was removed. */
  note: '' | 'back' | 'gone'
  at: number
  resolvedAt: number | null
  sentTo: string[]
  failedTo: string[]
}

export type AuditAction =
  | 'login' | 'login-failed' | 'open-control' | 'open-terminal' | 'lock'
  | 'restart' | 'stop' | 'start' | 'vm-added' | 'vm-revoked' | 'code-failed'
  | 'reset-password' | 'reset-username' | 'reset-authenticator'
  | 'show-key' | 'change-alerts' | 'change-heartbeat' | 'change-logs' | 'forget-device'

export interface Device {
  id: string
  label: string
  lastUsed: number
  current: boolean
}

export interface AuditEntry {
  id: number
  at: number
  action: AuditAction
  subject: string
  vm: string | null
  device: string
  ok: boolean
  /** It was sent to the VM, but the connection ended before the result came back. */
  unknown?: boolean
}
