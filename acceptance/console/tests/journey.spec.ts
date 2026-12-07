import { expect, test } from '@playwright/test';

function required(name: string): string {
  const value = process.env[name];
  if (!value) {
    throw new Error(`missing ${name}`);
  }
  return value;
}

test('installed console shows inventory and a verified audit chain', async ({ page }) => {
  const email = required('CONSOLE_EMAIL');
  const password = required('CONSOLE_PASSWORD');
  const hostname = required('EXPECT_HOSTNAME');

  await page.goto('/login');
  await page.getByLabel('Email').fill(email);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('heading', { name: 'Endpoints and harnesses' })).toBeVisible();
  await expect(page.getByText(hostname, { exact: true })).toBeVisible();
  await expect(page.getByText('grok journey')).toBeVisible();

  await page.goto('/audit');
  await page.getByLabel('Action').fill('policy.decide.mcp');
  await page.getByRole('button', { name: 'Search' }).click();
  await expect(page.locator('#audit-table').getByRole('cell', { name: 'policy.decide.mcp', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Verify chain' }).click();
  await expect(page.getByText('Chain verified')).toBeVisible();

  await page.goto('/spend');
  await expect(page.getByText('Spend service connected.')).toBeVisible();
  await expect(page.locator('#spend-agents').getByRole('cell', { name: 'claude-code', exact: true })).toBeVisible();
  await expect(page.locator('#spend-agents').getByRole('cell', { name: '0.005000', exact: true })).toBeVisible();
  await expect(page.locator('#spend-budgets').getByRole('cell', { name: '0.001000', exact: true })).toBeVisible();

  await page.goto('/kill-switch');
  await expect(page.getByText('A kill switch is engaged.')).toBeVisible();
});
