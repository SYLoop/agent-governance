import { defineConfig } from '@playwright/test';

const baseURL = process.env.CONSOLE_URL || 'http://127.0.0.1:8088';

export default defineConfig({
  testDir: './tests',
  fullyParallel: false,
  workers: 1,
  timeout: 60_000,
  expect: { timeout: 15_000 },
  use: {
    baseURL,
    viewport: { width: 1280, height: 800 },
  },
});
