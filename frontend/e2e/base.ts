import { test as base, expect, type Page } from '@playwright/test'

/** Every test also fails when the page writes an error or a warning to the console. */
export const test = base.extend<{ allowed: RegExp[]; quiet: void }>({
  allowed: [[], { option: true }],
  quiet: [async ({ page, allowed }, use) => {
    const said: string[] = []
    page.on('console', (m) => {
      if (['error', 'warning'].includes(m.type()) && !allowed.some((a) => a.test(m.text()))) said.push(m.text())
    })
    page.on('pageerror', (e) => said.push(e.message))
    await use()
    expect(said, 'messages in the console').toEqual([])
  }, { auto: true }],
})

export { expect }

export const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })

/** Chrome from this computer, or the one that CI installs. */
export const browser = { browserName: 'chromium', channel: process.env.CI ? undefined : 'chrome' } as const

/** Checks a page for accessibility, and that nothing sticks out to the side. */
export async function healthy(page: Page) {
  const { default: Axe } = await import('@axe-core/playwright')
  const { violations } = await new Axe({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa', 'best-practice']).analyze()
  expect(violations.flatMap((v) => v.nodes.map((n) => `${v.id}: ${n.target.join(' ')}`))).toEqual([])
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), 'pixels too wide').toBeLessThanOrEqual(0)
}
