import { execFileSync, spawn } from 'node:child_process'
import { createHmac } from 'node:crypto'
import { fileURLToPath } from 'node:url'

const script = fileURLToPath(new URL('../../../backend/lab/lab.sh', import.meta.url))
const wsl = process.platform === 'win32'
const onLinux = (path: string) => path.replace(/^(\w):/, (_, disk: string) => `/mnt/${disk.toLowerCase()}`).replaceAll('\\', '/')
const line = (args: string[]): [string, string[]] => (wsl ? ['wsl.exe', ['-d', 'Ubuntu', '-e', ...args]] : [args[0], args.slice(1)])

/** Runs lab.sh. SET=e2e keeps the tests away from the data of the usual lab. */
export function lab(...args: string[]) {
  const [cmd, rest] = line(['env', 'SET=e2e', 'bash', onLinux(script), ...args])
  return execFileSync(cmd, rest, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] })
}

/** Runs a script on one of the pretend VMs, like someone who pastes it into a terminal. */
export function shell(vm: 1 | 2, script: string) {
  const [cmd, rest] = line(['docker', 'exec', '-i', `myvm-lab-vm${vm}`, 'sh', '-e'])
  return execFileSync(cmd, rest, { encoding: 'utf8', input: script, stdio: ['pipe', 'pipe', 'pipe'] }).trim()
}

/** Runs a Docker command inside one of the pretend VMs. */
export function docker(vm: 1 | 2, ...args: string[]) {
  const [cmd, rest] = line(['docker', 'exec', `myvm-lab-vm${vm}`, 'docker', ...args])
  return execFileSync(cmd, rest, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim()
}

export interface Request { host: string; path: string; body: string }
/** What the hub sent to Telegram, the webhook and the heartbeat service. */
export const seen = () => JSON.parse(lab('seen')) as Request[]

const last: Record<string, number> = {}
/** The code of the authenticator app. A code works only once. The next one is accepted a little early. */
export async function code(secret: string) {
  const now = () => Math.floor(Date.now() / 30000)
  const used = last[secret] ?? 0
  while (now() < used) await new Promise((r) => setTimeout(r, 200))
  last[secret] = Math.max(now(), used + 1)
  return codeAt(secret, last[secret])
}
/** Six digits that are not a code of this app now. */
export function wrongCode(secret: string) {
  const step = Math.floor(Date.now() / 30000)
  const near = [-2, -1, 0, 1, 2].map((d) => codeAt(secret, step + d))
  return ['000000', '111111', '222222', '333333', '444444', '555555'].find((c) => !near.includes(c))!
}
function codeAt(secret: string, step: number) {
  const bits = [...secret].map((c) => 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(c).toString(2).padStart(5, '0')).join('')
  const counter = Buffer.alloc(8)
  counter.writeBigUInt64BE(BigInt(step))
  const sum = createHmac('sha1', Buffer.from(bits.match(/.{8}/g)!.map((b) => parseInt(b, 2)))).update(counter).digest()
  return String((sum.readUInt32BE(sum[19] & 15) & 0x7fffffff) % 1e6).padStart(6, '0')
}

/** Runs a command inside a container of a pretend VM and answers its questions, like someone at a terminal. */
function talk(vm: 1 | 2, container: string, run: string[], answers: [question: string, answer: (out: string) => string | Promise<string>][]) {
  return new Promise<string>((done, fail) => {
    const [cmd, args] = line(['docker', 'exec', '-i', `myvm-lab-vm${vm}`, 'docker', 'exec', '-i', container, ...run])
    const p = spawn(cmd, args)
    let out = ''
    p.stdout.on('data', async (b: Buffer) => {
      out += b.toString()
      if (!answers.length || !out.endsWith(answers[0][0])) return
      const [, answer] = answers.shift()!
      p.stdin.write(`${await answer(out)}\n`)
    })
    p.on('close', (status) => (status === 0 ? done(keyIn(out)) : fail(new Error(`${run.join(' ')} ended with ${status}: ${out}`))))
  })
}
const keyIn = (out: string) => out.match(/into the app: ([A-Z2-7 ]+)/)![1].replaceAll(' ', '')

/** Runs "myvm setup" the way an admin does, and returns the key of the authenticator app. */
export const setup = (username: string, password: string, program = '/lab/myvm') =>
  talk(1, 'myvm-backend', [program, 'setup'], [
    ['Username: ', () => username],
    ['characters): ', () => password],
    ['again: ', () => password],
    ['from the app: ', (out) => code(keyIn(out))],
  ])

/** Runs "agent new-qr" on a VM, and returns the new key. */
export const newQr = (vm: 1 | 2, program = '/lab/agent') => talk(vm, 'myvm-agent', [program, 'new-qr'], [['from the app: ', (out) => code(keyIn(out))]])
