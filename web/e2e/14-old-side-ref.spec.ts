// An old-side chat reference belongs to the old revision it was made against: in a view whose
// old side is another revision it says so instead of lighting up other code.
import { expect, test } from '@playwright/test';
import { api, CALC, env, file, open, setMode } from './helpers';

test('an old-side reference to another revision is not shown on this one', async ({ page }) => {
  // Line 10 of the file as of the branch's first commit; the branch view's old side is main.
  await api('/api/chat', { body: 'Old side, other revision', ref: { file: CALC, side: 'old', line: 10, old_rev: env.commits[0] } });
  await open(page);
  await setMode(page, 'branch');
  await page.locator('body').press('c');
  const msg = page.getByTestId('chat').getByTestId('chat-msg').filter({ hasText: 'Old side, other revision' });
  await msg.locator('.ref-chip').click();
  await expect(page.locator('.banner')).toBeVisible();
  await expect(file(page, CALC).locator('tr.ln.sel')).toHaveCount(0);
});
