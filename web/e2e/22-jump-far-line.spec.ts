// A chat reference to a line far down a big file, made in the Snapshot view, scrolls to that line
// even though the viewer renders such a file a chunk at a time after the first lines.
import { rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';
import { api, env, open } from './helpers';

const PATH = 'notes/big.txt';
const LINE = 39_000;

test('a reference to a line beyond the first chunk scrolls to it', async ({ page }) => {
  const abs = join(env.repo, PATH);
  writeFileSync(abs, Array.from({ length: 40_000 }, (_, i) => `line ${i + 1}`).join('\n') + '\n');
  await api('/api/chat', {
    body: 'Far down', ref: { target: { path: PATH, rev: 'worktree', side: null }, selector: { type: 'lines', line: LINE } },
  });
  await open(page);
  try {
    await page.locator('body').press('c');
    const msg = page.getByTestId('chat').getByTestId('chat-msg').filter({ hasText: 'Far down' });
    await msg.locator('.ref-chip').click();
    const row = page.locator(`[data-testid=viewer] tr.ln[data-line="${LINE}"]`);
    // The line lights up for 2 s as it is scrolled to: look for that first, as rendering 39,000
    // rows can take long enough on a busy machine for a later look to miss it.
    await expect(row).toHaveClass(/\bsel\b/, { timeout: 30_000 });
    await expect(row).toBeInViewport();
  } finally {
    rmSync(abs, { force: true });
    await page.getByRole('button', { name: 'Diff', exact: true }).click();
  }
});
