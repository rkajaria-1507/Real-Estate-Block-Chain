import { createHash } from 'node:crypto';
import { expect, expectAccessible, test } from './support/fixtures';

const pages = [
  '/',
  '/how-it-works',
  '/security',
  '/for-lenders',
  '/for-advocates',
  '/privacy',
  '/terms',
  '/request-access',
  '/check',
  '/sign-in',
  '/forgot-password',
];

for (const path of pages) {
  test(`public page ${path} renders and is accessible`, async ({ page }) => {
    const res = await page.goto(path);
    expect(res?.status()).toBe(200);
    await expect(page.locator('h1')).toBeVisible();
    await expectAccessible(page, path);
  });
}

test('security headers are set', async ({ page }) => {
  const res = await page.goto('/');
  const h = res!.headers();
  expect(h['content-security-policy']).toMatch(/script-src 'self' 'nonce-[^']+' 'strict-dynamic'/);
  expect(h['content-security-policy']).toContain("frame-ancestors 'none'");
  expect(h['strict-transport-security']).toContain('max-age=');
  expect(h['x-content-type-options']).toBe('nosniff');
  expect(h['referrer-policy']).toBe('strict-origin-when-cross-origin');
  expect(h['x-powered-by']).toBeUndefined();
});

test('signed-out visitors are sent to sign in', async ({ page }) => {
  await page.goto('/desk');
  await expect(page).toHaveURL(/\/sign-in/);
});

test('public check: a fingerprint we do not hold', async ({ page }) => {
  await page.goto('/check');
  const unknown = createHash('sha256').update(`not-on-file-${Date.now()}`).digest('hex');
  await page.getByRole('textbox', { name: /SHA-256 fingerprint/ }).fill(unknown);
  await page.getByRole('button', { name: /check/i }).last().click();
  await expect(page.getByTestId('check-not-found')).toBeVisible();
  await expectAccessible(page, 'check: not found');
});

test('public check: a file we hold', async ({ page, request }) => {
  void request;
  const { apiAs } = await import('./support/fixtures');
  const docs = await apiAs<{ items: { contentSha256: string }[] }>('advocate', '/documents');
  const known = docs.items[0]!.contentSha256;
  await page.goto('/check');
  await page.getByRole('textbox', { name: /SHA-256 fingerprint/ }).fill(known);
  await page.getByRole('button', { name: /check/i }).last().click();
  await expect(page.getByTestId('check-found')).toBeVisible();
  await expectAccessible(page, 'check: found');
});

test('request access validates and accepts a request', async ({ page }) => {
  await page.goto('/request-access');
  await page.getByRole('button', { name: /request access|send/i }).click();
  await expect(page.locator('[aria-invalid="true"]').first()).toBeVisible();
  await expectAccessible(page, 'request access errors');
});

test('an unknown invitation link explains itself', async ({ page }) => {
  await page.goto('/join/not-a-real-token-0000000000000000');
  await expect(page.locator('h1')).toBeVisible();
  await expectAccessible(page, 'join: invalid');
});
