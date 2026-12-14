import { expect, expectAccessible, samplePdf, signInAs, test } from './support/fixtures';

/**
 * The core loop, end to end through the browser: a customer uploads a deed,
 * staff review and accept it, the record lands on the ledger, and the customer
 * downloads it and opens its proof.
 */
test.describe.configure({ mode: 'serial' });

test('upload → submit → review accept → document → download → ledger proof', async ({ page }) => {
  const title = `E2E deed ${Date.now()}`;

  // Customer: start an upload and send it for review.
  await signInAs(page, 'advocate');
  await page.goto('/uploads/new');
  await page.getByLabel('Which property are these documents about?').selectOption({ index: 1 });
  await page.getByLabel('Note for the reviewer').fill('E2E: please accept.');
  await page.getByRole('button', { name: 'Continue to files' }).click();
  await expect(page).toHaveURL(/\/uploads\/[0-9a-f-]{36}/);
  const submissionUrl = page.url();
  await page
    .getByLabel('Add files')
    .setInputFiles({ name: 'deed.pdf', mimeType: 'application/pdf', buffer: samplePdf('flow') });
  await expect(page.getByText('Uploaded', { exact: true })).toBeVisible({ timeout: 30_000 });
  await page.reload();
  await page.getByRole('button', { name: 'Send for review' }).click();
  await expect(page.getByRole('button', { name: 'Send for review' })).toHaveCount(0);

  // Staff: claim it and accept it.
  await signInAs(page, 'reviewer');
  const submissionId = submissionUrl.split('/').pop()!;
  await page.goto(`/review/${submissionId}`);
  await expectAccessible(page, 'review: unclaimed');
  await page.getByRole('button', { name: 'Claim for review' }).click();
  await expect(page.getByRole('tab', { name: 'Accept' })).toBeVisible();
  await page.getByLabel('Title').fill(title);
  await page.getByLabel('Record as of').fill('2019-03-14');
  await expectAccessible(page, 'review: decision');
  await page.getByRole('button', { name: 'Accept and record' }).click();
  await expect(page).toHaveURL(/\/review\?decided=accept/);
  await expectAccessible(page, 'review queue');

  // Customer: the document is there and downloadable.
  await signInAs(page, 'advocate');
  await page.goto('/documents');
  await page.getByRole('link', { name: title }).first().click();
  await expect(page.getByRole('heading', { level: 1 })).toContainText(title);
  const unlock = page.getByRole('button', { name: 'Unlock' });
  if (await unlock.isVisible()) {
    await unlock.click();
    await page.getByRole('button', { name: 'Unlock for my organisation' }).click();
  }
  const [download] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('link', { name: 'Download', exact: true }).click(),
  ]);
  expect(download.suggestedFilename()).toMatch(/\.pdf$/);
  await expectAccessible(page, 'document after accept');

  // The proof bundle is offered to the customer, as a file anyone can check offline.
  await expect(page.getByRole('link', { name: 'Download proof bundle (JSON)' })).toBeVisible();
  const proof = await page.request.get(
    (await page.getByRole('link', { name: 'Download proof bundle (JSON)' }).getAttribute('href')) ?? '',
  );
  expect(proof.status()).toBe(200);

  // Staff: the ledger and the entry.
  await signInAs(page, 'reviewer');
  await page.goto('/ledger');
  await expectAccessible(page, 'ledger');
  await page.getByRole('link', { name: /^#\d/ }).first().click();
  await expect(page).toHaveURL(/\/ledger\/entries\/\d+/);
  await expect(page.locator('h1')).toBeVisible();
  await expectAccessible(page, 'ledger entry');
});

test('staff pages are accessible', async ({ page }) => {
  await signInAs(page, 'admin');
  for (const path of [
    '/desk',
    '/review',
    '/sourcing',
    '/organisations',
    '/organisations/new',
    '/access-requests',
    '/ledger',
  ]) {
    const res = await page.goto(path);
    expect(res?.status(), path).toBe(200);
    await expect(page.locator('h1')).toBeVisible();
    await expect(page.locator('h1')).not.toHaveText(/does not include this|not found/i);
    await expectAccessible(page, path);
  }
});

test('an organisation admin invites a colleague, and the link opens', async ({ page }) => {
  await signInAs(page, 'advocate');
  await page.goto('/settings/organisation');
  await page.getByLabel('Email').fill(`colleague-${Date.now()}@demo.invalid`);
  await page.getByRole('button', { name: 'Create invitation' }).click();
  const link = page.getByRole('button', { name: /invitation link/i });
  await expect(link).toBeVisible();
  await expectAccessible(page, 'invitation created');
  const label = (await link.textContent()) ?? '';
  const href = /full value (https?:\/\/\S+?\/join\/[A-Za-z0-9_-]+)/.exec(label)?.[1];
  expect(href, label).toBeTruthy();
  await page.context().clearCookies();
  await page.goto(new URL(href!).pathname);
  await expect(page.getByRole('heading', { level: 1 })).toContainText(/Join/);
  await expectAccessible(page, 'join page');
});
