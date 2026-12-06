// Threads in the Snapshot view sit in the content they were placed in: after a refresh shows the
// agent's edit, the anchors of the content before it are not used, so a thread never shows under
// a line that is now other code (it shows once the new anchors come).
import { rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';
import { api, env, open } from './helpers';

const PATH = 'notes/anchors.txt';

test('a refresh never places threads with the previous content\'s anchors', async ({ page }) => {
  const abs = join(env.repo, PATH);
  writeFileSync(abs, 'one\ntwo\nthree\n');
  const c = await api<{ id: string }>('/api/comments', {
    body: 'About two', target: { path: PATH, rev: 'worktree', side: null }, selector: { type: 'lines', line: 2 },
  });
  const under = (n: number) => page.locator(`[data-testid=viewer] tr.ln[data-line="${n}"] + tr.thread-row`);
  await open(page);
  await page.getByRole('button', { name: '快照', exact: true }).click();
  try {
    await page.locator(`aside [data-path="${PATH}"]`).click();
    await expect(under(2)).toContainText('About two');

    // The agent adds lines above; the anchors for the new content are slow to come.
    writeFileSync(abs, 'new a\nnew b\nnew c\none\ntwo\nthree\n');
    let release!: () => void;
    const held = new Promise<void>((ok) => (release = ok));
    await page.route('**/api/anchors?*', async (route) => {
      await held;
      await route.continue();
    });
    await page.getByRole('button', { name: '刷新', exact: true }).click();
    await expect(page.getByTestId('viewer').locator('tr.ln').first()).toContainText('new a');
    await expect(under(2)).toHaveCount(0); // line 2 is "new b" now
    release();
    await expect(under(5)).toContainText('About two');
    await page.unroute('**/api/anchors?*');
  } finally {
    await api(`/api/comments/${c.id}/delete`, {});
    rmSync(abs, { force: true });
    await page.getByRole('button', { name: 'Diff', exact: true }).click();
  }
});
