import { button, expect, test } from '../base'
import { readFileSync } from 'node:fs'
import type { Page } from '@playwright/test'
import { code, docker, newQr, setup, shell } from '../hub/lab'

// Every test needs what the ones before it did.
test.describe.configure({ mode: 'serial' })

const password = 'only used in this test'
let secret = ''

/** In the log of an agent. "not connected to the hub" is there as well. */
const connected = 'msg="connected to the hub"'

async function login(page: Page) {
  await page.goto('/')
  await page.fill('#l-user', 'owner')
  await page.fill('#l-pass', password)
  await page.click('form .btn')
  await page.fill('#l-code', await code(secret))
  await page.click('form .btn')
  await expect(page.locator('.rail')).toBeVisible()
}

/** The commands that the guide shows for a task, to be run from any folder without a terminal. */
async function guide(page: Page, vm: string, task: string, mode = '') {
  await page.goto(`/guide?vm=${vm}${mode && `&mode=${mode}`}#${task}`)
  await expect(page.locator(`#${task} pre`).first()).toBeVisible()
  return (await page.locator(`#${task} pre`).allInnerTexts()).map((c) => `cd /\n${c.replace('docker exec -it', 'docker exec')} 2>&1`)
}

// The content security policy of the web server is part of this test: the page may not
// write a single error to the console.
test('from an empty VM to a container that is stopped from the page', async ({ page }) => {
  secret = await setup('owner', password, 'myvm')
  await test.step('log in', async () => {
    await login(page)
    await expect(page.locator('main h1')).toHaveText('vm-1')
    // The container that prepares the database has finished, which is no news.
    await expect(page.locator('nav, aside').first()).toContainText('Healthy')
  })

  let key = ''
  await test.step('add a VM with the command from the page', async () => {
    await page.goto('/vms/new')
    await page.fill('#a-name', 'vm-2')
    await page.check('input[value=control]')
    await page.click('.box .btn')
    const command = await page.locator('.cmd code, .cmd pre').first().innerText()
    // The pretend VMs have no tunnel between them, so the address is replaced, and the agent
    // learns where the other VM is. Everything else is what an owner would paste.
    shell(2, `command -v curl >/dev/null || apk add -q curl
      mkdir -p ~/myvm-agent && cd ~/myvm-agent
      printf 'services:\\n  agent:\\n    extra_hosts: ["vm1:%s"]\\n' "$(getent hosts vm1 | cut -d' ' -f1)" > compose.override.yml`)
    const shown = page.waitForResponse('**/api/vms/vm-2/key', { timeout: 60_000 })
    shell(2, `docker run -d --name web --stop-timeout 1 alpine:3.25 sh -c 'while true; do echo tick; sleep 1; done'\n${command.replaceAll('127.0.0.1:18080', 'vm1:8080')} 2>&1`)
    key = (await (await shown).json()).secret
    await page.fill('#a-code', await code(key))
    await page.keyboard.press('Enter')
    await page.waitForURL('**/vms/vm-2')
  })

  await test.step('read a log and stop the container', async () => {
    await page.goto('/vms/vm-2/containers/web')
    await expect(page.getByText('tick').first()).toBeVisible()
    await page.getByRole('button', { name: /^Open access/ }).first().click()
    await page.fill('#unlock-code', await code(key))
    await page.keyboard.press('Enter')
    await expect(page.locator('dialog[open]')).toHaveCount(0)
    await button(page, 'Stop').click()
    await button(page, 'Yes, stop').click()
    await expect(page.locator('.why h2')).toHaveText('web was stopped by an admin')
    expect(docker(2, 'inspect', '-f', '{{.State.Running}}', 'web')).toBe('false')
  })

  await test.step('everything is still there after an update', async () => {
    await button(page, 'Lock now').click()
    await expect(button(page, 'Open access to start it')).toBeVisible()
    await page.goto('about:blank') // a page would complain while the hub is away
    shell(1, 'cd /root/myvm && docker compose down 2>&1 && docker compose up -d 2>&1')
    shell(2, 'cd ~/myvm-agent && docker compose up -d --force-recreate 2>&1')
    await expect.poll(() => shell(2, 'docker logs myvm-agent 2>&1'), { timeout: 60_000 }).toContain(connected)
    await page.goto('/vms/vm-2/containers/web')
    await expect(page.locator('.why h2')).toHaveText('web was stopped by an admin')
    await button(page, 'Open access to start it').click()
    await page.fill('#unlock-code', await code(key))
    await page.keyboard.press('Enter')
    await button(page, 'Start').click()
    await expect(page.locator('.state', { hasText: 'Running' })).toBeVisible()
  })
})

