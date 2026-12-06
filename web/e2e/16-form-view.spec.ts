// A comment form belongs to the view it was opened in: switching to another view with the same
// file and line doesn't carry the half-written form (and its target) over; switching back does.
import { expect, test } from '@playwright/test';
import { CALC, file, open, setMode } from './helpers';

test('a comment form stays with its view', async ({ page }) => {
  await open(page);
  await setMode(page, 'branch');
  const calc = file(page, CALC);
  const row = calc.locator('tr.ln[data-n="20"]');
  await row.hover();
  await row.locator('.addc').last().click();
  await calc.getByTestId('comment-form').locator('textarea').fill('Half-written in the branch view');

  // Uncommitted changes: the same file and new-side line 20, but another old side.
  await setMode(page, 'working');
  await expect(calc.locator('tr.ln[data-n="20"]')).toBeVisible();
  await expect(page.getByTestId('comment-form')).toHaveCount(0);

  await setMode(page, 'branch');
  await expect(calc.getByTestId('comment-form').locator('textarea')).toHaveValue('Half-written in the branch view');
  await calc.getByTestId('comment-form').getByRole('button', { name: '取消' }).click();
  await expect(page.getByTestId('comment-form')).toHaveCount(0);
});
