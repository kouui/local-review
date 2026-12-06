import { expect, test } from '@playwright/test';
import { env, open } from './helpers';

test('the switcher jumps between worktrees', async ({ page }) => {
  await open(page);
  await expect(page.locator('header h1')).toContainText('tipcalc · ');
  const sw = page.getByTestId('worktree');
  await expect(sw.locator('option')).toHaveText(['feature/split-bill', 'perf']);
  await sw.selectOption({ label: 'perf' });
  await expect(page).toHaveURL(`${env.url}/w/tipcalc-wt/`);
  await expect(page.locator('header h1')).toContainText('tipcalc-wt · ');
  await expect(page.getByTestId('worktree')).toHaveValue('/w/tipcalc-wt/');
  await page.getByTestId('worktree').selectOption({ label: 'feature/split-bill' });
  await expect(page).toHaveURL(`${env.url}/w/tipcalc/`);
  await expect(page.locator('header h1')).toContainText('tipcalc · feature/split-bill');
});