test('the web server passes on the address that the tunnel reports', async ({ request }) => {
  await request.post('/api/login/password', {
    headers: { 'CF-Connecting-IP': '203.0.113.9', Origin: 'http://127.0.0.1:18080' }, data: { username: 'owner', password: 'wrong' },
  })
  const blocks = docker(1, 'exec', 'myvm-db', 'psql', '-U', 'myvm', '-Atc', 'SELECT * FROM login_block')
  expect(blocks).toContain('203.0.113.9')
})

test('the commands of the guide do what the guide says', async ({ page }) => {
  await login(page)
  await test.step('allow more on a VM, on the hub and elsewhere', async () => {
    for (const [name, vm, mode, says] of [['vm-1', 1, 'control', 'Control'], ['vm-2', 2, 'terminal', 'Terminal'], ['vm-2', 2, 'control', 'Control']] as const) {
      const [allow] = await guide(page, name, 'mode', mode)
      shell(vm, allow)
      if (vm === 1) await page.goto(`/guide?vm=${name}&mode=${mode}#mode`) // the page may have missed the hub for a moment
      await expect(page.locator('#mode')).toContainText(`${name} allows ${says}.`, { timeout: 60_000 })
    }
    await expect(page.locator('#mode pre')).toHaveCount(0) // vm-2 has a code already
  })
  await test.step('check and restart the agent', async () => {
    const [list, restart, log] = await guide(page, 'vm-2', 'silent')
    expect(shell(2, list)).toMatch(/Up .*myvm-agent/)
    shell(2, restart)
    await expect.poll(() => shell(2, log), { timeout: 30_000 }).toContain(connected)
  })
  await test.step('back up', async () => {
    const [backup] = await guide(page, 'vm-1', 'backup')
    expect(shell(1, backup)).toMatch(/-rw-------.*myvm\.env\n.*-rw-------.*myvm\.sql|-rw-------.*myvm\.sql\n.*-rw-------.*myvm\.env/)
    expect(shell(1, 'cmp ~/myvm.env /root/myvm/.env && grep -c "CREATE TABLE" ~/myvm.sql && rm ~/myvm.env ~/myvm.sql')).toMatch(/^[1-9]/)
  })
  await test.step('unblock', async () => {
    const [unban] = await guide(page, 'vm-1', 'unban')
    expect(shell(1, unban)).toContain('Done.')
  })
})

