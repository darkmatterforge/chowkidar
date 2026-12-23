// The first visit: making the account.
import { expect, test } from '@playwright/test';

test('the first visit makes the account', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Set up Chowkidar' })).toBeVisible();
  await page.getByLabel('Username').fill('tester');
  await page.getByLabel('Password', { exact: true }).fill('a long password');
  await page.getByLabel('Password again').fill('another one entirely');
  await page.getByRole('button', { name: 'Make the account' }).click();
  await expect(page.getByRole('alert')).toContainText('aren’t the same');
  await page.getByLabel('Password again').fill('a long password');
  await page.getByRole('button', { name: 'Make the account' }).click();
  await expect(page.getByText('Nothing is being checked yet')).toBeVisible();
  await page.context().storageState({ path: 'e2e/.state.json' });
});
