// The SSH client. It is the Go program in backend/cmd/sshwasm, and this file gives it a
// WebSocket. The private key exists only in the memory of this worker and of the page.
import type { ShellEnd, ShellLogin } from '../api/api'
import startUrl from './wasm_exec.js?url'
import wasmUrl from './ssh.wasm?url'

export type ToWorker =
  | { do: 'open'; url: string; login: ShellLogin }
  | { do: 'write'; bytes: Uint8Array<ArrayBuffer> }
  | { do: 'resize'; cols: number; rows: number }
  | { do: 'trust' | 'shown' }
export type FromWorker =
  | { is: 'output'; bytes: Uint8Array<ArrayBuffer> }
  | { is: 'first'; hostKey: string }
  | { is: 'ready' }
  | { is: 'ended'; why: ShellEnd; hostKey: string }

interface Client {
  receive(bytes: Uint8Array): void
  lost(): void
  write(bytes: Uint8Array): void
  resize(cols: number, rows: number): void
  shown(): void
  trusted(): void
}
interface Go {
  importObject: WebAssembly.Imports
  run(program: WebAssembly.Instance): Promise<void>
}
declare const globalThis: {
  Go: new () => Go
  sshOpen(login: Omit<ShellLogin, 'hostKey'> & { known: string }, on: object): Client
}

const page = self as unknown as Worker
const tell = (m: FromWorker, give: ArrayBuffer[] = []) => page.postMessage(m, give)
let client: Client | undefined

page.onmessage = ({ data }: MessageEvent<ToWorker>) => {
  if (data.do === 'open') void open(data.url, data.login)
  else if (data.do === 'write') client?.write(data.bytes)
  else if (data.do === 'resize') client?.resize(data.cols, data.rows)
  else if (data.do === 'trust') client?.trusted()
  else client?.shown()
}

async function open(url: string, login: ShellLogin) {
  try {
    await import(/* @vite-ignore */ startUrl)
    const go = new globalThis.Go()
    const { instance } = await WebAssembly.instantiateStreaming(fetch(wasmUrl), go.importObject)
    void go.run(instance)
  } catch {
    return tell({ is: 'ended', why: 'server', hostKey: '' })
  }
  let socket: WebSocket | undefined
  const waiting: Uint8Array<ArrayBuffer>[] = []
  /** What the hub said when it ended the connection. It knows more than the SSH client. */
  let because: ShellEnd | undefined
  /** Connects with the first bytes: the client has read the key by then, and found it usable. */
  const connect = () => {
    const s = new WebSocket(url)
    s.binaryType = 'arraybuffer'
    let opened = false
    s.onopen = () => {
      opened = true
      waiting.splice(0).forEach((b) => s.send(b))
    }
    s.onmessage = (e: MessageEvent<ArrayBuffer>) => client?.receive(new Uint8Array(e.data))
    s.onclose = (e) => {
      because = (e.reason as ShellEnd) || (opened ? undefined : 'server')
      client?.lost()
    }
    return s
  }
  const { hostKey, ...rest } = login
  client = globalThis.sshOpen({ ...rest, known: hostKey }, {
    send(bytes: Uint8Array<ArrayBuffer>) {
      socket ??= connect()
      if (socket.readyState === WebSocket.CONNECTING) waiting.push(bytes)
      else socket.send(bytes)
    },
    output: (bytes: Uint8Array<ArrayBuffer>) => tell({ is: 'output', bytes }, [bytes.buffer]),
    trust: (shown: string) => tell({ is: 'first', hostKey: shown }),
    ready: () => tell({ is: 'ready' }),
    ended(why: ShellEnd, shown: string) {
      socket?.close()
      tell({ is: 'ended', why: why === 'lost' ? (because ?? why) : why, hostKey: shown })
    },
  })
  login.key.fill(0)
}
