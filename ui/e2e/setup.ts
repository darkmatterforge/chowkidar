// The first visit: making the account.
import { expect, test } from '@playwright/test';

test('the first visit makes the account', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Set up Chowkidar' })).toBeVisible();
  await page.getByLabel('Username').fill('tester');
  await page.getByLabel('Password', { exact: true }).fill('a long password');
  await page.getByLabel('Confirm password').fill('another one entirely');
  await page.getByRole('button', { name: 'Create account' }).click();
  await expect(page.getByRole('alert')).toContainText('don’t match');
  await page.getByLabel('Confirm password').fill('a long password');
  await page.getByRole('button', { name: 'Create account' }).click();
  await expect(page.getByText('No checks yet')).toBeVisible();
  await page.context().storageState({ path: 'e2e/.state.json' });
});
