// What a person does in the first hour, in order. test.sh starts the containers:
// e2e-good is healthy, e2e-sick is unhealthy until it is restarted.
import { expect, type Page, test } from '@playwright/test';

test.describe.configure({ mode: 'serial' });

const problems: string[] = [];
test.beforeEach(({ page }) => {
  page.on('pageerror', (e) => problems.push(e.message));
});
test.afterEach(() => expect(problems).toEqual([]));

const toast = (page: Page, text: string | RegExp) => expect(page.locator('.toast')).toContainText(text);

test('an app without a check offers one, already filled in', async ({ page }) => {
  await page.goto('/apps/local/e2e-good');
  await page.getByRole('button', { name: 'Setup' }).click();
  await page.locator('.setup').getByRole('link', { name: 'Add check' }).click();
  await expect(page.getByRole('heading', { name: 'Add check' })).toBeVisible();
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('e2e-good');
});

test('a check finds containers, and fixes the one that is sick', async ({ page }) => {
  test.setTimeout(150_000);
  await page.goto('/settings/checks/new');
  await page.getByRole('link', { name: /^Website or API/ }).click();
  await page.getByLabel('Name', { exact: true }).fill('Everything');
  await page.getByRole('link', { name: 'Change type' }).click();
  await page.getByRole('link', { name: /^Container/ }).click();
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('Everything'); // changing the type keeps it
  await page.getByLabel('Container names').fill('e2e-');
  await page.getByRole('button', { name: 'Run test' }).click();
  await expect(page.getByRole('main').getByText('e2e-sick')).toBeVisible();
  await page.getByLabel('Check interval').fill('5 seconds');
  await page.getByLabel('Delay between attempts').fill('5 seconds');
  await page.getByRole('button', { name: 'Add check' }).click();
  await expect(page).toHaveURL(/\/settings\/checks$/);
  await expect(page.getByText('2 apps')).toBeVisible({ timeout: 30_000 });
  await page.goto('/settings/checks');
  await page.getByRole('link', { name: 'Edit' }).click();
  await expect(page.getByLabel('Check interval')).toHaveValue('5 seconds');
  await expect(page.getByLabel('Delay between attempts')).toHaveValue('5 seconds');
  await page.goto('/apps/local/e2e-sick');
  await expect(page.getByText(/Restarted, recovered on the first attempt/)).toBeVisible({ timeout: 120_000 });
});

test('every page comes back after a refresh', async ({ page }) => {
  for (const [path, heading] of [
    ['/settings/image-updates', 'Image updates'],
    ['/settings/hosts/local', 'Hosts'],
    ['/settings/registries/new', 'Add registry'],
    ['/apps/local/e2e-good', 'e2e-good'],
  ] as const) {
    await page.goto(path);
    await expect(page.getByRole('heading', { name: heading })).toBeVisible();
    await page.reload();
    await expect(page.getByRole('heading', { name: heading })).toBeVisible();
    expect(new URL(page.url()).pathname).toBe(path);
  }
});

