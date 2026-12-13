import { expect, expectAccessible, samplePdf, signInAs, test } from './support/fixtures';

test.describe('customer workspace', () => {
  test.beforeEach(async ({ page }) => {
    await signInAs(page, 'advocate');
  });

  test('desk, properties, documents, uploads, requests and settings are accessible', async ({ page }) => {
    for (const path of [
      '/desk',
      '/properties',
      '/documents',
      '/documents?updates=1',
      '/uploads',
      '/requests',
      '/requests/new',
      '/uploads/new',
      '/properties/new',
      '/settings/organisation',
      '/settings/account',
    ]) {
      const res = await page.goto(path);
      expect(res?.status(), path).toBe(200);
      await expect(page.locator('h1')).toBeVisible();
      await expect(page.locator('h1')).not.toHaveText(/does not include this|not found/i);
      await expectAccessible(page, path);
    }
  });

  test('staff pages are forbidden to customers', async ({ page }) => {
    for (const path of ['/review', '/ledger', '/organisations']) {
      await page.goto(path);
      await expect(page.getByRole('heading', { level: 1 })).toHaveText('Your role does not include this.');
    }
    await expectAccessible(page, 'forbidden');
  });

  test('add a property', async ({ page }) => {
    await page.goto('/properties/new');
    const name = `E2E house ${Date.now()}`;
    await page.getByLabel('A name you will recognise').fill(name);
    await page.getByRole('combobox', { name: /Ward|Mouza/ }).selectOption({ index: 1 });
    await page.getByRole('button', { name: 'Add property' }).click();
    await expect(page).toHaveURL(/\/properties\/[0-9a-f-]{36}/);
    await expect(page.getByRole('heading', { level: 1 })).toContainText(name);
    await expectAccessible(page, 'property page');
  });

  test('unlock a document and download it', async ({ page }) => {
    await page.goto('/documents');
    const locked = page.getByRole('link', { name: /Record of rights, khatian 4321/ }).first();
    await locked.click();
    await expect(page).toHaveURL(/\/documents\/[0-9a-f-]{36}/);
    await page.getByRole('button', { name: 'Unlock' }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    await expectAccessible(page, 'unlock dialog');
    await dialog.getByRole('button', { name: 'Unlock for my organisation' }).click();
    await expect(page.getByRole('link', { name: 'Download', exact: true })).toBeVisible();
    const [download] = await Promise.all([
      page.waitForEvent('download'),
      page.getByRole('link', { name: 'Download', exact: true }).click(),
    ]);
    expect(download.suggestedFilename()).toBeTruthy();
    await expectAccessible(page, 'document page');
  });

  test('command search finds a property', async ({ page }) => {
    await page.goto('/desk');
    await page.keyboard.press('ControlOrMeta+k');
    const box = page.getByRole('combobox');
    await box.fill('Kalpanagar');
    await expect(page.getByRole('option').first()).toBeVisible();
    await expectAccessible(page, 'command palette');
  });

  test('upload files for review', async ({ page }) => {
    await page.goto('/uploads/new');
    await page.getByLabel('Which property are these documents about?').selectOption({ index: 1 });
    await page.getByRole('button', { name: 'Continue to files' }).click();
    await expect(page).toHaveURL(/\/uploads\/[0-9a-f-]{36}/);
    await page
      .getByLabel('Add files')
      .setInputFiles({ name: 'deed.pdf', mimeType: 'application/pdf', buffer: samplePdf('upload') });
    await expect(page.getByText('Uploaded', { exact: true })).toBeVisible({ timeout: 30_000 });
    await expectAccessible(page, 'upload page');
  });
});