// The hub's own VM, because its agent is on a network without a way out, and with a firewall
// like the one of a new cloud server: only port 22 is open.
test('a terminal on the VM itself, and nobody in between can read it', async ({ page }) => {
  shell(1, `apk add -q openssh-server openssh-keygen procps tcpdump >/dev/null
    ssh-keygen -A >/dev/null
    adduser -D ops && echo 'ops:*' | chpasswd -e 2>/dev/null
    mkdir -p /home/ops/.ssh && cd /home/ops/.ssh
    ssh-keygen -q -t ed25519 -N '' -f plain && ssh-keygen -q -t rsa -b 3072 -N 'open sesame' -f locked
    cat plain.pub locked.pub > authorized_keys && chown -R ops /home/ops && chmod 700 . && chmod 600 authorized_keys
    /usr/sbin/sshd
    iptables -A INPUT -m state --state RELATED,ESTABLISHED -j ACCEPT
    iptables -A INPUT -i lo -j ACCEPT
    iptables -A INPUT -p tcp -m state --state NEW --dport 22 -j ACCEPT
    iptables -A INPUT -j REJECT --reject-with icmp-host-prohibited
    cd /root/myvm && sed -i 's/^MYVM_MODE=.*/MYVM_MODE=terminal/' .env && docker compose up -d 2>&1
    nohup tcpdump -q -i any -s 0 -w /tmp/traffic tcp port 8080 or tcp port 8081 >/dev/null 2>&1 &`)
  const key = await newQr(1, 'agent')
  const plain = shell(1, 'cat /home/ops/.ssh/plain')
  const file = (name: string, text: string) => ({ name, mimeType: 'text/plain', buffer: Buffer.from(`${text}\n`) })
  const screen = page.locator('.xterm-rows')
  const problem = page.locator('main .error')
  const prompt = () => expect(screen).toContainText('vm-1:~$')
  const run = async (line: string, answer: string | RegExp) => {
    await page.keyboard.type(`${line}\n`)
    await expect(screen).toContainText(answer)
  }

  await test.step('open access and log in', async () => {
    await login(page)
    await page.goto('/vms/vm-1/terminal')
    await button(page, 'Open terminal').click()
    await page.fill('#unlock-code', await code(key))
    await page.keyboard.press('Enter')
    await page.fill('#ssh-user', 'nobody')
    await page.setInputFiles('input[type=file]', file('plain.pub', shell(1, 'cat /home/ops/.ssh/plain.pub')))
    await button(page, 'Connect').click()
    await expect(problem).toContainText('not a private key')
    await page.setInputFiles('input[type=file]', file('plain', plain))
    await button(page, 'Connect').click()
    await expect(page.locator('.over .print')).toHaveText(shell(1, `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub | cut -d' ' -f2`))
    await button(page, 'Yes, connect').click()
    await expect(problem).toHaveText('vm-1 does not accept this key for the user nobody.')
    await page.fill('#ssh-user', 'ops')
    await button(page, 'Connect').click()
    await button(page, 'Yes, connect').click()
    await prompt()
  })

  await test.step('use it', async () => {
    await run('whoami', /ops/)
    await run('stty size', /\d+ \d+/)
    const before = (await screen.innerText()).match(/(\d+) (\d+)/)!
    await page.setViewportSize({ width: 900, height: 600 })
    await page.keyboard.type('clear\n')
    await expect(async () => {
      await page.keyboard.type('stty size\n')
      const now = (await screen.innerText()).match(/(\d+) (\d+)/)
      expect(Number(now?.[1])).toBeLessThan(Number(before[1]))
      expect(Number(now?.[2])).toBeLessThan(Number(before[2]))
    }).toPass({ timeout: 8000 })
    await page.keyboard.type('top\n')
    await expect(screen).toContainText('PID')
    await page.keyboard.type('q')
    await page.keyboard.type('clear\n')
    await page.evaluate(() => {
      const data = new DataTransfer()
      data.setData('text/plain', 'echo pasted-$((20+3))\n')
      document.querySelector('.xterm-helper-textarea')!.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true }))
    })
    await page.keyboard.press('Enter')
    await expect(screen).toContainText('pasted-23')
    await run('seq 1 300000; echo end-of-$((40+2))', 'end-of-42')
    await run(': typed-in-secret; echo ok-$((1+1))', 'ok-2')
  })

  await test.step('locking ends the session on the VM too', async () => {
    const sessions = () => shell(1, 'pgrep -u ops | wc -l')
    expect(Number(sessions())).toBeGreaterThan(0)
    await button(page, 'Lock now').first().click()
    await expect(page.locator('.shut')).toBeVisible()
    await expect.poll(sessions, { timeout: 10_000 }).toBe('0')
  })

  await test.step('a key with a passphrase, and a server that changed', async () => {
    await button(page, 'Open terminal').click()
    await page.fill('#unlock-code', await code(key))
    await page.keyboard.press('Enter')
    await page.setInputFiles('input[type=file]', file('locked', shell(1, 'cat /home/ops/.ssh/locked')))
    await button(page, 'Connect').click()
    await expect(problem).toContainText('has a passphrase')
    await page.fill('#ssh-pass', 'open says me')
    await button(page, 'Connect').click()
    await expect(problem).toHaveText('This passphrase is wrong.')
    await page.fill('#ssh-pass', 'open sesame')
    await button(page, 'Connect').click()
    await prompt() // without a question: the server is known by now
    await run('echo in-$((3+4))', 'in-7')
    await page.keyboard.type('exit\n')
    await expect(page.locator('.done')).toContainText('The session has ended.')
    const old = await page.evaluate(() => localStorage.getItem('myvm.ssh.vm-1'))
    shell(1, 'rm /etc/ssh/ssh_host_* && ssh-keygen -A >/dev/null && pkill -f sbin/sshd; sleep 0.5; /usr/sbin/sshd')
    await button(page, 'Connect again').click()
    await expect(page.locator('.card h2')).toHaveText('The server of vm-1 is not the one from last time')
    expect(old).toContain(await page.locator('dd.print').first().innerText())
    await button(page, 'I compared it, trust the new one').click()
    await prompt()
    await run('echo in-$((4+4))', 'in-8')
    shell(1, 'pkill -f sbin/sshd; true')
  })

  await test.step('the key and the typed text appear nowhere', async () => {
    const body = plain.split('\n')[2]
    const kept = await page.evaluate(async () => JSON.stringify([{ ...localStorage }, { ...sessionStorage }, await indexedDB.databases(), await caches.keys(), document.cookie]))
    expect(kept).toContain('SHA256:')
    expect(kept).not.toContain('PRIVATE')
    expect(kept).not.toContain(body)
    const count = (what: string) => Number(shell(1, `strings -n 8 /tmp/traffic | grep -cF -- '${what}' || true`))
    shell(1, 'pkill tcpdump; sleep 0.5')
    expect(count('SSH-2.0-Go'), 'the recording works').toBeGreaterThan(0)
    for (const what of [body, 'PRIVATE KEY', 'typed-in-secret', 'open sesame']) expect(count(what), what).toBe(0)
    const logs = shell(1, 'for c in myvm-backend myvm-frontend myvm-agent myvm-db; do docker logs $c 2>&1; done')
    expect(logs).toContain('terminal opened')
    for (const what of [body, 'PRIVATE KEY', 'typed-in-secret', 'open sesame']) expect(logs).not.toContain(what)
  })
})

