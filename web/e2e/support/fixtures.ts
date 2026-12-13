import AxeBuilder from '@axe-core/playwright';
import { expect, test as base, type Page } from '@playwright/test';
import { mintToken } from './idp';

export const API = process.env.E2E_API_URL ?? 'http://127.0.0.1:8090';
export const BASE = `http://localhost:${process.env.E2E_WEB_PORT ?? 3100}`;

/** Seeded members (internal/seed). Their subjects are placeholders the test IdP signs for. */
export const users = {
  advocate: 'seed-advocate',
  associate: 'seed-associate',
  owner: 'seed-owner',
  reviewer: 'seed-reviewer',
  records: 'seed-records',
  admin: 'seed-platform-admin',
} as const;
export type User = keyof typeof users;

/** Signs the browser in as a seeded member (test-only auth adapter, E2E_AUTH=1). */
export async function signInAs(page: Page, who: User): Promise<void> {
  const token = await mintToken(users[who]);
  await page.context().clearCookies();
  await page.context().addCookies([{ name: 'dalil_e2e_token', value: token, url: BASE }]);
}

/** Calls the API directly as a seeded member (for setup and assertions, never for the flow under test). */
export async function apiAs<T>(who: User, pathname: string, init: RequestInit = {}): Promise<T> {
  const token = await mintToken(users[who]);
  const res = await fetch(`${API}/api/v1${pathname}`, {
    ...init,
    headers: {
      Authorization: `Bearer ${token}`,
      'Content-Type': 'application/json',
      ...(init.headers ?? {}),
    },
  });
  if (!res.ok) throw new Error(`${pathname}: ${res.status} ${await res.text()}`);
  return (await res.json()) as T;
}

/** WCAG 2.2 AA via axe: no serious or critical violations. */
export async function expectAccessible(page: Page, label?: string): Promise<void> {
  const results = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
    .analyze();
  const bad = results.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical');
  expect(
    bad.map(
      (v) =>
        `${v.id} (${v.impact}): ${v.help} — ${v.nodes
          .map((n) => n.target.join(' '))
          .slice(0, 3)
          .join(', ')}`,
    ),
    `axe violations on ${label ?? page.url()}`,
  ).toEqual([]);
}

export const test = base;
export { expect };

/** A minimal valid PDF, unique per call so each upload has a fresh fingerprint. */
export function samplePdf(tag: string): Buffer {
  const text = `Dalil e2e ${tag} ${Date.now()} ${Math.random()}`;
  const body = `%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj\n% ${text}\ntrailer<</Root 1 0 R>>\n%%EOF\n`;
  return Buffer.from(body, 'latin1');
}
