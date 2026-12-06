// Files named like built-in object properties render and take comment forms like any other.
import { rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';
import { CALC, env, file, open, setMode } from './helpers';

test('files called constructor and toString render', async ({ page }) => {
  const names = ['constructor', 'toString'];
  for (const n of names) writeFileSync(join(env.repo, n), `${n} file\n`);
  try {
    await open(page);
    await setMode(page, 'working');
    for (const n of names) await expect(file(page, n).locator('tr.ln[data-n="1"]')).toBeVisible();
    await expect(file(page, CALC)).toBeVisible();
    const row = file(page, 'constructor').locator('tr.ln[data-n="1"]');
    await row.hover();
    await row.locator('.addc').last().click();
    await expect(file(page, 'constructor').getByTestId('comment-form')).toBeVisible();
    await file(page, 'constructor').getByTestId('comment-form').getByRole('button', { name: '取消' }).click();
  } finally {
    for (const n of names) rmSync(join(env.repo, n), { force: true });
  }
});