// The commands of the README, with all data deleted in between.
test('a backup brings everything back', async ({ page }) => {
  const readme = readFileSync(new URL('../../../README.md', import.meta.url), 'utf8')
  const [backup, restore] = [...readme.split('## Back up and restore')[1].matchAll(/```sh\n(.*?)```/gs)].map((m) => m[1])
  shell(1, `cd /root/myvm\n${backup}\ndocker compose down --volumes 2>&1`)
  const log = `docker logs --since ${shell(2, 'date -u +%Y-%m-%dT%H:%M:%SZ')} myvm-agent 2>&1`
  // Somebody who types the commands gives the other VMs time to call in between.
  for (const line of restore.trim().split('\n')) {
    shell(1, `cd /root/myvm && ${line} 2>&1`)
    shell(2, 'docker restart -t 2 myvm-agent && sleep 3')
  }
  await expect.poll(() => shell(2, log), { timeout: 90_000 }).toContain(connected)
  expect(shell(2, log), 'no hub without data was there to refuse it').not.toContain('does not accept')
  await login(page)
  await page.goto('/audit')
  await expect(page.getByText('Stopped web').first()).toBeVisible()
  await page.goto('/vms/vm-2/containers/web')
  await expect(page.locator('.state', { hasText: 'Running' })).toBeVisible()
  await page.goto('/vms/vm-1')
  await expect(page.locator('main h1')).toHaveText('vm-1')
})

test('a VM is taken out with the commands of the guide', async ({ page }) => {
  await login(page)
  const [revoke, remove] = await guide(page, 'vm-2', 'remove')
  expect(shell(1, revoke)).toContain('Done.')
  shell(2, remove)
  expect(shell(2, "docker ps -a --format '{{.Names}}'").split('\n').sort()).toEqual(['web'])
  await page.goto('/')
  await expect(page.locator('.rail').getByText('vm-2')).toHaveCount(0, { timeout: 60_000 })
})
