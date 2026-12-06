// Refresh re-anchors comments as well as reloading the diff: code that moved under a comment
// without any change to the review state still takes the comment with it.
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';
import { api, CALC, env, file, open, setMode } from './helpers';

test('refresh moves comments with code the agent moved', async ({ page }) => {
  const path = join(env.repo, CALC);
  const original = readFileSync(path, 'utf8');
  const line = original.split('\n').findIndex((l) => l.includes('fun split(')) + 1;
  const c = await api<{ id: string }>('/api/comments', { file: CALC, side: 'new', line, body: 'Follow me on refresh' });
  try {
    await open(page);
    await setMode(page, 'branch');
    const calc = file(page, CALC);
    await expect(calc.locator(`tr.ln[data-n="${line}"] + tr.thread-row`)).toContainText('Follow me on refresh');

    // The agent adds two lines above it; the review state doesn't change.
    const lines = original.split('\n');
    lines.splice(1, 0, '// one', '// two');
    writeFileSync(path, lines.join('\n'));
    await page.locator('body').press('r');
    await expect(calc.locator(`tr.ln[data-n="${line + 2}"] + tr.thread-row`)).toContainText('Follow me on refresh');
  } finally {
    writeFileSync(path, original);
    await api(`/api/comments/${c.id}/delete`, {});
  }
});
