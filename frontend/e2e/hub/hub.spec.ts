import type { Page } from '@playwright/test'
import { button, expect, healthy, test } from '../base'
import { code, docker, lab, newQr, seen, setup, wrongCode } from './lab'

const image = 'alpine:3.25'
const user = 'owner'
const password = 'only used in this test'
const token = '123456789:AAsampleonlysampleonlysampleonlysample'
const state = 'e2e/results/hub-session.json'
const start = (vm: 1 | 2, name: string, script: string, ...flags: string[]) =>
  docker(vm, 'run', '-d', '--name', name, '--log-opt', 'max-size=1m', ...flags, image, 'sh', '-c', script)
/** Messages that Telegram received. */
const messages = () => seen().filter((r) => r.path.endsWith('/sendMessage')).map((r) => JSON.parse(r.body) as { chat_id: string; text: string })
/** Every line about something. Problems that come at almost the same time share a message. */
const lines = (start: string) => messages().flatMap((m) => m.text.split('\n')).filter((l) => l.startsWith(start))
const told = (text: string) => expect.poll(() => messages().some((m) => m.text.includes(text)), { timeout: 40_000, message: `a message with "${text}"` }).toBe(true)
const login = async (page: Page) => {
  await page.goto('/login')
  await page.fill('#l-user', user)
  await page.fill('#l-pass', password)
  await page.click('form .btn')
  await page.fill('#l-code', await code(secret))
  await page.click('form .btn')
  await expect(page.locator('main h1')).toHaveText('vm-1')
}
/** Opens access to the VM on this page with a code from the authenticator app. */
const open = async (page: Page, key: string) => {
  await page.getByRole('button', { name: /^Open access/ }).click()
  await page.fill('#unlock-code', await code(key))
  await page.keyboard.press('Enter')
  await expect(page.locator('dialog[open]')).toHaveCount(0)
}
const act = (page: Page, vm: string, path: string) => page.evaluate(async (p) => {
  const res = await fetch(`/api/vms/${p}`, { method: 'POST' })
  return `${res.status} ${(await res.json().catch(() => ({}))).error ?? ''}`.trim()
}, `${vm}/containers/${path}`)
const running = (vm: 1 | 2, name: string) => docker(vm, 'inspect', '-f', '{{.State.Running}} {{.State.StartedAt}}', name)
let secret = ''
let vm2 = ''

test.describe.configure({ mode: 'serial' })
// Refused logins and a stopped hub are part of these tests, and Chrome reports each of them.
test.use({ allowed: [/^Failed to load resource/] })

test.beforeAll(async () => {
  test.setTimeout(120_000)
  lab('stack')
  secret = await setup(user, password)
})
test.afterAll(() => {
  for (const vm of [1, 2] as const) docker(vm, 'ps', '-aq', '--filter', 'name=^e2e-').split('\n').filter(Boolean).forEach((id) => docker(vm, 'rm', '-f', id))
})

test('login with a password and a code', async ({ page }) => {
  await page.goto('/containers')
  await page.waitForURL('**/login')
  await page.fill('#l-user', user)
  await page.fill('#l-pass', 'not the password')
  await page.click('form .btn')
  await expect(page.locator('.error')).toContainText('4')
  await login(page)
  await page.context().storageState({ path: state })
})

