// Screenshots for a reviewer of this change, taken only when EVIDENCE_DIR is set.
import { expect, test } from '@playwright/test';
import { join } from 'node:path';
import { CALC, cli, env, file, open, setMode } from './helpers';

const dir = process.env.EVIDENCE_DIR;
test.skip(!dir, 'set EVIDENCE_DIR to take screenshots');
test.use({ deviceScaleFactor: 2 });

test('screenshots', async ({ page }) => {
  const shot = (name: string) => page.screenshot({ path: join(dir!, name) });
  await open(page);
  await setMode(page, 'branch');
  await expect(file(page, CALC).getByTestId('diff-table')).toBeVisible();
  await shot('1-diff-zh.png');

  await page.locator('body').press('s');
  const thread = file(page, CALC).locator('tr.thread-row').first();
  await thread.scrollIntoViewIfNeeded();
  await page.evaluate(() => window.scrollBy(0, -260));
  await shot('2-diff-side-by-side-thread-zh.png');
  await page.locator('body').press('s');

  await page.getByRole('button', { name: '快照', exact: true }).click();
  await page.getByTestId('snap-rev').fill(env.main.slice(0, 12));
  await page.getByTestId('snap-rev').press('Enter');
  await page.locator(`aside [data-path="${CALC}"]`).click();
  await expect(page.getByTestId('viewer')).toContainText('must not be negative');
  await shot('3-snapshot-historic-commit-zh.png');

  await page.getByRole('button', { name: 'Diff', exact: true }).click();
  await page.locator('body').press('c');
  const chat = page.getByTestId('chat');
  await chat.getByTestId('chat-input').fill('Should `split` round each share, or the total?');
  await chat.getByTestId('chat-input').press('Enter');
  cli(['chat', '-m', 'Rounding the **total** first keeps the shares adding up exactly:\n\n- cents = total × 100\n- the first `cents % people` shares get one cent more',
    '--suggest', 'Add a test for 3 people', '--suggest', 'Keep it as is']);
  await expect(chat.getByTestId('suggestion')).toHaveCount(2, { timeout: 2000 });
  await shot('4-chat-agent-answer-suggestions-zh.png');
  await page.locator('body').press('c');

  await page.getByTestId('lang-en').click();
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect(page.getByRole('button', { name: 'Refresh' })).toBeVisible();
  await shot('5-diff-en.png');
});
