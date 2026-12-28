import type { Page } from '@playwright/test'
import { button, expect, healthy, test } from '../base'

/** Opens access to the VM on the page. Any code works except 000000. */
async function open(page: Page, terminal = false) {
  await page.click('.access .btn')
  if (terminal) {
    await page.check('dialog input[value=terminal]')
    await page.click('dialog .plain') // the sample private key
  }
  await page.fill('#unlock-code', '123456')
  await page.click('dialog .btn.brass')
  await expect(page.locator('.access.open')).toBeVisible()
}
const container = (page: Page, name: string) => page.click(`.list a:text-is("${name}")`)

test('locking gives the key back', async ({ page }) => {
  await page.goto('/vms/vm-1')
  await open(page)
  await expect(page.locator('.loans li')).not.toHaveCount(0)
  await expect(page.locator('.access')).toContainText('until')
  await button(page, 'Lock now').first().click()
  await expect(page.locator('.loans li')).toHaveCount(0)
})

test('access ends after 30 minutes', async ({ page }) => {
  await page.clock.install()
  await page.goto('/vms/vm-1')
  await page.click('.access .btn')
  await page.fill('#unlock-code', '123456')
  await page.click('dialog .btn.brass')
  await page.clock.runFor(1000)
  await expect(page.locator('.access.open')).toHaveCount(1)
  await page.clock.fastForward('29:00')
  await page.clock.runFor(2000)
  await expect(page.locator('.access.open')).toHaveCount(1)
  await page.clock.fastForward('01:05')
  await page.clock.runFor(2000)
  await expect(page.locator('.access.open')).toHaveCount(0)
})