test.describe('logged in', () => {
  test.use({ storageState: state })

  test('a second VM is added from the page', async ({ page }) => {
    await page.goto('/vms/new')
    await page.fill('#a-name', 'vm-1')
    await page.click('.box .btn')
    await expect(page.locator('.box .error')).toBeVisible() // this name is taken
    await page.fill('#a-name', 'vm-2')
    await page.check('input[value=control]')
    await page.click('.box .btn')
    const command = await page.locator('.cmd').first().innerText()
    expect(command).toContain('MYVM_MODE=control')
    const shown = page.waitForResponse('**/api/vms/vm-2/key', { timeout: 40_000 }) // starting the agent counts too
    lab('join', command.match(/MYVM_TOKEN=(\S+)/)![1], 'control', 'Online shop')
    vm2 = (await (await shown).json()).secret
    await expect(page.locator('.qr')).toBeVisible()
    await page.fill('#a-code', wrongCode(vm2))
    await page.keyboard.press('Enter')
    await expect(page.locator('.scan .error')).toBeVisible()
    await page.fill('#a-code', await code(vm2))
    await page.keyboard.press('Enter')
    await page.waitForURL('**/vms/vm-2')
    await expect(page.locator('.sys')).toContainText('Online shop')
  })

  test('Telegram, a webhook and the heartbeat are set up on the page', async ({ page }) => {
    await page.goto('/alerts')
    await expect(page.locator('.silent')).toBeVisible()
    await page.goto('/settings')
    const form = page.locator('#alerts')
    await form.getByLabel('Telegram', { exact: true }).check()
    await page.getByLabel('Bot token').fill(token)
    await button(page, 'Find chat').click()
    await button(page, 'Lab').click()
    await expect(page.getByLabel('Chat ID')).toHaveValue('4242')
    await form.getByLabel('Webhook', { exact: true }).check()
    await page.getByLabel('Webhook URL').fill('https://192.168.1.10/hook')
    await form.locator('button[type=submit]').click()
    await expect(page.getByLabel('Webhook URL')).toHaveAttribute('aria-invalid', 'true')
    await page.getByLabel('Webhook URL').fill('https://hooks.example.com/secret-path')
    await button(page, 'Send a test').click()
    await expect(form.locator('.sent li')).toHaveText(['Telegram: test message sent', 'Webhook: test message sent'])
    await form.locator('button[type=submit]').click()
    await expect(form.getByText('Saved for hooks.example.com')).toBeVisible()
    await page.getByLabel('Heartbeat address').fill('https://hc.example.com/secret-ping')
    await page.locator('form', { has: page.getByLabel('Heartbeat address') }).locator('button[type=submit]').click()
    await expect(page.getByText('Called every minute at hc.example.com')).toBeVisible()

    expect(seen().map((r) => r.host + r.path)).toEqual(expect.arrayContaining([`api.telegram.org/bot${token}/sendMessage`, 'hooks.example.com/secret-path', 'hc.example.com/secret-ping']))
    const back = await page.evaluate(async () => (await fetch('/api/settings')).text())
    for (const hidden of [token, 'AAsample', 'secret-path', 'secret-ping']) expect(back).not.toContain(hidden)
  })

  test('a crash is reported, explained on a phone, and still explained after the container is gone', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    start(2, 'e2e-loop', 'sleep 1; exit 2', '--restart', 'always') // a later test counts its messages
    start(2, 'e2e-shop', 'echo "connecting with password=hunter2-very-secret"; echo "ERROR: database refused the connection" >&2; sleep 1; exit 3')
    await told('e2e-shop on vm-2 stopped with an error (exit code 3).')
    const text = messages().find((m) => m.text.includes('e2e-shop'))!.text.split('\n\n').find((part) => part.includes('e2e-shop'))!
    expect(text).not.toContain('hunter2')
    const link = text.match(/https?:\/\/\S+/)![0]
    const explained = async () => {
      await page.goto(link)
      await expect(page.locator('main')).toContainText('e2e-shop stopped because of an error')
      await expect(page.getByText('ERROR: database refused the connection').first()).toBeVisible()
      await expect(page.locator('main')).not.toContainText('hunter2')
      await healthy(page)
    }
    await explained()
    await page.goto('/alerts')
    const open = page.locator('.hot li', { hasText: 'e2e-shop' })
    await expect(open).toContainText('Sent to Telegram, Webhook')
    docker(2, 'rm', 'e2e-shop')
    await expect(open).toHaveCount(0) // the open page hears that it is over
    await expect(page.locator('.cold')).toContainText('e2e-shop')
    await explained()
    await expect(page.locator('main')).toContainText('Removed')
  })

  test('the page follows what happens on the VM', async ({ page }) => {
    start(1, 'e2e-site', 'while :; do echo "GET /products 200"; sleep 1; done')
    await page.goto('/vms/vm-1/containers/e2e-site')
    await expect(page.locator('.line').first()).toBeVisible()
    const lines = await page.locator('.line').count()
    await expect.poll(() => page.locator('.line').count()).toBeGreaterThan(lines)
    await page.goto('/')
    docker(1, 'stop', '-t', '1', 'e2e-site')
    await expect(page.getByText('e2e-site').first()).toBeVisible()
    await expect(page.locator('main')).toContainText('stopped outside MyVM')
    docker(1, 'start', 'e2e-site')
    await expect(page.locator('main')).not.toContainText('stopped outside MyVM')
    expect(messages().filter((m) => m.text.includes('e2e-site')), 'stopping on purpose is no news').toHaveLength(0)
  })

  test('containers are stopped, started and restarted with a code', async ({ page, context }) => {
    start(2, 'e2e-job', 'echo "job started"; while :; do sleep 1; done', '--stop-timeout', '1')
    await page.goto('/vms/vm-2/containers/e2e-job')
    await expect(page.locator('.state', { hasText: 'Running' })).toBeVisible()
    expect(await act(page, 'vm-2', 'e2e-job/stop')).toBe('403 locked')
    await open(page, vm2)
    await button(page, 'Stop').click()
    await button(page, 'Yes, stop').click()
    await expect(page.locator('.why h2')).toHaveText('e2e-job was stopped by an admin')
    expect(running(2, 'e2e-job')).toMatch(/^false/)

    await page.reload() // access stays open, but no script on the page can read the key to it
    await expect(page.locator('.loans')).toContainText('vm-2 is open')
    expect(await page.evaluate(() => document.cookie)).toBe('')
    await button(page, 'Start').click()
    await expect(page.locator('.state', { hasText: 'Running' })).toBeVisible()
    const before = running(2, 'e2e-job')
    expect(before).toMatch(/^true/)
    await button(page, 'Restart').click()
    await button(page, 'Yes, restart').click()
    await expect(page.locator('.working')).toHaveCount(0)
    expect(running(2, 'e2e-job')).toMatch(/^true/)
    expect(running(2, 'e2e-job')).not.toBe(before)
    await healthy(page)

    // Locked in one tab means locked in all of them.
    const other = await context.newPage()
    await other.goto('/vms/vm-2/containers/e2e-job')
    await button(other, 'Stop').click()
    await button(page, 'Lock now').first().click()
    await expect(page.locator('.loans')).toHaveCount(0)
    await button(other, 'Yes, stop').click()
    await expect(other.locator('.actions .error')).toContainText('Access to vm-2 has ended')
    await expect(other.locator('.loans')).toHaveCount(0)
    expect(running(2, 'e2e-job')).toMatch(/^true/)
    expect(messages().filter((m) => m.text.includes('e2e-job')), 'an action by the admin is no news').toHaveLength(0)
  })

  test('protected containers stay protected when the page is bypassed', async ({ page }) => {
    start(2, 'e2e-kept', 'while :; do sleep 1; done', '--label', 'myvm.protect=true', '--stop-timeout', '1')
    await page.goto('/vms/vm-2/containers/e2e-kept')
    await open(page, vm2)
    await expect(button(page, 'Stop')).toBeDisabled()
    expect(await act(page, 'vm-2', 'e2e-kept/stop')).toBe('403 protected')
    expect(await act(page, 'vm-2', 'e2e-kept/restart')).toBe('204')
    for (const name of ['myvm-agent', 'myvm-docker-proxy']) for (const what of ['stop', 'restart']) expect(await act(page, 'vm-2', `${name}/${what}`), `${what} ${name}`).toBe('403 protected')
    expect(await act(page, 'vm-2', 'e2e-kept/kill')).toBe('404 missing')
    expect(await act(page, 'vm-1', 'myvm-agent/start'), 'access to another VM').toBe('403 locked')
  })

  test('access stays locked for someone who locks it and leaves at once', async ({ page, context }) => {
    await page.goto('/vms/vm-2')
    await open(page, vm2)
    await expect(page.locator('.loans')).toContainText('vm-2 is open')
    // Far away from the hub, so that the page is gone before the answer arrives.
    const network = await context.newCDPSession(page)
    await network.send('Network.emulateNetworkConditions', { offline: false, latency: 500, downloadThroughput: -1, uploadThroughput: -1 })
    await button(page, 'Lock now').first().click()
    await page.goto('about:blank')
    await network.detach()
    await expect.poll(async () => (await context.cookies()).filter((c) => c.name.includes('myvm-open')).length, { timeout: 5000 }).toBe(0)
    await page.goto('/vms/vm-2')
    await expect(button(page, 'Open access').first()).toBeVisible()
    await expect(page.locator('.loans')).toHaveCount(0)
  })

  test('a new QR code on the VM ends open access and the old codes', async ({ page }) => {
    await page.goto('/vms/vm-1') // the hub's own VM never shows a QR code on the page
    await button(page, 'Open access').click()
    await expect(page.locator('dialog .cmd')).toContainText('agent new-qr')
    const first = await newQr(1)
    await expect(page.locator('#unlock-code')).toBeFocused() // the open dialog notices it
    await page.keyboard.press('Escape')
    await open(page, first)
    await expect(page.locator('.access.open')).toBeVisible()
    const second = await newQr(1)
    expect(await act(page, 'vm-1', 'e2e-site/stop')).toBe('403 locked')
    await page.reload()
    await button(page, 'Lock now').first().click()
    await button(page, 'Open access').click()
    await page.fill('#unlock-code', await code(first))
    await page.keyboard.press('Enter')
    await expect(page.locator('dialog .error')).toContainText('4 tries left')
    await page.fill('#unlock-code', await code(second))
    await page.keyboard.press('Enter')
    await expect(page.locator('.access.open')).toBeVisible()
  })

  test('the page says when MyVM is away, and recovers by itself', async ({ page, context }) => {
    await page.goto('/')
    await expect(page.locator('.vms')).toBeVisible()
    docker(1, 'stop', 'myvm-backend')
    await expect(page.locator('.lost')).toBeVisible()
    const later = await context.newPage()
    await later.goto('/containers')
    await expect(later.locator('main h1')).toContainText('MyVM')
    docker(1, 'start', 'myvm-backend')
    await expect(page.locator('.lost')).toHaveCount(0)
    await expect(later.locator('.list')).toBeVisible()
  })

  test('failed logins block the network but not a trusted device', async ({ page, browser }) => {
    const stranger = await (await browser.newContext({ storageState: undefined })).newPage()
    await stranger.goto('/login')
    await stranger.fill('#l-user', 'x')
    for (let i = 0; i < 5; i++) {
      await stranger.fill('#l-pass', `no ${i}`)
      await stranger.click('form .btn')
      if (i < 4) await expect(stranger.locator('.error')).toContainText(String(4 - i))
    }
    await expect(stranger.locator('[role=alert] h2')).toBeVisible()
    await page.goto('/')
    await expect(page.locator('.vms')).toBeVisible()
    docker(1, 'exec', 'myvm-backend', '/lab/myvm', 'unban', 'all')
    await stranger.reload()
    await expect(stranger.locator('#l-user')).toBeVisible()
    await stranger.context().close()
  })

  for (const [look, width] of [['light', 1440], ['dark', 390]] as const) {
    test(`pages with real data are accessible and fit, ${look}, ${width} px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 })
      await page.emulateMedia({ reducedMotion: 'reduce' })
      await page.addInitScript((l) => localStorage.setItem('myvm.look', l), look)
      for (const path of ['/', '/vms/vm-1', '/vms/vm-2', '/containers', '/vms/vm-1/containers/e2e-site', '/alerts', '/audit', '/settings', '/vms/new']) {
        await test.step(path, async () => {
          await page.goto(path)
          await expect(page.locator('main h1')).toBeVisible()
          await healthy(page)
        })
      }
    })
  }

  test('a container that kept restarting all the time sent one message', () => {
    expect(Number(docker(2, 'inspect', '-f', '{{.RestartCount}}', 'e2e-loop'))).toBeGreaterThan(5)
    expect(lines('e2e-loop on')).toEqual(['e2e-loop on vm-2 stopped with an error (exit code 2). Docker started it again.'])
  })

  test('a VM that disconnects is reported once, and again when it is back', async ({ page }) => {
    test.setTimeout(200_000)
    const about = () => lines('vm-2 is ')
    await page.goto('/alerts')
    docker(2, 'stop', 'myvm-agent')
    const open = page.locator('.hot li', { hasText: 'vm-2 disconnected' })
    await expect.poll(about, { timeout: 140_000, intervals: [2_000] }).toEqual(['vm-2 is disconnected. MyVM no longer receives data from it.'])
    await expect(open).toContainText('Sent to Telegram, Webhook')
    docker(2, 'start', 'myvm-agent')
    await expect.poll(about, { timeout: 30_000, intervals: [1_000] }).toHaveLength(2)
    expect(about()[1]).toMatch(/^vm-2 is connected again after /)
    await expect(open).toHaveCount(0)
    expect(seen().filter((r) => r.host === 'hooks.example.com' && r.body.includes('vm-2 is disconnected')), 'the webhook hears it too').toHaveLength(1)
  })

  test('everything important is in the audit log, and logging out ends the session', async ({ page }) => {
    await page.goto('/audit')
    for (const what of ['Failed login from', 'Logged in', 'Added this VM', 'Showed the QR code for this VM', 'Opened Control', 'Wrong authenticator code', 'Locked access', 'Stopped e2e-job', 'Started e2e-job', 'Restarted e2e-job', 'Tried to stop e2e-kept', 'Changed the alert settings', 'Changed the heartbeat address']) await expect(page.locator('table')).toContainText(what)
    // The first call came with saving the address, the next ones once a minute.
    expect(seen().filter((r) => r.path === '/secret-ping').length, 'heartbeats').toBeGreaterThan(1)
    await page.goto('/settings')
    await button(page, 'Log out').last().click()
    await page.waitForURL('**/login')
    await page.goto('/')
    await page.waitForURL('**/login')
  })
})
