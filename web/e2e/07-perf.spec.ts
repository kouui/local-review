// A 5000-line file's whole-file diff renders in under 2 seconds, from request to rows on screen.
import { expect, test } from '@playwright/test';
import { file, open, setMode } from './helpers';

test('whole-file diff of a 5000-line file', async ({ page }) => {
  await open(page, 'tipcalc-wt');
  await setMode(page, 'working');
  const long = file(page, 'big/Long.kt');
  await expect(long.locator('tr.ln.add')).toHaveCount(1);
  await page.getByText('选项').click();
  const start = Date.now();
  await page.getByTestId('context').selectOption('100000');
  await expect(long.locator('tr.ln[data-n="5000"]')).toBeVisible({ timeout: 2000 });
  const ms = Date.now() - start;
  console.log(`whole-file diff of 5000 lines: ${ms} ms`);
  expect(ms).toBeLessThan(2000);
  await expect(long.locator('tr.ln')).toHaveCount(5001); // 5000 lines plus the deleted one
  await expect(long.locator('tr.ln[data-n="2500"] .hljs-number').first()).toHaveText('2501');
});
