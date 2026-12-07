import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { expect, test, type Page } from '@playwright/test';

const shots = path.join(__dirname, '../../reports/screenshots');
const seedPath = path.join(__dirname, '../seed.json');

type Seed = {
  alpha_tenant: string;
  beta_tenant: string;
  password: string;
  admin: string;
  approver: string;
  viewer: string;
  auditor: string;
  beta_admin: string;
};

function seed(): Seed {
  return JSON.parse(fs.readFileSync(seedPath, 'utf8')) as Seed;
}

async function signIn(page: Page, email: string, password: string) {
  await page.goto('/login');
  await page.getByLabel('Email').fill(email);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('heading', { name: 'Endpoints and harnesses' })).toBeVisible();
}

async function csrf(page: Page): Promise<string> {
  const token = await page.locator('meta[name="csrf-token"]').getAttribute('content');
  if (!token) {
    throw new Error('missing csrf token');
  }
  return token;
}

test.describe.configure({ mode: 'serial' });

test.beforeAll(() => {
  fs.mkdirSync(shots, { recursive: true });
});

test('admin inventory, policy, kill switch, and spend', async ({ page }) => {
  const accounts = seed();
  await page.goto('/login');
  await expect(page.getByText('OIDC is not configured')).toBeVisible();
  await page.screenshot({ path: path.join(shots, 'login.png'), fullPage: true });
  await signIn(page, accounts.admin, accounts.password);
  await expect(page.getByText('alpha-workstation')).toBeVisible();
  await expect(page.getByText('grok')).toBeVisible();
  await expect(page.getByText('beta-only-host')).toHaveCount(0);
  await page.screenshot({ path: path.join(shots, 'admin-inventory.png'), fullPage: true });
  await page.setViewportSize({ width: 390, height: 800 });
  await page.screenshot({ path: path.join(shots, 'admin-inventory-mobile.png'), fullPage: true });
  await page.setViewportSize({ width: 1280, height: 800 });

  const denied = await page.request.get('/api/inventory/endpoints', {
    headers: { 'X-Tenant-ID': accounts.beta_tenant },
  });
  expect(denied.status()).toBe(403);

  await page.goto('/mcp');
  await expect(page.locator('#mcp-servers').getByRole('cell', { name: 'unlisted-fs', exact: true })).toBeVisible();
  await expect(page.getByText('tool list changed since first sighting')).toBeVisible();
  await page.screenshot({ path: path.join(shots, 'admin-mcp.png'), fullPage: true });

  await page.goto('/policies');
  await page.getByRole('link', { name: 'guard' }).click();
  const versionForm = page.locator('form[action*="/versions"]');
  await versionForm.getByLabel('Command class').fill('force-push');
  await versionForm.getByRole('button', { name: 'Save version' }).click();
  await expect(page.locator('.version', { hasText: 'force-push' })).toBeVisible();
  await page.screenshot({ path: path.join(shots, 'admin-policy.png'), fullPage: true });

  await page.goto('/approvals');
  await expect(page.getByRole('button', { name: 'Approve' })).toHaveCount(0);
  await expect(page.getByText('terraform destroy in prod')).toBeVisible();

  await page.goto('/kill-switch');
  await expect(page.locator('#kill-state')).toHaveText('No kill switch is engaged.');
  await page.locator('#kill-engage').getByRole('button', { name: 'Review' }).click();
  await expect(page.locator('#kill-confirm')).toContainText('Confirm engage of the fleet kill switch');
  await page.getByRole('button', { name: 'Confirm engage' }).click();
  await expect(page.locator('#kill-state')).toHaveText('A kill switch is engaged.');
  await page.screenshot({ path: path.join(shots, 'admin-kill.png'), fullPage: true });

  await page.goto('/spend');
  await expect(page.getByText('Spend service connected.')).toBeVisible();
  await expect(page.locator('#spend-teams')).toContainText('platform');
  await page.screenshot({ path: path.join(shots, 'admin-spend.png'), fullPage: true });
});

test('approver denies a hold and cannot edit policy or the kill switch', async ({ page }) => {
  const accounts = seed();
  await signIn(page, accounts.approver, accounts.password);
  await page.goto('/approvals');
  await page.getByLabel('Note').fill('not in prod');
  await page.getByRole('button', { name: 'Deny' }).click();
  await expect(page.getByText('denied')).toBeVisible();
  await expect(page.getByText('not in prod')).toBeVisible();
  await page.screenshot({ path: path.join(shots, 'approver-queue.png'), fullPage: true });

  await page.goto('/policies');
  await expect(page.getByRole('button', { name: 'Save policy' })).toHaveCount(0);
  const policy = await page.request.post('/api/policies', {
    headers: { 'X-CSRF-Token': await csrf(page) },
    data: { name: 'approver-should-fail', default: 'deny', rules: [{ effect: 'deny', command_class: 'sudo' }] },
  });
  expect(policy.status()).toBe(403);

  await page.goto('/kill-switch');
  await expect(page.getByRole('button', { name: 'Engage kill switch' })).toHaveCount(0);
  await expect(page.getByText('Only an admin can engage the kill switch.')).toBeVisible();
  const kill = await page.request.post('/api/kill-switch', {
    headers: { 'X-CSRF-Token': await csrf(page) },
    data: { engaged: false, scope: 'tenant' },
  });
  expect(kill.status()).toBe(403);
});

test('auditor searches, verifies, exports, then sees a tampered chain fail', async ({ page }) => {
  const accounts = seed();
  await signIn(page, accounts.auditor, accounts.password);
  await page.goto('/audit');
  await page.getByLabel('Action').fill('approval.decide');
  await page.getByRole('button', { name: 'Search' }).click();
  await expect(page.locator('#audit-table').getByRole('cell', { name: 'approval.decide', exact: true })).toBeVisible();
  await expect(page.locator('#audit-table').getByText('not in prod')).toBeVisible();
  await page.getByRole('button', { name: 'Verify chain' }).click();
  await expect(page.getByText('Chain verified')).toBeVisible();
  await page.screenshot({ path: path.join(shots, 'auditor-verified.png'), fullPage: true });

  const downloadPromise = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Export JSON' }).click();
  const download = await downloadPromise;
  const exported = fs.readFileSync(await download.path(), 'utf8');
  expect(exported).toContain('approval.decide');
  expect(exported).not.toContain(accounts.beta_tenant);

  execFileSync('go', ['run', './e2e/tamper'], {
    cwd: path.join(__dirname, '../..'),
    env: process.env,
    stdio: 'inherit',
  });
  await page.goto('/audit');
  await page.getByRole('button', { name: 'Verify chain' }).click();
  await expect(page.getByText('Verification failed')).toBeVisible();
  await page.screenshot({ path: path.join(shots, 'auditor-tampered.png'), fullPage: true });
});
