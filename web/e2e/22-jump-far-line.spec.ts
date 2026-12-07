// A chat reference to a line far down a big file, made in the Snapshot view, scrolls to that line
// even though the viewer renders such a file a chunk at a time after the first lines.
import { rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';
import { api, env, open } from './helpers';

const PATH = 'notes/big.txt';
const LINE = 19_000;

test('a reference to a line beyond the first chunk scrolls to it', async ({ page }) => {
  // Opening a file this big keeps a slow machine's page busy for a while (every row is rendered,
  // a chunk a frame) before the jump can go on: allow for it.
  test.setTimeout(120_000);
  const abs = join(env.repo, PATH);
  writeFileSync(abs, Array.from({ length: 20_000 }, (_, i) => `line ${i + 1}`).join('\n') + '\n');
  await api('/api/chat', {
    body: 'Far down', ref: { target: { path: PATH, rev: 'worktree', side: null }, selector: { type: 'lines', line: LINE } },
  });
  await open(page);
  const ROW = `[data-testid=viewer] tr.ln[data-line="${LINE}"]`;
  try {
    // The line lights up for only 2 s as it is scrolled to, so the page notes it itself. Polling
    // from here could miss it on a slow machine: each look that finds no row yet makes Playwright
    // take an accessibility snapshot of the whole page, which with 20,000 rows holds up the page
    // for many seconds, long enough for the light to come and go before the next look.
    await page.evaluate((sel) => {
      const w = window as unknown as { litUp?: boolean };
      const look = () => {
        if (!document.querySelector(sel)) return;
        w.litUp = true;
        mo.disconnect();
      };
      const mo = new MutationObserver(look);
      mo.observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ['class'] });
    }, `${ROW}.sel`);
    await page.locator('body').press('c');
    const msg = page.getByTestId('chat').getByTestId('chat-msg').filter({ hasText: 'Far down' });
    await msg.locator('.ref-chip').click();
    await page.waitForFunction(() => (window as unknown as { litUp?: boolean }).litUp, undefined, { timeout: 90_000 });
    await expect(page.locator(ROW)).toBeInViewport();
  } finally {
    rmSync(abs, { force: true });
    await page.getByRole('button', { name: 'Diff', exact: true }).click();
  }
});
