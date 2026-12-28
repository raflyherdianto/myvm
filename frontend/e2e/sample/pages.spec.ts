import { button, expect, healthy, test } from '../base'

test.describe('logged out', () => {
  test.beforeEach(({ page }) => page.addInitScript(() => {
    if (sessionStorage.getItem('e2e')) return
    sessionStorage.setItem('e2e', '1')
    sessionStorage.setItem('myvm.out', '1')
  }))

  test('login asks for the password and then the code', async ({ page }) => {
    await page.goto('/alerts')
    await page.waitForURL('**/login')
    await page.click('.btn')
    await expect(page.locator('.error')).toHaveCount(1)
    await page.fill('#l-user', 'admin')
    await page.fill('#l-pass', 'x')
    await page.click('.btn')
    await page.fill('#l-code', '123456')
    await page.keyboard.press('Enter')
    await page.waitForURL(/:\d+\/$/)
  })

  test('five failed logins block', async ({ page }) => {
    await page.goto('/login')
    await page.fill('#l-user', 'admin')
    await page.fill('#l-pass', 'wrong')
    for (let left = 4; left >= 0; left--) {
      await page.click('form .btn')
      if (left) await expect(page.locator('.error')).toContainText(String(left))
    }
    await expect(page.locator('[role=alert] h2')).toBeVisible()
  })
})

test('a VM can be added', async ({ page }) => {
  await page.goto('/vms/new')
  await page.fill('#a-name', 'Bad Name')
  await page.click('.box .btn')
  await expect(page.locator('.box .error')).toHaveCount(1)
  await page.fill('#a-name', 'vm-9')
  await page.check('input[value=control]')
  await page.click('.box .btn')
  await page.click('.box .btn:not(.line)')
  await page.locator('summary', { hasText: 'Type a key instead' }).click()
  await expect(page.locator('.scan .cmd')).toContainText('SAMPLEONLY')
  await page.fill('#a-code', '000000')
  await page.keyboard.press('Enter')
  await expect(page.locator('.scan .error')).toBeVisible()
  await page.fill('#a-code', '123456')
  await page.keyboard.press('Enter')
  await page.waitForURL('**/vms/vm-9')
  await page.click('.access .btn')
  await expect(page.locator('#unlock-code')).toBeVisible() // the code exists now
})

test('a command can still be copied by hand when the browser refuses', async ({ page }) => {
  await page.addInitScript(() => {
    navigator.clipboard.writeText = () => Promise.reject(new DOMException('Write permission denied.', 'NotAllowedError'))
  })
  await page.goto('/vms/new')
  await page.click('.box .btn')
  await button(page, 'Copy').click()
  const command = await page.locator('.cmd pre').innerText()
  expect(await page.evaluate(() => getSelection()!.toString())).toBe(command)
  await expect(button(page, 'Copy')).toBeVisible() // it does not claim that it was copied

  // The answer may also come when the command is no longer on the page.
  await page.evaluate(() => {
    navigator.clipboard.writeText = () => new Promise((_, no) => {
      addEventListener('refuse', () => no(new DOMException('Write permission denied.', 'NotAllowedError')))
    })
  })
  await button(page, 'Copy').click()
  await button(page, 'Back').click()
  await expect(page.locator('.cmd')).toHaveCount(0)
  await page.evaluate(() => new Promise((done) => { dispatchEvent(new Event('refuse')); setTimeout(done, 100) }))
})

test('search finds containers', async ({ page }) => {
  await page.goto('/')
  await page.fill('.find input', 'invoice')
  await page.keyboard.press('Enter')
  await page.waitForURL('**/containers?q=invoice')
  await expect(page.locator('.list tbody tr')).toHaveCount(1)
  await page.fill('#f-q', 'zzz')
  await expect(page.locator('.none')).toBeVisible()
})