test('five wrong codes block the VM', async ({ page }) => {
  await page.goto('/vms/vm-1')
  await page.click('.access .btn')
  for (let left = 4; left >= 0; left--) {
    await page.fill('#unlock-code', '000000')
    await page.click('dialog .btn.brass')
    if (left) await expect(page.locator('dialog .error')).toContainText(String(left))
  }
  await expect(page.locator('#unlock-code')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(page.locator('.access.open')).toHaveCount(0)
})

test('the terminal needs a private key', async ({ page }) => {
  await page.goto('/vms/vm-1')
  await page.click('.access .btn')
  await page.check('dialog input[value=terminal]')
  await page.fill('#unlock-code', '123456')
  await page.click('dialog .btn.brass')
  await expect(page.locator('dialog .error')).toHaveCount(1)
  await expect(page.locator('dialog[open]')).toHaveCount(1)
})

test('the terminal closes with exit', async ({ page }) => {
  await page.goto('/vms/vm-1')
  await open(page, true)
  await page.click('.access a.btn')
  await page.waitForURL('**/terminal')
  await page.fill('.term input', 'df -h')
  await page.keyboard.press('Enter')
  await expect(page.locator('.screen')).toContainText('/dev/sda1')
  await page.keyboard.press('ArrowUp')
  await expect(page.locator('.term input')).toHaveValue('df -h')
  await page.fill('.term input', 'exit')
  await page.keyboard.press('Enter')
  await expect(page.locator('.shut')).toBeVisible()
})

test('a VM never opens more than it allows', async ({ page }) => {
  await page.goto('/vms/vm-2')
  await page.click('.access .btn')
  await expect(page.locator('dialog input[value=terminal]')).toBeDisabled()
})

test('a VM that allows Monitor only cannot be opened at all', async ({ page }) => {
  await page.goto('/vms/new')
  await page.fill('#a-name', 'vm-m')
  await page.check('input[value=monitor]')
  await page.click('.box .btn')
  await page.click('.box .btn:not(.line)')
  await page.waitForURL('**/vms/vm-m')
  await expect(page.getByText('This VM allows Monitor only')).toBeVisible()
  await expect(page.locator('.access button')).toHaveCount(0)
  await container(page, 'myvm-agent')
  await expect(page.getByText('only be restarted on the VM itself')).toBeVisible()
  await expect(page.locator('.actions button')).toHaveCount(0)
  // The buttons are gone, and the code behind them refuses too.
  const refused = await page.evaluate(async () => {
    const pinia = (document.querySelector('#app') as any).__vue_app__.config.globalProperties.$pinia
    const fleet = pinia._s.get('fleet')
    const access = pinia._s.get('access')
    const vm = fleet.vmById('vm-m')
    access.ask(vm, 'control')
    return [access.asking, (await access.open(vm, 'control', '123456'))?.why, (await access.open(fleet.vmById('vm-2'), 'terminal', '123456'))?.why, access.loans.length]
  })
  expect(refused).toEqual([null, 'mode', 'mode', 0])
})

test('access opens with the keyboard only', async ({ page }) => {
  await page.goto('/vms/vm-1')
  await page.locator('.access button.btn').first().focus()
  await page.keyboard.press('Enter')
  await expect(page.locator('#unlock-code')).toBeFocused()
  await page.keyboard.type('123456')
  await page.keyboard.press('Enter')
  await expect(page.locator('.access.open')).toHaveCount(1)
})

test('restarting a broken container clears the problem', async ({ page }) => {
  await page.goto('/')
  await page.click('.incident .btn.line')
  await page.fill('#unlock-code', '123456')
  await page.click('dialog .btn.brass')
  await page.click('.incident .actions .btn')
  await expect(page.locator('.incident')).toHaveCount(0)
  await expect(page.locator('h1')).toContainText('1 problem')
})

test('protected containers cannot be stopped', async ({ page }) => {
  await page.goto('/vms/vm-1')
  await open(page)
  for (const name of ['cloudflared', 'myvm-db', 'nextcloud-db']) {
    await container(page, name)
    await expect(button(page, 'Stop')).toBeDisabled()
    await expect(page.getByRole('button', { name: 'Restart' })).toBeEnabled()
    await page.click('.up')
  }
  await container(page, 'myvm-agent')
  await expect(page.locator('.now')).toBeVisible()
  await expect(page.locator('.actions button')).toHaveCount(0)
})

test('stopping asks first', async ({ page }) => {
  await page.goto('/vms/vm-1')
  await open(page)
  await container(page, 'n8n')
  await button(page, 'Stop').click()
  await button(page, 'Cancel').click()
  await expect(button(page, 'Restart')).toBeFocused() // the keyboard does not start over at the top
  await button(page, 'Stop').click()
  await page.click('.confirm .btn.danger')
  await expect(page.locator('.working')).toHaveText('Stopping n8n…')
  await expect(page.locator('.why h2')).toHaveText('n8n was stopped by an admin')
  await expect(button(page, 'Start')).toBeVisible()
})

test('a VM without a code explains how to make one', async ({ page }) => {
  await page.goto('/vms/new')
  await page.fill('#a-name', 'vm-9')
  await page.check('input[value=control]')
  await page.click('.box .btn')
  await button(page, 'Simulate the connection').click()
  await expect(page.locator('.qr')).toBeVisible()
  await page.locator('a[href="/vms/vm-9"]').first().click() // left before scanning
  await page.click('.access .btn')
  await expect(page.locator('dialog .cmd')).toContainText('docker exec -it myvm-agent agent new-qr')
  await expect(page.locator('#unlock-code')).toHaveCount(0)
  await healthy(page)
})

test('a container stopped on purpose is not a problem', async ({ page }) => {
  await page.goto('/vms/vm-2?state=healthy')
  await open(page)
  await container(page, 'umami')
  await button(page, 'Stop').click()
  await page.click('.confirm .btn.danger')
  await expect(button(page, 'Start')).toBeVisible()
  await page.click('.logo')
  await expect(page.locator('h1')).toHaveText('No problems, 1 container is not running')
  await expect(page.locator('.vms .bad, .incident')).toHaveCount(0)
  await expect(page.locator('main')).not.toContainText('running normally')
})
