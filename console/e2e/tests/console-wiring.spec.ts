import fs from 'node:fs';
import path from 'node:path';
import { expect, test, type Page } from '@playwright/test';

const seedPath = path.join(__dirname, '../seed.json');

type Seed = {
  alpha_tenant: string;
  password: string;
  admin: string;
  approver: string;
  endpoint_id: string;
  team_id: string;
  policy_id: string;
  control_url: string;
  spend_url: string;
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

test('spend rollup, cap, and cap edit', async ({ page }) => {
  const accounts = seed();
  await signIn(page, accounts.admin, accounts.password);
  await page.goto('/spend');
  await expect(page.getByText('Spend service connected.')).toBeVisible();
  await expect(page.locator('#spend-agents')).toContainText('grok');
  await expect(page.locator('#spend-agents')).toContainText('0.005000');
  await expect(page.locator('#spend-teams')).toContainText(accounts.team_id);
  await expect(page.locator('#spend-teams')).toContainText('0.005000');

  await page.getByRole('combobox', { name: 'Budget scope', exact: true }).selectOption('team');
  await page.getByRole('textbox', { name: 'Budget scope id', exact: true }).fill(accounts.team_id);
  await page.getByRole('textbox', { name: 'Cap USD', exact: true }).fill('10.00');
  await page.getByRole('button', { name: 'Save cap' }).click();
  await expect(page.locator('#spend-budgets')).toContainText('10.000000');

  await page.getByRole('textbox', { name: 'New cap', exact: true }).fill('12.50');
  await page.locator('#spend-budgets').getByRole('button', { name: 'Update cap' }).click();
  await expect(page.locator('#spend-budgets')).toContainText('12.500000');
});

test('mcp allowlist and model policy', async ({ page }) => {
  const accounts = seed();
  await signIn(page, accounts.admin, accounts.password);
  await page.goto('/policies');
  await page.getByRole('link', { name: 'guard' }).click();
  const versionForm = page.locator('form[action*="/versions"]');
  await versionForm.getByLabel('Command class').fill('sudo');
  await versionForm.getByLabel('Enable MCP allowlist').check();
  await versionForm.getByLabel('Allowed command').fill('npx allowed-fs');
  await versionForm.getByLabel('Enable model policy').check();
  await versionForm.getByLabel('Harness').fill('grok');
  await versionForm.getByLabel('Model', { exact: true }).fill('example-fast');
  await versionForm.getByRole('button', { name: 'Save version' }).click();
  await expect(page.locator('.mcp-allowlist')).toContainText('npx allowed-fs');
  await expect(page.locator('.model-policy')).toContainText('example-fast');
  await expect(page.locator('.model-policy')).toContainText('allow');
});

test('enforcement decisions show allowed and blocked in audit', async ({ page }) => {
  const accounts = seed();
  await signIn(page, accounts.admin, accounts.password);
  const decision = await page.request.post(
    `${accounts.control_url}/v1/tenants/${accounts.alpha_tenant}/policies/${accounts.policy_id}/decisions/mcp`,
    {
      headers: { 'X-Tenant-ID': accounts.alpha_tenant, 'X-Actor': accounts.admin },
      data: {
        version: 0,
        servers: [
          { name: 'allowed', transport: 'stdio', command_or_url: 'npx allowed-fs' },
          { name: 'other', transport: 'stdio', command_or_url: 'npx unknown-tool' },
        ],
      },
    },
  );
  expect(decision.status()).toBe(200);
  const body = await decision.json();
  expect(JSON.stringify(body)).toContain('allowed');
  expect(JSON.stringify(body)).toContain('blocked');

  await page.goto('/audit?action=policy.decide.mcp');
  const cell = page.locator('#audit-table td.decision');
  await expect(cell).toContainText('allowed');
  await expect(cell).toContainText('blocked');
  await expect(cell).toContainText('unknown');
  await expect(cell).toContainText('allow');
});

test('kill switch for team, agent, and fleet requires confirmation', async ({ page }) => {
  const accounts = seed();
  await signIn(page, accounts.admin, accounts.password);
  const early = await page.request.post('/api/kill-switch', {
    headers: { 'X-CSRF-Token': await csrf(page) },
    data: { engaged: true, scope: 'tenant', reason: 'not yet', confirmed: false },
  });
  expect(early.status()).toBe(400);

  await page.goto('/kill-switch');
  await expect(page.locator('#kill-state')).toHaveText('No kill switch is engaged.');

  async function engage(scope: string, scopeId: string, sentence: string) {
    await page.goto('/kill-switch');
    const form = page.locator('#kill-engage');
    await form.locator('select[name="scope"]').selectOption(scope);
    await form.locator('input[name="scope_id"]').fill(scopeId);
    await form.locator('input[name="reason"]').fill('e2e stop');
    await form.getByRole('button', { name: 'Review' }).click();
    await expect(page.locator('#kill-confirm')).toContainText(sentence);
    await page.getByRole('button', { name: 'Confirm engage' }).click();
    await expect(page.locator('#kill-state')).toHaveText('A kill switch is engaged.');
  }

  async function release() {
    await page.getByRole('button', { name: 'Review release' }).click();
    await expect(page.locator('#kill-confirm')).toContainText('Confirm release');
    await page.getByRole('button', { name: 'Confirm release' }).click();
    await expect(page.locator('#kill-state')).toHaveText('No kill switch is engaged.');
  }

  await engage('team', accounts.team_id, 'Confirm engage of the team kill switch for platform');
  await release();
  await engage('endpoint', accounts.endpoint_id, `Confirm engage of the agent kill switch for ${accounts.endpoint_id}`);
  await release();
  await engage('tenant', '', 'Confirm engage of the fleet kill switch');
  await release();
});

test('approver is denied spend writes and the kill switch', async ({ page }) => {
  const accounts = seed();
  await signIn(page, accounts.approver, accounts.password);
  const token = await csrf(page);
  const spend = await page.request.post('/api/spend/budgets', {
    headers: { 'X-CSRF-Token': token },
    data: { scope: 'team', scope_id: accounts.team_id, period: 'month', cap_usd: '1.00' },
  });
  expect(spend.status()).toBe(403);
  const kill = await page.request.post('/api/kill-switch', {
    headers: { 'X-CSRF-Token': token },
    data: { engaged: true, confirmed: true, scope: 'tenant', reason: 'no' },
  });
  expect(kill.status()).toBe(403);

  await page.goto('/policies');
  await expect(page.getByRole('button', { name: 'Save policy' })).toHaveCount(0);
  const policy = await page.request.post('/api/policies', {
    headers: { 'X-CSRF-Token': token },
    data: { name: 'approver-should-fail', default: 'deny', rules: [{ effect: 'deny', command_class: 'sudo' }] },
  });
  expect(policy.status()).toBe(403);
});