test('charts show a value, other ranges and a table', async ({ page }) => {
  await page.goto('/vms/vm-2')
  for (const range of ['24 hours', '7 days', '90 days']) {
    await button(page, range).click()
    await expect(button(page, range)).toHaveAttribute('aria-pressed', 'true')
  }
  await page.locator('.plot').first().hover()
  await expect(page.locator('.tip')).toHaveCount(1)
  await button(page, 'Show as table').click()
  await expect(page.locator('figure table')).toHaveCount(2)
})

test('language and appearance are kept on every page', async ({ page }) => {
  await page.goto('/settings')
  const first = page.locator('.sets section').first()
  await first.getByRole('button', { name: 'Bahasa Indonesia' }).click()
  await button(page, 'Gelap').click()
  for (const [path, title] of [['/settings', 'Pengaturan'], ['/alerts', 'Peringatan'], ['/audit', 'Riwayat audit']]) {
    await page.goto(path)
    await expect(page.locator('h1')).toHaveText(title)
    await expect(page.locator('html')).toHaveAttribute('data-look', 'dark')
    await expect(page.locator('html')).toHaveAttribute('lang', 'id')
  }
})

test('alert settings are tried, checked and saved', async ({ page }) => {
  await page.goto('/settings')
  const form = page.locator('#alerts')
  await button(page, 'Find chat').click()
  await button(page, 'Server alerts').click()
  await expect(page.getByLabel('Chat ID')).toHaveValue('-100200301')
  await form.getByLabel('Webhook', { exact: true }).check()
  await button(page, 'Send a test').click()
  await expect(form.locator('.sent li')).toHaveText([/^Telegram: /, /^Webhook: /])
  await form.locator('button[type=submit]').click()
  await expect(page.getByLabel('Webhook URL')).toHaveAttribute('aria-invalid', 'true')
  await page.getByLabel('Webhook URL').fill('https://hooks.example.com/secret')
  await form.locator('button[type=submit]').click()
  await expect(form.getByText('Saved for hooks.example.com')).toBeVisible()
  await expect(page.getByLabel('Webhook URL')).toHaveValue('')
})

test('the heartbeat can be set up and turned off', async ({ page }) => {
  await page.goto('/settings')
  const field = page.getByLabel('Heartbeat address')
  const save = page.locator('form', { has: field }).locator('button[type=submit]')
  await field.fill('http://example.com/x')
  await save.click()
  await expect(page.locator('#s-beat-error')).toBeVisible()
  await field.fill('https://hc.example.com/x')
  await save.click()
  await expect(page.getByText('Called every minute at hc.example.com')).toBeVisible()
  await button(page, 'Turn off').click()
  await expect(page.getByText('You will not be told if vm-1 goes down')).toBeVisible()
})

test('the guide leads from a limit to the command that changes it', async ({ page }) => {
  await page.goto('/vms/vm-2/terminal')
  await page.getByRole('link', { name: 'How to allow it' }).click()
  const task = page.locator('#mode')
  await expect(task).toHaveAttribute('open', '')
  await expect(task.locator('.cmd p')).toHaveText('Run this on vm-2')
  await expect(task.locator('pre')).toContainText('MYVM_MODE=terminal/')
  await button(page, 'Control').click()
  await expect(task).toContainText('vm-2 allows Control.')
  await expect(task.locator('pre')).toHaveCount(0)
  await button(page, 'Monitor').click()
  await expect(task.locator('pre')).toContainText('MYVM_MODE=monitor/')

  // Another VM has other commands. The one that hosts MyVM cannot be taken out.
  await expect(page.locator('#remove')).toBeVisible()
  await button(page, 'vm-1').click()
  await expect(page.locator('#remove')).toHaveCount(0)
  await expect(task).toContainText('vm-1 allows Terminal.')
  await healthy(page)
})

