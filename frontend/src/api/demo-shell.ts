import type { Shell, ShellFeed, ShellLogin } from './api'
import type { SampleVm } from './mock'

const hostKey = 'ssh-ed25519 SHA256:q8cT5ZQe0yVnBqk4b8mXw2sY1rJ6uLhD3fGpK7tN9aE'

/** A few commands with invented answers, on the same screen as the real terminal. */
export function pretendShell(vm: SampleVm, login: ShellLogin, on: ShellFeed): Shell {
  const prompt = `\x1b[33m${login.user}@${vm.name}:~$\x1b[0m `
  const past: string[] = []
  let line = ''
  let at = 0
  let open = true
  const say = (s: string) => open && on.output(new TextEncoder().encode(s.replaceAll('\n', '\r\n')), () => {})
  const start = () => {
    if (!open) return
    on.ready()
    say(`Simulation. Not connected to a VM. Type help to see what works.\n${prompt}`)
  }
  const show = (next: string) => {
    say(`\r\x1b[K${prompt}${next}`)
    line = next
  }
  const run = () => {
    const cmd = line.trim()
    line = ''
    say('\n')
    if (cmd) past.push(cmd)
    at = past.length
    if (cmd === 'exit') {
      open = false
      return on.ended('', '')
    }
    if (cmd === 'clear') return say(`\x1b[H\x1b[2J${prompt}`)
    say((cmd ? `${reply(vm, login.user, cmd)}\n` : '') + prompt)
  }
  setTimeout(() => {
    if (!open) return
    if (login.hostKey) start()
    else on.first(hostKey)
  }, 400)
  return {
    write(bytes) {
      const s = new TextDecoder().decode(bytes)
      if (s.startsWith('\x1b')) {
        const step = { A: -1, B: 1 }[s.at(-1)!]
        if (step) show(past[(at = Math.min(past.length, Math.max(0, at + step)))] ?? '')
        return
      }
      for (const c of s) {
        if (c === '\r') run()
        else if (c === '\x03') say(`^C\n${prompt}`), (line = '')
        else if (c === '\x7f') line && (say('\b \b'), (line = line.slice(0, -1)))
        else if (c >= ' ') say(c), (line += c)
      }
    },
    resize() {},
    trust: start,
    close: () => (open = false),
  }
}

function reply(v: SampleVm, user: string, line: string): string {
  const gb = (mb: number) => `${(mb / 1000).toFixed(1)}G`
  if (line === 'help') return 'docker ps\ndf -h\nfree -h\nuptime\nwhoami\nclear\nexit'
  if (line === 'whoami') return user
  if (line === 'uptime') return ` up 31 days,  1 user,  load average: ${(v.cpuPct / 50).toFixed(2)}, 0.41, 0.38`
  if (line === 'df -h') return `Filesystem      Size  Used Avail Use% Mounted on\n/dev/sda1        ${gb(v.diskTotalMb)} ${gb(v.diskUsedMb)} ${gb(v.diskTotalMb - v.diskUsedMb)}  ${Math.round((v.diskUsedMb / v.diskTotalMb) * 100)}% /`
  if (line === 'free -h') return `               total        used        free\nMem:            ${gb(v.ramTotalMb)}        ${gb(v.ramUsedMb)}        ${gb(v.ramTotalMb - v.ramUsedMb)}`
  if (line === 'docker ps') return ['NAMES                 IMAGE', ...v.containers.filter((c) => c.state === 'running').map((c) => c.name.padEnd(22) + c.image)].join('\n')
  return `${line.split(' ')[0]}: command not found`
}
