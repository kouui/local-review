// Line and range comments: draft, submit, the agent replies from the terminal, resolve, reopen.
import { expect, test, type Page } from '@playwright/test';
import { CALC, cli, file, open, setMode } from './helpers';

async function startLineComment(page: Page, path: string, n: number) {
  const row = file(page, path).locator(`tr.ln[data-n="${n}"]`);
  await row.hover();
  await row.locator('.addc').last().click();
}

async function dragRange(page: Page, path: string, from: number, to: number) {
  const a = file(page, path).locator(`tr.ln[data-n="${from}"]`);
  const b = file(page, path).locator(`tr.ln[data-n="${to}"]`);
  await a.hover();
  const btn = await a.locator('.addc').last().boundingBox();
  await page.mouse.move(btn!.x + 5, btn!.y + 5);
  await page.mouse.down();
  const box = await b.boundingBox();
  await page.mouse.move(box!.x + 200, box!.y + box!.height / 2, { steps: 5 });
  await page.mouse.up();
}

test('line and range comments go from draft to resolved', async ({ page }) => {
  await open(page);
  await setMode(page, 'branch');
  const calc = file(page, CALC);

  // A line comment.
  await startLineComment(page, CALC, 10);
  let form = calc.getByTestId('comment-form');
  await expect(form).toBeVisible();
  await form.locator('textarea').fill('Is **100** inclusive here?');
  await form.getByRole('button', { name: '添加 review 评论' }).click();
  const line = calc.getByTestId('thread').filter({ hasText: 'inclusive here' });
  await expect(line).toHaveAttribute('data-status', 'draft');
  await expect(line.locator('strong')).toHaveText('100'); // markdown

  // A range comment, dragged from line 17 to 19, sent with Ctrl+Enter.
  await dragRange(page, CALC, 17, 19);
  form = calc.getByTestId('comment-form');
  await expect(form.getByText('第 17–19 行')).toBeVisible();
  await expect(calc.locator('tr.ln.sel')).toHaveCount(3);
  await form.locator('textarea').fill('Split this into smaller steps');
  await form.locator('textarea').press('Control+Enter');
  const range = calc.getByTestId('thread').filter({ hasText: 'smaller steps' });
  await expect(range).toHaveAttribute('data-status', 'draft');
  await expect(range.locator('.thead')).toContainText('第 17–19 行');
  // The thread sits under the range's last line.
  await expect(calc.locator('tr.ln[data-n="19"] + tr.thread-row')).toContainText('smaller steps');

  // Submit both.
  await expect(page.getByRole('button', { name: /提交 review（2）/ })).toBeVisible();
  await page.getByRole('button', { name: /提交 review（2）/ }).click();
  const dialog = page.getByTestId('submit-dialog');
  await expect(dialog).toContainText('2 条评论草稿将发给 agent。');
  await dialog.getByRole('button', { name: '提交 review' }).click();
  await expect(page.getByText('review 已提交。')).toBeVisible();
  await expect(line).toHaveAttribute('data-status', 'open');
  await expect(range).toHaveAttribute('data-status', 'open');

  // The agent replies from the terminal; the page shows it within 2 seconds.
  const lineId = await line.getAttribute('data-id');
  const rangeId = await range.getAttribute('data-id');
  cli(['reply', lineId!, '-m', 'Yes: `0..100` includes **both** ends.']);
  await expect(line).toHaveAttribute('data-status', 'replied', { timeout: 2000 });
  await expect(line.getByText('includes both ends')).toBeVisible({ timeout: 2000 });
  await expect(line.locator('.badge.replied')).toHaveText('agent 已回复');
  cli(['reply', rangeId!, '--addressed', '-m', 'Split into three steps.']);
  await expect(range).toHaveAttribute('data-status', 'addressed', { timeout: 2000 });
  await expect(page.getByText('review 评论有更新')).toBeVisible();

  // Reply from the page, then resolve and reopen.
  await line.locator('.reply textarea').fill('Thanks!');
  await line.getByRole('button', { name: '回复', exact: true }).click();
  await expect(line.getByText('Thanks!')).toBeVisible();
  await line.getByRole('button', { name: '解决' }).click();
  await expect(line).toHaveAttribute('data-status', 'resolved');
  await expect(line).toHaveClass(/folded/);
  await line.getByRole('button', { name: '重新打开' }).click();
  await expect(line).toHaveAttribute('data-status', 'open');
  await expect(line).not.toHaveClass(/folded/);
  expect(cli(['list'])).toContain('Is **100** inclusive here?');
});

test('a draft can be edited and deleted', async ({ page }) => {
  await open(page);
  await setMode(page, 'branch');
  const calc = file(page, CALC);
  await startLineComment(page, CALC, 12);
  await calc.getByTestId('comment-form').locator('textarea').fill('typo');
  await calc.getByTestId('comment-form').getByRole('button', { name: '添加 review 评论' }).click();
  const id = await calc.getByTestId('thread').filter({ hasText: 'typo' }).getAttribute('data-id');
  const t = calc.locator(`[data-testid=thread][data-id="${id}"]`);
  await t.getByRole('button', { name: '编辑' }).click();
  await t.locator('textarea').fill('typo fixed');
  await t.getByRole('button', { name: '保存' }).click();
  await expect(t.getByText('typo fixed')).toBeVisible();
  page.once('dialog', (d) => d.accept());
  await t.getByRole('button', { name: '删除' }).click();
  await expect(t).toHaveCount(0);
});
