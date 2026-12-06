// A chat reference clicked on a page that opened in Snapshot (so the diff was never loaded)
// switches to the diff, waits for it, and lights up the lines.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';
import { api, CALC, env, file, open } from './helpers';

test('a chat reference jumps to the diff from a page opened in Snapshot', async ({ page }) => {
  const line = readFileSync(join(env.repo, CALC), 'utf8').split('\n').findIndex((l) => l.includes('fun split(')) + 1;
  await api('/api/chat', { body: 'Jump here from the snapshot', ref: { file: CALC, side: 'new', line } });
  await open(page);
  await page.getByRole('button', { name: '快照', exact: true }).click();
  await page.reload(); // opens in Snapshot: no diff loaded yet
  await expect(page.getByRole('button', { name: '快照', exact: true })).toHaveClass(/\bon\b/);
  try {
    await page.locator('body').press('c');
    const msg = page.getByTestId('chat').getByTestId('chat-msg').filter({ hasText: 'Jump here from the snapshot' });
    await msg.locator('.ref-chip').click();
    await expect(file(page, CALC).locator(`tr.ln[data-n="${line}"]`)).toHaveClass(/\bsel\b/);
    await expect(page.locator('.banner')).toHaveCount(0); // no "not in this view" notice
  } finally {
    await page.getByRole('button', { name: 'Diff', exact: true }).click();
  }
});
