import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: './tests',
  fullyParallel: false,
  workers: 1,
  timeout: 60_000,
  expect: { timeout: 15_000 },
  use: {
    baseURL: 'http://127.0.0.1:8765',
    viewport: { width: 1280, height: 800 },
  },
  webServer: {
    command: 'go run ./cmd/console',
    cwd: '..',
    url: 'http://127.0.0.1:8765/login',
    reuseExistingServer: false,
    timeout: 180_000,
    env: {
      ...process.env,
      CONSOLE_E2E_SEED: '1',
      CONSOLE_HTTP_ADDR: '127.0.0.1:8765',
      CONSOLE_E2E_SEED_FILE: 'e2e/seed.json',
    },
  },
});