test('one app is paused by itself, and a whole check with all its apps', async ({ page }) => {
  await page.goto('/apps/local/e2e-good');
  await page.getByRole('button', { name: 'Pause monitoring' }).click();
  await expect(page.getByText('e2e-good is paused', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Resume e2e-good' }).click();
  await expect(page.getByRole('button', { name: 'Pause monitoring' })).toBeVisible();
  await page.goto('/settings/checks');
  await page.getByRole('button', { name: 'Pause all 2' }).click();
  await expect(page.getByText('Paused, 2 apps')).toBeVisible();
  await page.goto('/apps/local/e2e-good');
  await expect(page.getByText('Paused with Everything').last()).toBeVisible();
  await page.getByRole('button', { name: 'Resume all 2' }).click();
  await expect(page.getByText('Healthy', { exact: true }).last()).toBeVisible();
});

test('changes wait for Save, and can be undone', async ({ page }) => {
  await page.goto('/settings/appearance');
  await page.getByRole('radio', { name: /Table/ }).click();
  await page.getByRole('button', { name: 'Discard' }).click();
  await expect(page.getByRole('radio', { name: /Cards/ })).toBeChecked();
  await page.getByRole('radio', { name: /Grid/ }).click();
  await page.getByRole('button', { name: 'Save changes' }).click();
  await toast(page, 'Saved');
  await page.goto('/');
  await expect(page.locator('.grid').first()).toBeVisible();
  // a closed group follows the choice as well
  await page.getByRole('button', { name: 'Close all groups' }).click();
  await expect(page.locator('.as-grid > .tile').first()).toBeVisible();
  await expect(page.locator('.group-head')).toHaveCount(0);
  await page.getByRole('button', { name: 'Open all groups' }).click();
});

test('the moving background can be turned off', async ({ page }) => {
  const picture = page.locator('.backdrop');
  await page.goto('/settings/appearance');
  await expect(picture).toBeVisible();
  for (const shown of [0, 1]) {
    await page.getByRole('switch', { name: /Animated background/ }).click();
    await page.getByRole('button', { name: 'Save changes' }).click();
    await expect(picture).toHaveCount(shown);
  }
});

test('a mistake is explained and nothing is saved', async ({ page }) => {
  await page.goto('/settings/image-updates');
  await page.getByLabel('Installation schedule', { exact: true }).selectOption('cron');
  await page.getByLabel('Cron schedule').fill('every tuesday');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText(/can't be read/)).toBeVisible();
  await page.reload();
  await expect(page.getByLabel('Installation schedule', { exact: true })).toHaveValue('day');
});

test('an agent, a registry, a window and a login are added, changed and removed', async ({ page }) => {
  const add = async (slug: string, button: string, name: string, fill: (p: Page) => Promise<void>) => {
    await page.goto(`/settings/${slug}`);
    await page.getByRole('link', { name: button }).click();
    await page.getByLabel('Name', { exact: true }).fill(name);
    await fill(page);
    await page.getByRole('button', { name: button }).click();
    await expect(page.locator('tbody tr', { hasText: name })).toBeVisible();
    await page.locator('tbody tr', { hasText: name }).getByRole('link', { name: 'Edit' }).click();
    await page.getByLabel('Name', { exact: true }).fill(`${name} 2`);
    await page.getByRole('button', { name: 'Save changes' }).click();
    await toast(page, 'Saved');
    await page.getByRole('button', { name: /^Delete (host|agent|registry|window|credentials|script)$/ }).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Delete' }).click();
    await toast(page, `${name} 2 deleted`);
    await expect(page.locator('tbody tr', { hasText: name })).toHaveCount(0);
  };
  await add('notifications', 'Add agent', 'Hook', async (p) => {
    await p.getByRole('radio', { name: /Webhook/ }).click();
    await p.getByLabel('Name', { exact: true }).fill('Hook');
    await p.getByLabel('URL').fill('http://127.0.0.1:1/');
    await p.getByRole('button', { name: 'Send test' }).click();
    await expect(p.locator('.note.bad')).toBeVisible();
  });
  await add('registries', 'Add registry', 'Harbor', async (p) => p.getByLabel('Address').fill('harbor.example.com'));
  await add('maintenance', 'Add window', 'Backup', async (p) => p.getByLabel('Monday').check());
  await add('logins', 'Add credentials', 'orders', async (p) => p.getByLabel('Username').fill('reader'));
});

test('the search narrows the list and says how to get back', async ({ page }) => {
  await page.goto('/');
  await expect(page.locator('.states')).toBeVisible();
  await page.keyboard.press('/');
  await page.keyboard.type('sick');
  await expect(page.getByText('Showing 1 of')).toBeVisible();
  await page.keyboard.press('Enter'); // puts the suggestions away
  await page.getByRole('button', { name: 'Clear all' }).click();
  await page.keyboard.press('/');
  await page.keyboard.type('nothing-like-it');
  await expect(page.getByText('No app matches')).toBeVisible();
  await page.getByRole('button', { name: 'Clear search and filters' }).click();
  await expect(page.getByRole('button', { name: /e2e-good/ }).first()).toBeVisible();
});

test('signing out closes everything', async ({ page, browser }) => {
  const other = await browser.newPage({ storageState: undefined });
  await other.goto('/settings/account');
  await expect(other.getByRole('button', { name: 'Sign in' })).toBeVisible();
  await other.getByLabel('Username').fill('tester');
  await other.getByLabel('Password').fill('a long password');
  await other.getByRole('button', { name: 'Sign in' }).click();
  await expect(other.getByRole('heading', { name: 'Account' })).toBeVisible();
  await other.locator('header').getByRole('button', { name: 'Sign out' }).click();
  await expect(other.getByRole('button', { name: 'Sign in' })).toBeVisible();
  await other.close();
  await page.goto('/');
  await expect(page.locator('.states')).toBeVisible(); // this browser is still in
});

test('someone who may only look finds nothing to press', async ({ page, browser }) => {
  await page.goto('/settings/people/new');
  await page.getByLabel('Username').fill('guest');
  await page.getByLabel('Password').fill('another long one');
  await page.getByRole('button', { name: 'Add user' }).click();
  await expect(page.getByRole('row', { name: /guest/ })).toContainText('Read only');

  const guest = await browser.newPage({ storageState: undefined });
  await guest.goto('/apps/local/e2e-good');
  await guest.getByLabel('Username').fill('guest');
  await guest.getByLabel('Password').fill('another long one');
  await guest.getByRole('button', { name: 'Sign in' }).click();
  await expect(guest.getByRole('heading', { name: 'e2e-good' })).toBeVisible();
  await expect(guest.getByRole('button', { name: 'Restart' })).toHaveCount(0);
  expect((await guest.request.post('/api/act', { data: { host: 'local', app: 'e2e-good', action: 'stop' } })).status()).toBe(403);
  await guest.getByRole('link', { name: 'Your account' }).click();
  await expect(guest.getByText('Signed in as guest')).toBeVisible();
  await expect(guest.getByRole('navigation')).toHaveCount(0);

  // turned off, out at once
  await page.getByRole('row', { name: /guest/ }).getByRole('button', { name: 'Disable' }).click();
  await expect(page.getByRole('row', { name: /guest/ })).toContainText('Disabled');
  expect((await guest.request.get('/api/apps')).status()).toBe(401);
  await guest.close();
});
