// Switching the snapshot to a revision that lacks the open file leaves nothing selected: no
// working-tree content under the old revision's label, and no endless "loading".
import { expect, test } from '@playwright/test';
import { env, open } from './helpers';

test('switching to a revision without the open file clears the viewer', async ({ page }) => {
  await open(page);
  await page.getByRole('button', { name: '快照', exact: true }).click();
  try {
    await page.locator('aside [data-path="notes/Read Me.md"]').click(); // untracked: only in the working tree
    const viewer = page.getByTestId('viewer');
    await expect(viewer).toContainText('Remember to update the README.');

    const rev = page.getByTestId('snap-rev');
    await rev.fill(env.main.slice(0, 12));
    await rev.press('Enter');
    await expect(page.getByTestId('snap-meta')).toContainText(env.main.slice(0, 12));
    await expect(page.locator('main')).toContainText('在左侧选择一个文件');
    await expect(page.locator('main')).not.toContainText('Remember to update the README.');
    await expect(page.locator('main')).not.toContainText('加载中');
    await page.reload(); // the selection was forgotten, not just hidden
    await expect(page.locator('main')).toContainText('在左侧选择一个文件');
  } finally {
    await page.getByTestId('snap-working').click();
    await page.getByRole('button', { name: 'Diff', exact: true }).click();
  }
});
