// The same pages on a phone: things slide over, and nothing is wider than the screen.
import { expect, test } from '@playwright/test';

test('an app slides over the list and goes back to where it was', async ({ page }) => {
  await page.goto('/');
  await page
    .getByRole('region', { name: 'Apps' })
    .getByRole('button', { name: /e2e-good/ })
    .first()
    .click();
  await expect(page).toHaveURL(/\/apps\/local\/e2e-good$/);
  await page.getByRole('button', { name: 'Dashboard' }).click();
  await expect(page).toHaveURL(/\/$/);
  await page.getByRole('button', { name: 'Filters' }).click();
  await expect(page.getByRole('button', { name: /^Show \d+ app/ })).toBeVisible();
  await page.getByRole('button', { name: 'Close filters' }).click();
  await expect(page.getByRole('button', { name: /^Show \d+ app/ })).toHaveCount(0);
});

test('no page is wider than the screen', async ({ page }) => {
  for (const path of [
    '/',
    '/activity',
    '/apps/local/e2e-good',
    '/settings',
    '/settings/checks',
    '/settings/checks/new',
    '/settings/checks/new/container',
    '/settings/groups',
    '/settings/notifications',
    '/settings/notifications/new',
    '/settings/image-updates',
    '/settings/maintenance/new',
    '/settings/advanced',
  ]) {
    await page.goto(path);
    await page.waitForTimeout(300);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), path).toBeLessThanOrEqual(0);
  }
});
