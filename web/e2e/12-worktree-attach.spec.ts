// A worktree attached while the page is open shows up in the switcher without a reload.
import { expect, test } from '@playwright/test';
import { cli, env, open } from './helpers';

test('the switcher appears when a second worktree attaches', async ({ page }) => {
  const port = String(env.port);
  cli(['detach', '--port', port], env.wt);
  try {
    await open(page);
    await expect(page.getByTestId('worktree')).toHaveCount(0); // only one worktree: no switcher
    cli(['serve', '--no-open', '--base', 'main', '--port', port], env.wt);
    await expect(page.getByTestId('worktree').locator('option')).toHaveText(['feature/split-bill', 'perf'], { timeout: 8000 });
  } finally {
    cli(['serve', '--no-open', '--base', 'main', '--port', port], env.wt); // attached again either way
  }
});
