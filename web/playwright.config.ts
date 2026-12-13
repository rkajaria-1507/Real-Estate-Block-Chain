import { defineConfig, devices } from '@playwright/test';

/**
 * End-to-end tests against the real Go API and a local Postgres.
 * See e2e/README.md. Ports are chosen to not clash with a running dev setup.
 */
process.env.E2E_IDP_PORT ??= '54330';
const WEB_PORT = Number(process.env.E2E_WEB_PORT ?? 3100);
const API_PORT = Number(process.env.E2E_API_PORT ?? 8090);
process.env.E2E_API_URL ??= `http://127.0.0.1:${API_PORT}`;

const chrome = process.env.CHROME_PATH ?? (process.env.CI ? undefined : '/usr/bin/google-chrome');

export default defineConfig({
  testDir: './e2e',
  timeout: 90_000,
  expect: { timeout: 15_000 },
  fullyParallel: false,
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? [['github'], ['html', { open: 'never' }]] : [['list']],
  globalSetup: './e2e/support/global-setup.ts',
  use: {
    baseURL: `http://localhost:${WEB_PORT}`,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    launchOptions: chrome ? { executablePath: chrome } : {},
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: {
    command: `pnpm exec next dev --port ${WEB_PORT}`,
    url: `http://localhost:${WEB_PORT}/sign-in`,
    timeout: 180_000,
    reuseExistingServer: !process.env.CI,
    env: {
      E2E_AUTH: '1',
      API_BASE_URL: process.env.E2E_API_URL,
      NEXT_TELEMETRY_DISABLED: '1',
    },
  },
});