test('commands start with sudo for someone who needs it, on every page', async ({ page }) => {
  await page.goto('/guide?vm=vm-2&mode=terminal#mode')
  await page.getByLabel('Add sudo to all commands').check()
  await expect(page.locator('#mode pre')).toHaveText(/^d=\$\(sudo docker inspect .* myvm-agent\) && cd "\$d" &&\nsudo sed -i .* &&\nsudo docker compose up -d$/)
  await page.goto('/vms/new')
  await page.click('.box .btn')
  await expect(page.locator('.cmd pre')).toHaveText(/^mkdir [^]*\nEND\nsudo docker compose up -d$/)
  await page.getByText('How to run this command').click()
  await page.getByLabel('Add sudo to all commands').uncheck()
  await expect(page.locator('.cmd pre')).toHaveText(/\nEND\ndocker compose up -d$/)
})

test('settings point to the guide for what the page cannot change', async ({ page }) => {
  await page.goto('/settings')
  await page.getByRole('link', { name: 'Change the password' }).click()
  await expect(page.locator('#password')).toHaveAttribute('open', '')
  await expect(page.locator('#password pre')).toHaveText('docker exec -it myvm-backend myvm reset-password')
  await expect(page.locator('#password')).toBeInViewport()
})

test('MyVM can be installed on the home screen', async ({ page }) => {
  await page.goto('/')
  const chrome = await page.context().newCDPSession(page)
  const { errors, data } = await chrome.send('Page.getAppManifest')
  expect(errors).toEqual([])
  const { installabilityErrors } = await chrome.send('Page.getInstallabilityErrors')
  // The tests run in a private window, where Chrome never installs anything.
  expect(installabilityErrors.map((e) => e.errorId).filter((id) => id !== 'in-incognito')).toEqual([])
  for (const { src, sizes } of [...JSON.parse(data!).icons, { src: '/apple-touch-icon.png', sizes: '180x180' }]) {
    const size = await page.evaluate(async (url) => {
      const { width, height } = await createImageBitmap(await (await fetch(url)).blob())
      return `${width}x${height}`
    }, src)
    expect(size, src).toBe(sizes)
  }
})

const pages = [
  '/', '/?state=empty', '/?state=single', '/vms/vm-2', '/vms/staging', '/containers', '/vms/vm-2/containers/toko-api', '/vms/vm-1/containers/cloudflared',
  '/vms/vm-1/terminal', '/alerts', '/audit', '/guide', '/guide?vm=vm-2&mode=terminal#mode', '/guide#backup', '/settings', '/more', '/vms/new',
]
for (const width of [1440, 390]) {
  for (const look of ['light', 'dark']) {
    test(`every page is accessible and fits, ${look}, ${width} px`, async ({ page }) => {
      test.setTimeout(60_000)
      await page.setViewportSize({ width, height: 900 })
      await page.emulateMedia({ reducedMotion: 'reduce' })
      await page.addInitScript((l) => localStorage.setItem('myvm.look', l), look)
      for (const path of pages) {
        await test.step(path, async () => {
          await page.goto(path)
          await expect(page.locator('main h1')).toBeVisible()
          await expect(page.locator('html')).toHaveAttribute('data-look', look)
          await healthy(page)
        })
      }
      await test.step('dialog', async () => {
        await page.goto('/vms/vm-1')
        await page.click('.access .btn')
        await expect(page.locator('dialog[open]')).toBeVisible()
        await healthy(page)
      })
      await test.step('scan', async () => {
        await page.goto('/vms/new')
        await page.check('input[value=control]')
        await page.click('.box .btn')
        await button(page, 'Simulate the connection').click()
        await expect(page.locator('.qr')).toBeVisible()
        await page.locator('summary').click()
        await healthy(page)
      })
      await test.step('login', async () => {
        await page.evaluate(() => sessionStorage.setItem('myvm.out', '1'))
        await page.goto('/login')
        await expect(page.locator('main h1')).toBeVisible()
        await healthy(page)
      })
    })
  }
}
