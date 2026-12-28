import { button, expect, test } from '../base'
import { code, docker, setup, shell } from '../hub/lab'

const password = 'only used in this test'

// The content security policy of the web server is part of this test: the page may not
// write a single error to the console.
test('from an empty VM to a container that is stopped from the page', async ({ page }) => {
  const secret = await setup('owner', password, 'myvm')
  await test.step('log in', async () => {
    await page.goto('/')
    await page.fill('#l-user', 'owner')
    await page.fill('#l-pass', password)
    await page.click('form .btn')
    await page.fill('#l-code', await code(secret))
    await page.click('form .btn')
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
    await expect.poll(() => shell(2, 'docker logs myvm-agent 2>&1'), { timeout: 60_000 }).toContain('connected to the hub"')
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
